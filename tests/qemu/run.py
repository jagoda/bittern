#!/usr/bin/env python3
"""Run the Bittern two-NIC QEMU harness.

The runner uses only the Python standard library. It fetches and verifies the
Debian cloud image on first use, creates qcow2 overlays, boots an appliance VM
and a camera VM, snapshots both after first boot, and restores those snapshots
before each test.

No artifact under build/qemu/ is committed. The runner never needs a TAP device
or a Docker socket on the host.
"""

from __future__ import annotations

import argparse
import fcntl
import hashlib
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import time
import urllib.request
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[2]
HERE = Path(__file__).resolve().parent
BUILD = ROOT / "build" / "qemu"
CACHE = BUILD / "cache"
VMS = BUILD / "vms"
SEEDS = BUILD / "seeds"
RUN = BUILD / "run"
LOGS = BUILD / "logs"
SSH_DIR = BUILD / "ssh"
STATE_FILE = RUN / "state.json"
QEMU = "qemu-system-x86_64"
SNAPSHOT_TAG = "baseline"
KVM_GET_API_VERSION = 0xAE00
RENDERED_NFTABLES = ROOT / "tests" / "render" / "four-cameras" / "expected" / "nftables" / "bittern.nft"
HARNESS_SSH_RULE = 'iifname "lan0" ct state new tcp dport 22 accept'


class HarnessError(RuntimeError):
    pass


def log(message: str) -> None:
    print(f"qemu-harness: {message}", flush=True)


def run_command(args: list[str], **kwargs: Any) -> subprocess.CompletedProcess[str]:
    return subprocess.run(args, text=True, capture_output=True, **kwargs)


def load_config() -> dict[str, Any]:
    with (HERE / "config.json").open(encoding="utf-8") as handle:
        return json.load(handle)


def ensure_directories() -> None:
    for path in (CACHE, VMS, SEEDS, RUN, LOGS, SSH_DIR):
        path.mkdir(parents=True, exist_ok=True)


def require_tools() -> None:
    missing = [
        tool
        for tool in (QEMU, "qemu-img", "cloud-localds", "ssh", "ssh-keygen")
        if shutil.which(tool) is None
    ]
    if missing:
        raise HarnessError(
            "missing host tools: "
            + ", ".join(missing)
            + ". Install qemu-system-x86 qemu-utils cloud-image-utils openssh-client."
        )


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for block in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def sha512_file(path: Path) -> str:
    digest = hashlib.sha512()
    with path.open("rb") as handle:
        for block in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def fetch_image(config: dict[str, Any], refresh: bool) -> Path:
    image = config["image"]
    destination = CACHE / image["name"]
    if destination.exists() and not refresh:
        actual = sha256_file(destination)
        if actual == image["sha256"]:
            log(f"using cached image {destination} (sha256 verified)")
            return destination
        raise HarnessError(
            f"cached image {destination} has sha256 {actual}, expected {image['sha256']}. "
            "Remove it or rerun prepare with --refresh-image."
        )

    temporary = destination.with_name(destination.name + ".part")
    log(f"fetching {image['url']} (first run only)")
    request = urllib.request.Request(image["url"], headers={"User-Agent": "bittern-qemu-harness/1"})
    try:
        with urllib.request.urlopen(request, timeout=60) as response, temporary.open("wb") as out:
            total = int(response.headers.get("Content-Length") or 0)
            copied = 0
            last_report = 0
            while True:
                block = response.read(1024 * 1024)
                if not block:
                    break
                out.write(block)
                copied += len(block)
                if total and copied - last_report >= 50 * 1024 * 1024:
                    log(f"  downloaded {copied // (1024 * 1024)} of {total // (1024 * 1024)} MiB")
                    last_report = copied
        actual_sha256 = sha256_file(temporary)
        actual_sha512 = sha512_file(temporary)
        if actual_sha256 != image["sha256"]:
            raise HarnessError(
                f"image sha256 mismatch: got {actual_sha256}, expected {image['sha256']}"
            )
        if actual_sha512 != image["sha512"]:
            raise HarnessError(
                f"image sha512 mismatch: got {actual_sha512}, expected {image['sha512']}"
            )
        temporary.replace(destination)
        log(f"verified image sha256 {actual_sha256}")
        return destination
    finally:
        temporary.unlink(missing_ok=True)


def ensure_ssh_key(config: dict[str, Any]) -> Path:
    key = SSH_DIR / "id_ed25519"
    if not key.exists():
        SSH_DIR.mkdir(parents=True, exist_ok=True)
        os.chmod(SSH_DIR, 0o700)
        result = run_command(
            [
                "ssh-keygen",
                "-q",
                "-t",
                "ed25519",
                "-N",
                "",
                "-C",
                "bittern-qemu-harness",
                "-f",
                str(key),
            ]
        )
        if result.returncode != 0:
            raise HarnessError(f"ssh-keygen failed: {result.stderr.strip()}")
        os.chmod(key, 0o600)
    public_key = key.with_suffix(".pub")
    if not public_key.exists():
        raise HarnessError(f"missing public key {public_key}")
    return key


def render_template(source: Path, destination: Path, replacements: dict[str, str]) -> None:
    text = source.read_text(encoding="utf-8")
    for needle, value in replacements.items():
        text = text.replace(needle, value)
    if re.findall(r"__[A-Z0-9_]+__", text):
        raise HarnessError(f"unrendered placeholder remains in {source}")
    destination.write_text(text, encoding="utf-8")


