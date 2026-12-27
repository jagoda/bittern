#!/usr/bin/env python3
"""Tests for packaging/bittern-kiosk-session.sh.

The wrapper is exercised against a temporary DRM fixture, a root-owned-style
systemd credential copy of a generated certificate, and fake cage and Chromium
commands. No display, DRM device, root, or real browser is needed.
"""

from __future__ import annotations

import base64
import os
import shlex
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "packaging" / "bittern-kiosk-session.sh"

FAKE_CAGE = """#!/bin/sh
{
    printf 'cage\\0'
    for arg in "$@"; do
        printf '%s\\0' "$arg"
    done
} >> "$FAKE_KIOSK_LOG"
if [ -n "${FAKE_KIOSK_ENV_LOG:-}" ]; then
    {
        printf 'XKB_DEFAULT_RULES=%s\\n' "${XKB_DEFAULT_RULES-}"
        printf 'XKB_DEFAULT_MODEL=%s\\n' "${XKB_DEFAULT_MODEL-}"
        printf 'XKB_DEFAULT_LAYOUT=%s\\n' "${XKB_DEFAULT_LAYOUT-}"
        printf 'XKB_DEFAULT_VARIANT=%s\\n' "${XKB_DEFAULT_VARIANT-}"
        printf 'XKB_DEFAULT_OPTIONS=%s\\n' "${XKB_DEFAULT_OPTIONS-}"
    } > "$FAKE_KIOSK_ENV_LOG"
fi
exit 0
"""

FAKE_CHROMIUM = """#!/bin/sh
exit 0
"""

FAKE_FINDMNT = """#!/usr/bin/env python3
import os
import sys

mounts = [line for line in os.environ.get("FAKE_KIOSK_MOUNTS", "").splitlines() if line]
args = sys.argv[1:]
target = None
if "--target" in args:
    target = args[args.index("--target") + 1]
elif "-T" in args:
    target = args[args.index("-T") + 1]
if target is None:
    sys.exit(1)
matches = [m for m in mounts if target == m or target.startswith(m.rstrip("/") + "/")]
if not matches:
    sys.exit(1)
print(max(matches, key=len))
"""