def render_cloud_init(config: dict[str, Any], ssh_public_key: str) -> None:
    cam = config["network"]["cam"]
    macs = {
        "appliance_lan": "52:54:00:be:00:01",
        "appliance_cam": "52:54:00:be:00:02",
        "camera_mgmt": "52:54:00:be:00:03",
        "camera_cam": "52:54:00:be:00:04",
    }
    common = {
        "__SSH_USER__": config["vm"]["ssh_user"],
        "__SSH_PUBKEY__": ssh_public_key,
    }
    appliance = dict(common)
    appliance.update(
        {
            "__HOSTNAME__": "bittern-appliance",
            "__LAN_MAC__": macs["appliance_lan"],
            "__CAM_MAC__": macs["appliance_cam"],
            "__CAM_ADDR__": cam["appliance_address"],
        }
    )
    camera = dict(common)
    camera.update(
        {
            "__HOSTNAME__": "bittern-camera",
            "__MGMT_MAC__": macs["camera_mgmt"],
            "__CAM_MAC__": macs["camera_cam"],
            "__CAM_ADDR__": cam["camera_address"],
            "__CAM_RES__": config["camera"]["resolution"],
            "__CAM_FPS__": str(config["camera"]["fps"]),
            "__CAM_PATH__": config["camera"]["rtsp_path"],
            "__MEDIAMTX_URL__": config["camera"]["mediamtx"]["url"],
            "__MEDIAMTX_SHA256__": config["camera"]["mediamtx"]["sha256"],
        }
    )
    meta_appliance = {
        "__INSTANCE_ID__": "bittern-appliance-harness",
        "__HOSTNAME__": "bittern-appliance",
    }
    meta_camera = {
        "__INSTANCE_ID__": "bittern-camera-harness",
        "__HOSTNAME__": "bittern-camera",
    }
    render_template(
        HERE / "cloud-init" / "appliance-user-data.yaml",
        SEEDS / "appliance-user-data.yaml",
        appliance,
    )
    render_template(
        HERE / "cloud-init" / "appliance-network-config.yaml",
        SEEDS / "appliance-network-config.yaml",
        appliance,
    )
    render_template(
        HERE / "cloud-init" / "meta-data.template",
        SEEDS / "appliance-meta-data.yaml",
        meta_appliance,
    )
    render_template(
        HERE / "cloud-init" / "camera-user-data.yaml",
        SEEDS / "camera-user-data.yaml",
        camera,
    )
    render_template(
        HERE / "cloud-init" / "camera-network-config.yaml",
        SEEDS / "camera-network-config.yaml",
        camera,
    )
    render_template(
        HERE / "cloud-init" / "meta-data.template",
        SEEDS / "camera-meta-data.yaml",
        meta_camera,
    )
    for name in ("appliance", "camera"):
        result = run_command(
            [
                "cloud-localds",
                "-N",
                str(SEEDS / f"{name}-network-config.yaml"),
                str(SEEDS / f"{name}-seed.iso"),
                str(SEEDS / f"{name}-user-data.yaml"),
                str(SEEDS / f"{name}-meta-data.yaml"),
            ]
        )
        if result.returncode != 0:
            raise HarnessError(f"cloud-localds failed for {name}: {result.stderr.strip()}")


def create_overlay(config: dict[str, Any], base_image: Path, name: str, force: bool) -> Path:
    overlay = VMS / f"{name}.qcow2"
    if overlay.exists() and not force:
        return overlay
    overlay.unlink(missing_ok=True)
    result = run_command(
        [
            "qemu-img",
            "create",
            "-f",
            "qcow2",
            "-F",
            "qcow2",
            "-b",
            str(base_image.resolve()),
            str(overlay),
        ]
    )
    if result.returncode != 0:
        raise HarnessError(f"qemu-img create failed: {result.stderr.strip()}")
    result = run_command(["qemu-img", "resize", str(overlay), config["vm"]["disk_size"]])
    if result.returncode != 0:
        raise HarnessError(f"qemu-img resize failed: {result.stderr.strip()}")
    return overlay


def load_state() -> dict[str, Any]:
    if not STATE_FILE.exists():
        return {}
    try:
        return json.loads(STATE_FILE.read_text(encoding="utf-8"))
    except json.JSONDecodeError:
        return {}


def save_state(state: dict[str, Any]) -> None:
    STATE_FILE.write_text(json.dumps(state, indent=2, sort_keys=True) + "\n", encoding="utf-8")


def read_pid(pidfile: Path) -> int | None:
    try:
        return int(pidfile.read_text(encoding="utf-8").strip())
    except (FileNotFoundError, ValueError):
        return None


def process_is_vm(pid: int | None, name: str) -> bool:
    if pid is None:
        return False
    try:
        os.kill(pid, 0)
    except OSError:
        return False
    cmdline = Path(f"/proc/{pid}/cmdline")
    try:
        content = cmdline.read_bytes().replace(b"\0", b" ").decode("utf-8", "replace")
    except OSError:
        return False
    return "qemu-system" in content and f"bittern-{name}" in content


class Qmp:
    def __init__(self, path: Path, timeout: float = 10.0) -> None:
        deadline = time.monotonic() + timeout
        self.sock: socket.socket | None = None
        while time.monotonic() < deadline:
            try:
                self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
                self.sock.settimeout(timeout)
                self.sock.connect(str(path))
                break
            except OSError:
                if self.sock is not None:
                    self.sock.close()
                self.sock = None
                time.sleep(0.1)
        if self.sock is None:
            raise HarnessError(f"cannot connect to QMP socket {path}")
        self.reader = self.sock.makefile("rb")
        greeting = self.reader.readline()
        if not greeting:
            raise HarnessError(f"QMP socket {path} closed before greeting")
        self.command("qmp_capabilities")

    def command(self, name: str, arguments: dict[str, Any] | None = None) -> Any:
        assert self.sock is not None
        payload: dict[str, Any] = {"execute": name}
        if arguments:
            payload["arguments"] = arguments
        self.sock.sendall((json.dumps(payload) + "\n").encode("utf-8"))
        while True:
            line = self.reader.readline()
            if not line:
                raise HarnessError(f"QMP connection closed while waiting for {name}")
            message = json.loads(line)
            if "event" in message:
                continue
            if "error" in message:
                error = message["error"]
                raise HarnessError(f"QMP {name} failed: {error.get('desc', error)}")
            return message.get("return")

    def close(self) -> None:
        try:
            self.reader.close()
        except Exception:
            pass
        if self.sock is not None:
            self.sock.close()


class Vm:
    def __init__(self, name: str, config: dict[str, Any]) -> None:
        self.name = name
        self.config = config
        self.overlay = VMS / f"{name}.qcow2"
        self.seed = SEEDS / f"{name}-seed.iso"
        self.qmp_path = RUN / f"{name}.qmp"
        self.pidfile = RUN / f"{name}.pid"
        self.serial_log = LOGS / f"{name}-serial.log"
        self.qemu_log = LOGS / f"{name}-qemu.log"
        if name == "appliance":
            self.ssh_port = int(config["network"]["lan"]["hostfwd"]["ssh"])
        else:
            self.ssh_port = int(config["camera"]["host_ssh_port"])
        self.cam_socket = RUN / f"cam0-{name}.sock"

    def pid(self) -> int | None:
        return read_pid(self.pidfile)

    def running(self) -> bool:
        return process_is_vm(self.pid(), self.name)

    def has_snapshot(self, tag: str = SNAPSHOT_TAG) -> bool:
        if not self.overlay.exists():
            return False
        result = run_command(["qemu-img", "snapshot", "-l", "-U", str(self.overlay)])
        if result.returncode != 0:
            return False
        for line in result.stdout.splitlines():
            parts = line.split()
            if len(parts) >= 2 and parts[1] == tag:
                return True
        return False

    def command(self, accelerator: str, load_snapshot: bool) -> list[str]:
        config = self.config
        args = [
            QEMU,
            "-name",
            f"bittern-{self.name}",
            "-machine",
            "q35",
            "-accel",
            accelerator,
            "-cpu",
            "host" if accelerator == "kvm" else "max",
            "-smp",
            str(config["vm"]["cpus"]),
            "-m",
            str(config["vm"]["memory_mb"]),
            "-nodefaults",
            # Debian's GRUB config is GRUB_TERMINAL_OUTPUT="gfxterm serial" and calls
            # load_video before booting. With -nodefaults and no video device, GRUB faults
            # and the guest resets right after printing "Booting", before the kernel or
            # the initrd is loaded; there is no serial output to explain it. A standard
            # VGA device keeps GRUB and the guest happy. -display none still means headless.
            "-vga",
            "std",
            "-boot",
            "order=c",
            "-drive",
            f"file={self.overlay},if=virtio,format=qcow2,cache=writeback,discard=unmap",
            "-drive",
            f"file={self.seed},if=virtio,format=raw,readonly=on",
            "-display",
            "none",
            "-serial",
            f"file:{self.serial_log}",
            "-qmp",
            f"unix:{self.qmp_path},server=on,wait=off",
            "-pidfile",
            str(self.pidfile),
        ]
        if load_snapshot and self.has_snapshot():
            args.extend(["-loadvm", SNAPSHOT_TAG])
        if self.name == "appliance":
            lan = config["network"]["lan"]
            forwards = ",".join(
                f"hostfwd=tcp:127.0.0.1:{port}-:{guest}"
                for port, guest in (
                    (lan["hostfwd"]["ssh"], 22),
                    (lan["hostfwd"]["frigate_internal"], 5000),
                    (lan["hostfwd"]["go2rtc"], 1984),
                    (lan["hostfwd"]["rtsp"], 8554),
                    (lan["hostfwd"]["webrtc"], 8555),
                )
            )
            args.extend(
                [
                    "-netdev",
                    f"user,id=lan0,{forwards}",
                    "-device",
                    "virtio-net-pci,netdev=lan0,mac=52:54:00:be:00:01",
                ]
            )
        else:
            args.extend(
                [
                    "-netdev",
                    f"user,id=mgmt0,hostfwd=tcp:127.0.0.1:{config['camera']['host_ssh_port']}-:22,"
                    f"hostfwd=tcp:127.0.0.1:{config['camera']['host_rtsp_port']}-:8554",
                    "-device",
                    "virtio-net-pci,netdev=mgmt0,mac=52:54:00:be:00:03",
                ]
            )
        args.extend(
            [
                "-netdev",
                f"dgram,id=cam0,local.type=unix,local.path={self.cam_socket},"
                f"remote.type=unix,remote.path={RUN / ('cam0-camera.sock' if self.name == 'appliance' else 'cam0-appliance.sock')}",
                "-device",
                "virtio-net-pci,netdev=cam0,mac="
                + ("52:54:00:be:00:02" if self.name == "appliance" else "52:54:00:be:00:04"),
            ]
        )
        return args

    def check_host_ports(self) -> None:
        ports = (
            [
                self.config["network"]["lan"]["hostfwd"][key]
                for key in ("ssh", "frigate_internal", "go2rtc", "rtsp", "webrtc")
            ]
            if self.name == "appliance"
            else [self.config["camera"]["host_ssh_port"], self.config["camera"]["host_rtsp_port"]]
        )
        for port in ports:
            with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as probe:
                probe.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
                try:
                    probe.bind(("127.0.0.1", int(port)))
                except OSError as exc:
                    raise HarnessError(
                        f"host port {port} for {self.name} is already in use: {exc.strerror}"
                    ) from exc

    def start(self, accelerator: str, load_snapshot: bool) -> bool:
        if self.running():
            return False
        self.check_host_ports()
        self.qmp_path.unlink(missing_ok=True)
        self.pidfile.unlink(missing_ok=True)
        self.cam_socket.unlink(missing_ok=True)
        self.qemu_log.unlink(missing_ok=True)
        self.serial_log.unlink(missing_ok=True)
        log(f"starting {self.name} with {accelerator}")
        with self.qemu_log.open("wb") as output:
            process = subprocess.Popen(
                self.command(accelerator, load_snapshot),
                stdin=subprocess.DEVNULL,
                stdout=output,
                stderr=subprocess.STDOUT,
                start_new_session=True,
                close_fds=True,
            )
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            if process.poll() is not None:
                tail = self.qemu_log.read_text(encoding="utf-8", errors="replace")[-4000:]
                raise HarnessError(f"{self.name} exited during start:\n{tail}")
            try:
                Qmp(self.qmp_path, timeout=0.5).close()
                return True
            except HarnessError:
                time.sleep(0.1)
        raise HarnessError(f"{self.name} did not open QMP at {self.qmp_path}")

    def qmp(self) -> Qmp:
        return Qmp(self.qmp_path)

    def hmp(self, command: str) -> str:
        qmp = self.qmp()
        try:
            result = qmp.command("human-monitor-command", {"command-line": command})
        finally:
            qmp.close()
        text = str(result or "")
        if text.lower().startswith("error"):
            raise HarnessError(f"HMP command failed on {self.name}: {command}: {text}")
        return text

    def save_snapshot(self, tag: str = SNAPSHOT_TAG) -> None:
        try:
            self.hmp(f"delvm {tag}")
        except HarnessError:
            pass
        self.hmp(f"savevm {tag}")

    def load_snapshot(self, tag: str = SNAPSHOT_TAG) -> None:
        self.hmp(f"loadvm {tag}")

    def stop(self) -> None:
        if not self.running():
            self.pidfile.unlink(missing_ok=True)
            return
        log(f"stopping {self.name}")
        try:
            qmp = self.qmp()
            try:
                qmp.command("quit")
            finally:
                qmp.close()
        except HarnessError:
            pid = self.pid()
            if pid is not None:
                try:
                    os.kill(pid, 15)
                except OSError:
                    pass
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline and self.running():
            time.sleep(0.2)
        if self.running():
            pid = self.pid()
            if pid is not None:
                try:
                    os.kill(pid, 9)
                except OSError:
                    pass
        self.pidfile.unlink(missing_ok=True)

    def ssh(
        self,
        command: str,
        *,
        input_text: str | None = None,
        timeout: float = 30,
        check: bool = True,
    ) -> subprocess.CompletedProcess[str]:
        key = ensure_ssh_key(self.config)
        args = [
            "ssh",
            "-i",
            str(key),
            "-p",
            str(self.ssh_port),
            "-o",
            "BatchMode=yes",
            "-o",
            "ConnectTimeout=5",
            "-o",
            "StrictHostKeyChecking=no",
            "-o",
            "UserKnownHostsFile=/dev/null",
            "-o",
            "LogLevel=ERROR",
            f"{self.config['vm']['ssh_user']}@127.0.0.1",
            command,
        ]
        try:
            result = run_command(args, input=input_text, timeout=timeout)
        except subprocess.TimeoutExpired as exc:
            raise HarnessError(f"ssh command timed out on {self.name}: {command}") from exc
        if check and result.returncode != 0:
            raise HarnessError(
                f"ssh command failed on {self.name}: {command}\n"
                f"{result.stdout}{result.stderr}".strip()
            )
        return result