class KioskSessionTest(unittest.TestCase):
    def setUp(self) -> None:
        if os.geteuid() == 0:
            self.skipTest("the kiosk wrapper refuses root; run this test as a normal user")
        self.temp = tempfile.TemporaryDirectory()
        self.base = Path(self.temp.name)
        self.runtime = self.base / "run"
        self.runtime.mkdir(mode=0o700)
        self.drm = self.base / "drm"
        self.connector = self.drm / "card0-HDMI-A-1"
        self.connector.mkdir(parents=True)
        self.set_connector("connected")
        self.credentials = self.base / "credentials"
        self.credentials.mkdir(mode=0o700)
        self.cert = self.base / "server.crt"
        self.key = self.base / "server.key"
        subprocess.run(
            [
                "openssl",
                "req",
                "-x509",
                "-newkey",
                "ec",
                "-pkeyopt",
                "ec_paramgen_curve:P-256",
                "-nodes",
                "-keyout",
                str(self.key),
                "-out",
                str(self.cert),
                "-subj",
                "/CN=bittern",
                "-days",
                "1",
            ],
            check=True,
            capture_output=True,
        )
        (self.credentials / "tls-cert").write_bytes(self.cert.read_bytes())
        self.fake_cage = self.base / "cage"
        self.fake_cage.write_text(FAKE_CAGE, encoding="utf-8")
        self.fake_cage.chmod(0o755)
        self.fake_chromium = self.base / "chromium"
        self.fake_chromium.write_text(FAKE_CHROMIUM, encoding="utf-8")
        self.fake_chromium.chmod(0o755)
        self.fake_findmnt = self.base / "findmnt"
        self.fake_findmnt.write_text(FAKE_FINDMNT, encoding="utf-8")
        self.fake_findmnt.chmod(0o755)
        self.log = self.base / "args.log"

    def tearDown(self) -> None:
        self.temp.cleanup()

    def set_connector(self, status: str) -> None:
        (self.connector / "status").write_text(status + "\n", encoding="utf-8")

    def environment(self, **overrides: str) -> dict[str, str]:
        env = os.environ.copy()
        env.update(
            {
                "BITTERN_KIOSK_DRM_DIR": str(self.drm),
                "BITTERN_KIOSK_CAGE": str(self.fake_cage),
                "BITTERN_KIOSK_CHROMIUM": str(self.fake_chromium),
                "BITTERN_KIOSK_FINDMNT": str(self.fake_findmnt),
                "BITTERN_KIOSK_RUNTIME_DIR": str(self.runtime),
                "BITTERN_KIOSK_WAIT_SECONDS": "0",
                "CREDENTIALS_DIRECTORY": str(self.credentials),
                "FAKE_KIOSK_LOG": str(self.log),
            }
        )
        env.pop("BITTERN_KIOSK_CERT", None)
        env.pop("BITTERN_KIOSK_PORT", None)
        env.pop("BITTERN_KIOSK_HOST", None)
        env.pop("BITTERN_KIOSK_URL", None)
        env.pop("BITTERN_KIOSK_RENDER_DEVICE", None)
        env.pop("FAKE_KIOSK_MOUNTS", None)
        env.pop("FAKE_KIOSK_ENV_LOG", None)
        env.update(overrides)
        return env

    def stage_script(self, managed_runtime: Path) -> Path:
        """Copy the wrapper with its managed runtime path staged under the temp tree."""
        text = SCRIPT.read_text(encoding="utf-8")
        original = "MANAGED_RUNTIME_DIR=/run/bittern-kiosk"
        self.assertIn(original, text)
        staged = self.base / "bittern-kiosk-session"
        staged.write_text(
            text.replace(
                original,
                f"MANAGED_RUNTIME_DIR={shlex.quote(str(managed_runtime))}",
                1,
            ),
            encoding="utf-8",
        )
        staged.chmod(0o755)
        return staged

    def run_wrapper(
        self,
        script: Path = SCRIPT,
        omit_runtime_dir: bool = False,
        **overrides: str,
    ) -> subprocess.CompletedProcess[str]:
        env = self.environment(**overrides)
        if omit_runtime_dir:
            env.pop("BITTERN_KIOSK_RUNTIME_DIR", None)
        return subprocess.run(
            [str(script)],
            env=env,
            text=True,
            capture_output=True,
            check=False,
        )

    def logged_arguments(self) -> list[str]:
        if not self.log.exists():
            return []
        parts = self.log.read_bytes().split(b"\0")
        if parts and parts[-1] == b"":
            parts = parts[:-1]
        return [part.decode("utf-8") for part in parts]

    def expected_spki(self) -> str:
        pub = subprocess.run(
            ["openssl", "x509", "-in", str(self.cert), "-pubkey", "-noout"],
            check=True,
            capture_output=True,
        ).stdout
        der = subprocess.run(
            ["openssl", "pkey", "-pubin", "-outform", "der"],
            input=pub,
            check=True,
            capture_output=True,
        ).stdout
        digest = subprocess.run(
            ["openssl", "dgst", "-sha256", "-binary"],
            input=der,
            check=True,
            capture_output=True,
        ).stdout
        return base64.b64encode(digest).decode("ascii")

    def test_no_connected_display_skips_without_starting_cage(self) -> None:
        self.set_connector("disconnected")
        result = self.run_wrapper()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("no connected DRM display", result.stderr)
        self.assertEqual(self.logged_arguments(), [])
        self.assertEqual(list(self.runtime.iterdir()), [])

    def test_missing_certificate_fails_closed(self) -> None:
        (self.credentials / "tls-cert").unlink()
        result = self.run_wrapper()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("appliance certificate is missing", result.stderr)
        self.assertEqual(self.logged_arguments(), [])

    def test_symlinked_certificate_and_runtime_are_refused(self) -> None:
        (self.credentials / "tls-cert").unlink()
        (self.credentials / "tls-cert").symlink_to(self.cert)
        result = self.run_wrapper()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("symlink certificate", result.stderr)

        (self.credentials / "tls-cert").unlink()
        (self.credentials / "tls-cert").write_bytes(self.cert.read_bytes())
        real_runtime = self.base / "real-run"
        real_runtime.mkdir(mode=0o700)
        linked_runtime = self.base / "linked-run"
        linked_runtime.symlink_to(real_runtime)
        result = self.run_wrapper(BITTERN_KIOSK_RUNTIME_DIR=str(linked_runtime))
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("symlink runtime directory", result.stderr)

    def test_managed_runtime_mountpoint_is_allowed(self) -> None:
        staged = self.stage_script(self.runtime)
        result = self.run_wrapper(
            script=staged,
            omit_runtime_dir=True,
            FAKE_KIOSK_MOUNTS=str(self.runtime),
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn(
            "bittern-kiosk-session: starting cage and Chromium on https://127.0.0.1:8443/ui",
            result.stderr,
        )
        args = self.logged_arguments()
        self.assertEqual(args[0], "cage")
        self.assertEqual(args[6], str(self.fake_chromium))
        sessions = [path for path in self.runtime.iterdir() if path.is_dir()]
        self.assertEqual(len(sessions), 1)

    def test_mountpoint_on_overridden_runtime_directory_is_refused(self) -> None:
        result = self.run_wrapper(FAKE_KIOSK_MOUNTS=str(self.runtime))
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("refusing a mountpoint as the runtime directory", result.stderr)
        self.assertNotIn("starting cage", result.stderr)
        self.assertEqual(self.logged_arguments(), [])
        self.assertEqual(list(self.runtime.iterdir()), [])

    def test_override_cannot_allow_managed_runtime_mountpoint(self) -> None:
        staged = self.stage_script(self.runtime)
        result = self.run_wrapper(
            script=staged,
            BITTERN_KIOSK_RUNTIME_DIR=str(self.runtime),
            FAKE_KIOSK_MOUNTS=str(self.runtime),
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("refusing a mountpoint as the runtime directory", result.stderr)
        self.assertNotIn("starting cage", result.stderr)
        self.assertEqual(self.logged_arguments(), [])
        self.assertEqual(list(self.runtime.iterdir()), [])

    def test_successful_session_pins_only_the_appliance_certificate(self) -> None:
        result = self.run_wrapper()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn(
            "bittern-kiosk-session: starting cage and Chromium on https://127.0.0.1:8443/ui",
            result.stderr,
        )
        args = self.logged_arguments()
        self.assertEqual(args[0], "cage")
        self.assertEqual(args[1:6], ["-s", "-d", "-m", "last", "--"])
        self.assertEqual(args[6], str(self.fake_chromium))
        chromium = args[7:]
        self.assertIn("--kiosk", chromium)
        self.assertIn("--ozone-platform=wayland", chromium)
        self.assertIn("--password-store=basic", chromium)
        self.assertIn("--hide-crash-restore-bubble", chromium)
        self.assertIn("--disable-translate", chromium)
        self.assertIn("--disable-pinch", chromium)
        self.assertIn("--disable-print-preview", chromium)
        self.assertIn("--overscroll-history-navigation=0", chromium)
        self.assertIn("--touch-events=enabled", chromium)
        self.assertIn("--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1", chromium)
        self.assertIn("--no-proxy-server", chromium)
        self.assertIn(
            "--ignore-certificate-errors-spki-list=" + self.expected_spki(), chromium
        )
        self.assertIn(
            "--enable-features=AcceleratedVideoDecoder,AcceleratedVideoDecodeLinuxGL",
            chromium,
        )
        self.assertNotIn("--enable-features=VaapiVideoDecoder", chromium)
        self.assertNotIn("--disable-accelerated-video-decode", chromium)
        self.assertNotIn("--no-sandbox", chromium)
        self.assertNotIn("--ignore-certificate-errors", chromium)
        self.assertEqual(chromium[-1], "https://127.0.0.1:8443/ui")

        profile_args = [arg for arg in chromium if arg.startswith("--user-data-dir=")]
        self.assertEqual(len(profile_args), 1)
        profile = Path(profile_args[0].split("=", 1)[1])
        self.assertTrue(profile.is_dir())
        self.assertEqual(profile.parent.parent, self.runtime)
        self.assertEqual(profile.parent.stat().st_mode & 0o777, 0o700)

        # A second run gets a fresh ephemeral session directory and does not
        # destroy the first one.
        self.log.unlink()
        second = self.run_wrapper()
        self.assertEqual(second.returncode, 0, second.stderr)
        sessions = [path for path in self.runtime.iterdir() if path.is_dir()]
        self.assertEqual(len(sessions), 2)

    def test_session_forces_deterministic_xkb_keymap_for_vt_switching(self) -> None:
        env_log = self.base / "xkb-env.log"
        result = self.run_wrapper(
            FAKE_KIOSK_ENV_LOG=str(env_log),
            XKB_DEFAULT_RULES="bogus",
            XKB_DEFAULT_MODEL="bogus",
            XKB_DEFAULT_LAYOUT="bogus",
            XKB_DEFAULT_VARIANT="bogus",
            XKB_DEFAULT_OPTIONS="srvrkeys:none",
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            env_log.read_text(encoding="utf-8").splitlines(),
            [
                "XKB_DEFAULT_RULES=evdev",
                "XKB_DEFAULT_MODEL=pc105",
                "XKB_DEFAULT_LAYOUT=us",
                "XKB_DEFAULT_VARIANT=",
                "XKB_DEFAULT_OPTIONS=",
            ],
        )

    def test_unreachable_local_endpoint_fails_with_the_contract(self) -> None:
        result = self.run_wrapper(
            BITTERN_KIOSK_WAIT_SECONDS="1",
            BITTERN_KIOSK_PORT="1",
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("did not accept connections within 1s", result.stderr)
        self.assertIn("--kiosk-listen 127.0.0.1:8443", result.stderr)
        self.assertEqual(self.logged_arguments(), [])

    def test_render_device_diagnostic_reports_access(self) -> None:
        device = self.base / "renderD128"
        device.write_text("", encoding="utf-8")
        device.chmod(0o600)
        result = self.run_wrapper(BITTERN_KIOSK_RENDER_DEVICE=str(device))
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn(
            f"hardware video decode render node is accessible: {device}",
            result.stderr,
        )

    def test_missing_render_device_warns_without_failing(self) -> None:
        missing = self.base / "missing-render"
        result = self.run_wrapper(BITTERN_KIOSK_RENDER_DEVICE=str(missing))
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn(f"warning: no render node at {missing}", result.stderr)
        self.assertIn("starting cage and Chromium", result.stderr)


if __name__ == "__main__":
    unittest.main()