def choose_accelerator(config: dict[str, Any]) -> tuple[str, str]:
    if shutil.which(QEMU) is None:
        raise HarnessError(f"{QEMU} not found; install qemu-system-x86")
    result = run_command([QEMU, "-accel", "help"])
    available = (result.stdout + result.stderr).lower()
    kvm_reason = "/dev/kvm missing"
    if Path("/dev/kvm").exists():
        try:
            fd = os.open("/dev/kvm", os.O_RDWR)
            try:
                api_version = fcntl.ioctl(fd, KVM_GET_API_VERSION, 0)
            finally:
                os.close(fd)
            if api_version >= 12 and "kvm" in available:
                return "kvm", f"/dev/kvm KVM_GET_API_VERSION={api_version}"
            kvm_reason = f"/dev/kvm present but KVM_GET_API_VERSION returned {api_version}"
        except OSError as exc:
            kvm_reason = f"/dev/kvm present but unusable: {exc.strerror}"
    if "tcg" not in available:
        raise HarnessError(
            f"neither KVM nor TCG is available: {kvm_reason}; QEMU reports accel: {available.strip()}"
        )
    return "tcg,thread=multi", f"{kvm_reason}; falling back to TCG"


def budgets(config: dict[str, Any], accelerator: str) -> dict[str, int]:
    prefix = "kvm" if accelerator == "kvm" else "tcg"
    timeouts = config["timeouts_seconds"]
    return {
        "boot": int(timeouts[f"{prefix}_boot"]),
        "snapshot_restore": int(timeouts[f"{prefix}_snapshot_restore"]),
        "test_suite": int(timeouts[f"{prefix}_test_suite"]),
    }


def wait_for_tcp(port: int, timeout: float) -> None:
    deadline = time.monotonic() + timeout
    last_error = "no attempt"
    while time.monotonic() < deadline:
        try:
            with socket.create_connection(("127.0.0.1", port), timeout=2):
                return
        except OSError as exc:
            last_error = str(exc)
            time.sleep(0.25)
    raise HarnessError(f"port 127.0.0.1:{port} did not open within {timeout:.0f}s: {last_error}")


def rtsp_probe(host: str, port: int, path: str, timeout: float = 5) -> str:
    request = (
        f"OPTIONS rtsp://{host}:{port}{path} RTSP/1.0\r\n"
        "CSeq: 1\r\n"
        "User-Agent: bittern-qemu-harness\r\n\r\n"
    )
    try:
        with socket.create_connection((host, port), timeout=timeout) as sock:
            sock.sendall(request.encode())
            response = sock.recv(4096)
    except OSError as exc:
        raise HarnessError(f"RTSP probe to {host}:{port}{path} failed: {exc}") from exc
    first = response.split(b"\r\n", 1)[0].decode("utf-8", "replace")
    if not first.startswith("RTSP/1.0 200"):
        raise HarnessError(f"RTSP probe to {host}:{port}{path} returned {first!r}")
    return first


def wait_ready(
    appliance: Vm,
    camera: Vm,
    config: dict[str, Any],
    accelerator: str,
    budget_seconds: float,
    *,
    cold_boot: bool,
) -> None:
    deadline = time.monotonic() + budget_seconds
    wait_for_tcp(appliance.ssh_port, budget_seconds)
    wait_for_tcp(camera.ssh_port, budget_seconds)
    last_error = "guest not ready"
    while time.monotonic() < deadline:
        try:
            appliance.ssh("test -e /run/bittern-harness-ready", timeout=10)
            camera.ssh("test -e /run/bittern-harness-ready", timeout=10)
            camera.ssh("systemctl is-active --quiet bittern-camera.service", timeout=10)
            appliance.ssh(
                f"ip -4 addr show dev cam0 | grep -q '{config['network']['cam']['appliance_address']}/24'",
                timeout=10,
            )
            if cold_boot:
                appliance.ssh("cloud-init status --wait >/dev/null", timeout=60)
                appliance.ssh("sudo -n docker info >/dev/null", timeout=30)
            rtsp_probe(
                "127.0.0.1",
                int(config["camera"]["host_rtsp_port"]),
                config["camera"]["rtsp_path"],
                timeout=5,
            )
            appliance.ssh(
                "bittern-rtsp-probe "
                f"{config['network']['cam']['camera_address']} 8554 "
                f"{config['camera']['rtsp_path']}",
                timeout=10,
            )
            return
        except (HarnessError, subprocess.TimeoutExpired) as exc:
            last_error = str(exc)
            time.sleep(1)
    raise HarnessError(
        f"guests did not become ready within {budget_seconds:.0f}s: {last_error}"
    )


def start_all(
    appliance: Vm,
    camera: Vm,
    config: dict[str, Any],
    accelerator: str,
    load_snapshot: bool,
) -> None:
    appliance.start(accelerator, load_snapshot)
    camera.start(accelerator, load_snapshot)
    state = load_state()
    state.update(
        {
            "accelerator": accelerator,
            "started_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
            "vms": {
                "appliance": {"pid": appliance.pid()},
                "camera": {"pid": camera.pid()},
            },
        }
    )
    save_state(state)


def stop_all(appliance: Vm, camera: Vm, config: dict[str, Any]) -> None:
    camera.stop()
    appliance.stop()
    state = load_state()
    state.pop("vms", None)
    state.pop("started_at", None)
    save_state(state)


def load_baseline(appliance: Vm, camera: Vm) -> None:
    log("restoring baseline snapshot on both guests")
    camera.load_snapshot()
    appliance.load_snapshot()


def save_baseline(appliance: Vm, camera: Vm) -> float:
    log("saving baseline snapshots")
    started = time.monotonic()
    appliance.save_snapshot()
    camera.save_snapshot()
    seconds = time.monotonic() - started
    log(f"baseline snapshots saved in {seconds:.1f}s")
    return seconds


def test_addresses(appliance: Vm, camera: Vm, config: dict[str, Any]) -> str:
    output = appliance.ssh(
        "ip -4 -o addr show dev lan0; "
        "ip -4 -o addr show dev cam0; "
        "ip route show default; "
        "cat /proc/sys/net/ipv6/conf/cam0/disable_ipv6"
    ).stdout
    if f"inet {config['network']['cam']['appliance_address']}/24" not in output:
        raise HarnessError(f"cam0 address missing:\n{output}")
    if "default via" not in output or "dev lan0" not in output:
        raise HarnessError(f"lan0 default route missing:\n{output}")
    if output.strip().splitlines()[-1].strip() != "1":
        raise HarnessError(f"IPv6 is not disabled on cam0:\n{output}")
    return f"cam0={config['network']['cam']['appliance_address']}/24, lan0 default via DHCP, IPv6 off"


def test_camera(appliance: Vm, camera: Vm, config: dict[str, Any]) -> str:
    camera_address = config["network"]["cam"]["camera_address"]
    path = config["camera"]["rtsp_path"]
    guest = appliance.ssh(
        f"bittern-rtsp-probe {camera_address} 8554 {path}"
    ).stdout.strip()
    host = rtsp_probe("127.0.0.1", int(config["camera"]["host_rtsp_port"]), path)
    return f"guest={guest}; host={host}"


def test_cam0_isolated(appliance: Vm, camera: Vm, config: dict[str, Any]) -> str:
    target = config["network"]["cam"]["appliance_address"]
    try:
        with socket.create_connection((target, 22), timeout=2):
            raise HarnessError(
                f"host unexpectedly reached the appliance on cam0 at {target}:22"
            )
    except OSError:
        pass
    return f"host has no route to {target} on cam0"


def test_snapshot_reset(appliance: Vm, camera: Vm, config: dict[str, Any]) -> str:
    marker = "/tmp/bittern-snapshot-marker"
    appliance.ssh(f"touch {marker}")
    load_baseline(appliance, camera)
    accelerator = load_state().get("accelerator", "tcg,thread=multi")
    wait_ready(
        appliance,
        camera,
        config,
        accelerator,
        budgets(config, accelerator)["snapshot_restore"],
        cold_boot=False,
    )
    appliance.ssh(f"test ! -e {marker}")
    return "loadvm removed a post-snapshot file and restored the network state"


TESTS = (
    ("addresses", test_addresses),
    ("camera-reachable", test_camera),
    ("cam0-isolated", test_cam0_isolated),
    ("snapshot-reset", test_snapshot_reset),
)


def run_tests(args: argparse.Namespace) -> int:
    config = load_config()
    require_tools()
    ensure_directories()
    appliance = Vm("appliance", config)
    camera = Vm("camera", config)
    if not all(
        path.exists()
        for path in (appliance.overlay, camera.overlay, appliance.seed, camera.seed)
    ):
        prepare(argparse.Namespace(force=False, refresh_image=False))
    accelerator, reason = choose_accelerator(config)
    limits = budgets(config, accelerator)
    log(f"accelerator: {accelerator} ({reason})")
    log(
        "budgets: "
        f"boot<={limits['boot']}s, restore<={limits['snapshot_restore']}s, "
        f"suite<={limits['test_suite']}s"
    )

    state = load_state()
    boot_seconds: float | None = state.get("cold_boot_seconds")
    snapshot_seconds: float | None = state.get("snapshot_seconds")
    if appliance.running() or camera.running():
        log("using already running guests")
        if not (appliance.has_snapshot() and camera.has_snapshot()):
            wait_ready(appliance, camera, config, accelerator, limits["boot"], cold_boot=True)
            snapshot_seconds = save_baseline(appliance, camera)
            state["snapshot_seconds"] = round(snapshot_seconds, 2)
            save_state(state)
    else:
        cold = not (appliance.has_snapshot() and camera.has_snapshot())
        started = time.monotonic()
        start_all(appliance, camera, config, accelerator, load_snapshot=not cold)
        if cold:
            log("cold boot; first boot installs Docker and the camera fixture")
            wait_ready(appliance, camera, config, accelerator, limits["boot"], cold_boot=True)
            boot_seconds = time.monotonic() - started
            if boot_seconds > limits["boot"]:
                raise HarnessError(
                    f"cold boot took {boot_seconds:.1f}s, budget is {limits['boot']}s"
                )
            log(f"cold boot: {boot_seconds:.1f}s (budget {limits['boot']}s)")
            snapshot_seconds = save_baseline(appliance, camera)
            state["cold_boot_seconds"] = round(boot_seconds, 2)
            state["snapshot_seconds"] = round(snapshot_seconds, 2)
            save_state(state)
        else:
            log("loaded baseline snapshots; skipping cold boot")
            wait_ready(
                appliance,
                camera,
                config,
                accelerator,
                limits["snapshot_restore"],
                cold_boot=False,
            )
            log(
                f"snapshot restore: {time.monotonic() - started:.1f}s "
                f"(budget {limits['snapshot_restore']}s)"
            )

    suite_started = time.monotonic()
    results: list[dict[str, Any]] = []
    for name, function in TESTS:
        step_started = time.monotonic()
        log(f"test {name}")
        load_baseline(appliance, camera)
        wait_ready(
            appliance,
            camera,
            config,
            accelerator,
            limits["snapshot_restore"],
            cold_boot=False,
        )
        detail = function(appliance, camera, config)
        elapsed = time.monotonic() - step_started
        results.append({"name": name, "result": "pass", "seconds": round(elapsed, 2), "detail": detail})
        log(f"  pass: {detail} ({elapsed:.1f}s)")
    suite_seconds = time.monotonic() - suite_started
    if suite_seconds > limits["test_suite"]:
        raise HarnessError(
            f"test suite took {suite_seconds:.1f}s, budget is {limits['test_suite']}s"
        )
    result_path = LOGS / f"test-results-{time.strftime('%Y%m%d-%H%M%S')}.json"
    result_path.write_text(
        json.dumps(
            {
                "accelerator": accelerator,
                "budgets": limits,
                "boot_seconds": None if boot_seconds is None else round(boot_seconds, 2),
                "snapshot_seconds": (
                    None if snapshot_seconds is None else round(snapshot_seconds, 2)
                ),
                "suite_seconds": round(suite_seconds, 2),
                "tests": results,
            },
            indent=2,
            sort_keys=True,
        )
        + "\n",
        encoding="utf-8",
    )
    log(f"suite passed in {suite_seconds:.1f}s (budget {limits['test_suite']}s)")
    log(f"results: {result_path}")
    return 0


def prepare(args: argparse.Namespace) -> int:
    config = load_config()
    require_tools()
    ensure_directories()
    for name in ("appliance", "camera"):
        vm = Vm(name, config)
        if vm.running():
            raise HarnessError(f"{name} is running; stop it before prepare --force")
    base_image = fetch_image(config, refresh=args.refresh_image)
    ssh_key = ensure_ssh_key(config)
    public_key = ssh_key.with_suffix(".pub").read_text(encoding="utf-8").strip()
    render_cloud_init(config, public_key)
    state = load_state()
    recorded_image = state.get("image_sha256")
    force = args.force or (
        recorded_image is not None and recorded_image != config["image"]["sha256"]
    )
    if force and recorded_image is not None and recorded_image != config["image"]["sha256"]:
        log("base image changed; recreating overlays")
    for name in ("appliance", "camera"):
        create_overlay(config, base_image, name, force=force)
    if force:
        # Fresh overlays have no baseline, so any timing from an older run is stale.
        state.pop("cold_boot_seconds", None)
        state.pop("snapshot_seconds", None)
    state["image_sha256"] = config["image"]["sha256"]
    state["prepared_at"] = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    save_state(state)
    log(f"prepared overlays in {VMS} and seeds in {SEEDS}")
    return 0


def bootstrap(args: argparse.Namespace) -> int:
    config = load_config()
    require_tools()
    ensure_directories()
    appliance = Vm("appliance", config)
    camera = Vm("camera", config)
    if not all(
        path.exists()
        for path in (appliance.overlay, camera.overlay, appliance.seed, camera.seed)
    ):
        prepare(argparse.Namespace(force=False, refresh_image=False))
    accelerator, reason = choose_accelerator(config)
    limits = budgets(config, accelerator)
    log(f"accelerator: {accelerator} ({reason})")
    started = time.monotonic()
    start_all(appliance, camera, config, accelerator, load_snapshot=not args.cold)
    cold = not (appliance.has_snapshot() and camera.has_snapshot()) or args.cold
    wait_ready(appliance, camera, config, accelerator, limits["boot"] if cold else limits["snapshot_restore"], cold_boot=cold)
    if cold:
        seconds = time.monotonic() - started
        if seconds > limits["boot"]:
            raise HarnessError(f"cold boot took {seconds:.1f}s, budget is {limits['boot']}s")
        log(f"cold boot: {seconds:.1f}s (budget {limits['boot']}s)")
        snapshot_seconds = save_baseline(appliance, camera)
        state = load_state()
        state["cold_boot_seconds"] = round(seconds, 2)
        state["snapshot_seconds"] = round(snapshot_seconds, 2)
        save_state(state)
    else:
        log(
            f"snapshot restore: {time.monotonic() - started:.1f}s "
            f"(budget {limits['snapshot_restore']}s)"
        )
    return 0


def reset(args: argparse.Namespace) -> int:
    config = load_config()
    appliance = Vm("appliance", config)
    camera = Vm("camera", config)
    if not (appliance.running() and camera.running()):
        raise HarnessError("guests are not running; run 'run.py boot' first")
    if not (appliance.has_snapshot() and camera.has_snapshot()):
        raise HarnessError("baseline snapshot is missing; run 'run.py boot' first")
    accelerator, _ = choose_accelerator(config)
    limits = budgets(config, accelerator)
    started = time.monotonic()
    load_baseline(appliance, camera)
    wait_ready(appliance, camera, config, accelerator, limits["snapshot_restore"], cold_boot=False)
    log(
        f"snapshot restore: {time.monotonic() - started:.1f}s "
        f"(budget {limits['snapshot_restore']}s)"
    )
    return 0


def stop(args: argparse.Namespace) -> int:
    config = load_config()
    stop_all(Vm("appliance", config), Vm("camera", config), config)
    return 0


def status(args: argparse.Namespace) -> int:
    config = load_config()
    state = load_state()
    print(f"accelerator: {state.get('accelerator', 'not started')}")
    print(f"started_at: {state.get('started_at', 'not started')}")
    for name in ("appliance", "camera"):
        vm = Vm(name, config)
        print(
            f"{name}: pid={vm.pid()} running={vm.running()} "
            f"snapshot={vm.has_snapshot()} serial={vm.serial_log}"
        )
    return 0


def console(args: argparse.Namespace) -> int:
    config = load_config()
    vm = Vm(args.vm, config)
    if not vm.serial_log.exists():
        raise HarnessError(f"serial log {vm.serial_log} does not exist")
    lines = vm.serial_log.read_text(encoding="utf-8", errors="replace").splitlines()
    print(f"# serial console: {vm.serial_log}")
    print("\n".join(lines[-args.lines :]))
    return 0


def probe_port(port: int, request: bytes, timeout: float = 6.0) -> tuple[str, str]:
    """Probe a host port that QEMU user networking forwards into a guest.

    QEMU's user-mode network stack completes the host-side TCP handshake itself, so
    connect() succeeds even when the guest drops the packet. A connection that is
    accepted or refused by the guest answers or resets immediately; a connection the
    guest firewall drops produces no answer at all. The distinction matters here:
    'no response' is the evidence that nftables dropped the packet.
    """
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as probe:
        probe.settimeout(3)
        try:
            probe.connect(("127.0.0.1", port))
        except OSError as exc:
            return "no-route", exc.strerror or str(exc)
        try:
            probe.sendall(request)
            probe.settimeout(timeout)
            response = probe.recv(256)
        except socket.timeout:
            return "dropped", f"no answer within {timeout:.0f}s"
        except ConnectionResetError:
            return "refused-by-guest", "the guest stack answered with a reset"
        except OSError as exc:
            return "closed", exc.strerror or str(exc)
        if not response:
            return "closed", "the guest closed the connection"
        first = response.split(b"\r\n", 1)[0].decode("utf-8", "replace")
        return "answered", first


def load_harness_rules() -> str:
    """Take the renderer's four-camera golden and add the harness SSH rule."""
    if not RENDERED_NFTABLES.exists():
        raise HarnessError(f"rendered nftables output missing: {RENDERED_NFTABLES}")
    rules = RENDERED_NFTABLES.read_text(encoding="utf-8")
    anchor = '        iifname "lo" accept\n'
    if rules.count(anchor) != 1:
        raise HarnessError(
            f"rendered nftables output must contain exactly one loopback accept in {RENDERED_NFTABLES}"
        )
    management = (
        "\n"
        "        # QEMU harness management only; the renderer does not emit this rule.\n"
        f"        {HARNESS_SSH_RULE}\n"
    )
    return rules.replace(anchor, anchor + management, 1)


def nft_rule_lines(text: str) -> list[str]:
    """Normalize nft output for comparison, dropping comments and blank lines.

    nft may reorder the elements of an anonymous set, for example the ICMPv6
    neighbour-discovery types. The set is unordered, so sort its elements before
    comparing the rendered input with the live table.
    """
    lines = []
    for line in text.splitlines():
        stripped = line.strip()
        if not stripped or stripped.startswith("#"):
            continue
        normalized = " ".join(stripped.split())

        def sort_set(match: re.Match[str]) -> str:
            elements = [element.strip() for element in match.group(1).split(",")]
            return "{ " + ", ".join(sorted(elements)) + " }"

        lines.append(re.sub(r"\{([^{}]*)\}", sort_set, normalized))
    return lines


def assert_rendered_rules_loaded(loaded: str, expected: str) -> None:
    """Compare the guest's live table with the rendered table, ignoring the SSH rule."""
    expected_lines = [
        line for line in nft_rule_lines(expected) if HARNESS_SSH_RULE not in line
    ]
    loaded_lines = [
        line for line in nft_rule_lines(loaded) if HARNESS_SSH_RULE not in line
    ]
    for index, (want, got) in enumerate(zip(expected_lines, loaded_lines), 1):
        if want != got:
            raise HarnessError(
                "loaded nftables differ from the rendered output at rule "
                f"{index}: expected {want!r}, got {got!r}"
            )
    if len(expected_lines) != len(loaded_lines):
        raise HarnessError(
            "loaded nftables have "
            f"{len(loaded_lines)} rules; the rendered output has {len(expected_lines)}"
        )


def firewall(args: argparse.Namespace) -> int:
    config = load_config()
    appliance = Vm("appliance", config)
    if not appliance.running():
        raise HarnessError("appliance is not running; run 'run.py boot' first")
    rules = load_harness_rules()
    # Reloading the same table name appends chains and fails, so drop the old tables first.
    # bittern_fixture is the name used by the hand-written fixture this replaced.
    appliance.ssh("sudo -n nft delete table inet bittern 2>/dev/null || true", timeout=30)
    appliance.ssh(
        "sudo -n nft delete table inet bittern_fixture 2>/dev/null || true", timeout=30
    )
    appliance.ssh("sudo -n nft -c -f -", input_text=rules, timeout=30)
    appliance.ssh("sudo -n nft -f -", input_text=rules, timeout=30)
    log("applied rendered nftables rules in the appliance guest (plus the harness SSH rule)")
    # The rendered table has no SSH rule; the harness added one for lan0. If that
    # rule is wrong this command is the last one that can run before the guest is unreachable.
    appliance.ssh("true", timeout=15)
    log("management SSH still works through the substituted lan0 rule")

    loaded = appliance.ssh("sudo -n nft list table inet bittern", timeout=30).stdout
    assert_rendered_rules_loaded(loaded, rules)
    log("guest loaded the rendered bittern table (harness SSH rule ignored)")

    listeners = appliance.ssh("ss -lnt", timeout=15).stdout
    frigate_listeners = [line for line in listeners.splitlines() if ":8971" in line]
    if not frigate_listeners or not any("127.0.0.1:8971" in line for line in frigate_listeners):
        raise HarnessError(f"Frigate is not listening on 127.0.0.1:8971:\n{listeners}")
    for line in frigate_listeners:
        if "0.0.0.0:8971" in line or "[::]:8971" in line:
            raise HarnessError(f"Frigate UI is listening beyond loopback: {line.strip()}")
    log("  Frigate UI listens on 127.0.0.1:8971 only")

    # In the pinned 0.18.2 image /api/version answers 401, so the login page is
    # the unauthenticated positive check for the loopback UI.
    appliance.ssh(
        "curl -fsS --max-time 5 -o /dev/null http://127.0.0.1:8971/", timeout=15
    )
    log("  frigate loopback 8971 inside guest: reachable (login page HTTP 200)")

    forwards = config["network"]["lan"]["hostfwd"]
    # These forwards exist so the negative assertions cannot pass merely because
    # the host has no route to the guest. nftables must drop the packets.
    checks = (
        ("frigate-internal", forwards["frigate_internal"], b"GET / HTTP/1.0\r\n\r\n"),
        ("go2rtc", forwards["go2rtc"], b"GET / HTTP/1.0\r\n\r\n"),
        (
            "rtsp",
            forwards["rtsp"],
            b"OPTIONS rtsp://127.0.0.1:8554/cam0 RTSP/1.0\r\nCSeq: 1\r\n\r\n",
        ),
        ("webrtc", forwards["webrtc"], b"GET / HTTP/1.0\r\n\r\n"),
    )
    for name, port, request in checks:
        outcome, detail = probe_port(int(port), request)
        if outcome != "dropped":
            raise HarnessError(
                f"{name} on host 127.0.0.1:{port} produced {outcome} ({detail}); "
                "a dropped packet produces no answer, so the firewall is not the boundary"
            )
        log(f"  {name} on host 127.0.0.1:{port}: dropped by nftables ({detail}) (expected)")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    subparsers = parser.add_subparsers(dest="command", required=True)

    prepare_parser = subparsers.add_parser("prepare", help="fetch the image and build overlays and seeds")
    prepare_parser.add_argument("--force", action="store_true", help="recreate overlays and seeds")
    prepare_parser.add_argument("--refresh-image", action="store_true", help="fetch the image again")
    prepare_parser.set_defaults(function=prepare)

    boot_parser = subparsers.add_parser("boot", help="boot the guests and save baseline snapshots")
    boot_parser.add_argument("--cold", action="store_true", help="ignore an existing snapshot")
    boot_parser.set_defaults(function=bootstrap)

    test_parser = subparsers.add_parser("test", help="boot if needed and run the harness tests")
    test_parser.set_defaults(function=run_tests)

    reset_parser = subparsers.add_parser("reset", help="restore the baseline snapshot")
    reset_parser.set_defaults(function=reset)

    stop_parser = subparsers.add_parser("stop", help="stop both guests")
    stop_parser.set_defaults(function=stop)

    status_parser = subparsers.add_parser("status", help="show guest state")
    status_parser.set_defaults(function=status)

    console_parser = subparsers.add_parser("console", help="print recent serial console output")
    console_parser.add_argument("--vm", choices=("appliance", "camera"), default="appliance")
    console_parser.add_argument("--lines", type=int, default=100)
    console_parser.set_defaults(function=console)

    firewall_parser = subparsers.add_parser(
        "firewall", help="apply the rendered nftables and probe lan0 ports"
    )
    firewall_parser.set_defaults(function=firewall)

    args = parser.parse_args()
    try:
        return int(args.function(args))
    except HarnessError as exc:
        print(f"qemu-harness: error: {exc}", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        print("qemu-harness: interrupted", file=sys.stderr)
        return 130


if __name__ == "__main__":
    raise SystemExit(main())
