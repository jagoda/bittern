#!/usr/bin/env python3
"""Packaging checks for the WireGuard remote-access image/installer slice.

These tests read the repository files only. They keep the image package list,
installer package list and post-install checks, kit payload membership, account
and sudoers sources, and default-off SSH behavior aligned. Runtime QEMU/HIL
checks for the tunnel, sshd listener and sudo over SSH remain separate.
"""

from __future__ import annotations

import ctypes
import ctypes.util
import os
import re
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
INSTALL = ROOT / "packaging" / "install.sh"
CLEANUP = ROOT / "packaging" / "cleanup.sh"
PACKAGES_TXT = ROOT / "image" / "packages.txt"
MAKEFILE = ROOT / "Makefile"
QEMU_RUN = ROOT / "tests" / "qemu" / "run.py"
README_KIT = ROOT / "packaging" / "README-beta-kit.md"
IMAGE_README = ROOT / "image" / "README.md"
AGENT_PACKAGING_README = ROOT / "agent" / "packaging" / "README.md"
KIOSK_SERVICE = ROOT / "agent" / "packaging" / "bittern-kiosk.service"
KIOSK_TTY2_SERVICE = ROOT / "agent" / "packaging" / "bittern-kiosk-tty2.service"
KIOSK_WRAPPER = ROOT / "packaging" / "bittern-kiosk-session.sh"
NOTICES = ROOT / "THIRD_PARTY_NOTICES.md"
SYSUSERS = ROOT / "packaging" / "bittern-admin.sysusers.conf"
TMPFILES = ROOT / "packaging" / "bittern-admin.tmpfiles.conf"
SUDOERS = ROOT / "packaging" / "bittern-admin.sudoers"
NEW_KIT_FILES = (
    "bittern-admin.sysusers.conf",
    "bittern-admin.tmpfiles.conf",
    "bittern-admin.sudoers",
)
REQUIRED_PACKAGES = {
    "wireguard-tools",
    "openssh-server",
    "openssh-sftp-server",
    "sudo",
}
FAKE_INSTALL_SYSTEMCTL = """#!/usr/bin/env python3
import os
import sys
from pathlib import Path

root = Path(os.environ["FAKE_SYSTEMCTL_ROOT"])
args = sys.argv[1:]
with (root / "systemctl.log").open("a", encoding="utf-8") as log:
    log.write(" ".join(args) + "\\n")


def read_units(name: str) -> set[str]:
    path = root / name
    if not path.exists():
        return set()
    return {line for line in path.read_text(encoding="utf-8").splitlines() if line}


def write_units(name: str, units: set[str]) -> None:
    path = root / name
    path.write_text("".join(f"{unit}\\n" for unit in sorted(units)), encoding="utf-8")


command = args[0] if args else ""
if command == "list-unit-files":
    missing = set(os.environ.get("FAKE_MISSING_UNITS", "").split())
    unit = args[-1]
    if unit not in missing:
        print(unit)
    sys.exit(0)
if command == "is-enabled":
    unit = args[-1]
    if unit in read_units("enabled") or unit in set(
        os.environ.get("FAKE_STUBBORN_ENABLED", "").split()
    ):
        print("enabled")
        sys.exit(0)
    print("disabled")
    sys.exit(1)
if command == "is-active":
    unit = args[-1]
    if unit in read_units("active"):
        print("active")
        sys.exit(0)
    print("inactive")
    sys.exit(3)
if command in ("disable", "stop"):
    units = [arg for arg in args[1:] if not arg.startswith("-")]
    stop = "--now" in args or command == "stop"
    enabled_units = read_units("enabled")
    active_units = read_units("active")
    noop = set(os.environ.get("FAKE_DISABLE_NOOP", "").split())
    for unit in units:
        if unit in noop:
            continue
        if command == "disable":
            enabled_units.discard(unit)
        if stop:
            active_units.discard(unit)
    write_units("enabled", enabled_units)
    write_units("active", active_units)
    sys.exit(0)
sys.exit(0)
"""


def read(path: Path) -> str:
    return path.read_text(encoding="utf-8")


def installer_packages(text: str) -> list[str]:
    match = re.search(r"^PACKAGES='([^']*)'$", text, re.MULTILINE)
    if match is None:
        raise AssertionError("packaging/install.sh has no PACKAGES='...' assignment")
    return match.group(1).split()


def image_packages(text: str) -> list[str]:
    packages = []
    for line in text.splitlines():
        stripped = line.strip()
        if not stripped or stripped.startswith("#"):
            continue
        packages.append(stripped)
    return packages


def verify_payload_files(text: str) -> set[str]:
    match = re.search(r"verify_payload\(\) \{\n(.*?)\n\}", text, re.DOTALL)
    if match is None:
        raise AssertionError("packaging/install.sh has no verify_payload function")
    return set(re.findall(r"^\s*([A-Za-z0-9._-]+)\s*\\?$", match.group(1), re.MULTILINE))


def enable_units_body(text: str) -> str:
    match = re.search(r"^enable_units\(\) \{\n(.*?)^\}", text, re.MULTILINE | re.DOTALL)
    if match is None:
        raise AssertionError("packaging/install.sh has no enable_units function")
    return match.group(1)


def function_body(text: str, name: str) -> str:
    match = re.search(
        rf"^{re.escape(name)}\(\) \{{\n(.*?)^\}}",
        text,
        re.MULTILINE | re.DOTALL,
    )
    if match is None:
        raise AssertionError(f"packaging/install.sh has no {name} function")
    return match.group(1)


class PackagingTest(unittest.TestCase):
    def test_package_lists_match_and_include_remote_access_packages(self) -> None:
        install_text = read(INSTALL)
        image_text = read(PACKAGES_TXT)
        install_set = set(installer_packages(install_text))
        image_set = set(image_packages(image_text))
        self.assertEqual(install_set, image_set)
        self.assertTrue(REQUIRED_PACKAGES <= install_set)
        for package in sorted(REQUIRED_PACKAGES):
            self.assertIn(package, image_text)
        self.assertIn("--no-install-recommends", install_text)
        self.assertIn("sftp", install_text.lower())
        self.assertIn("sftp", image_text.lower())

    def test_kiosk_session_has_dri_groups_and_modern_vaapi_feature(self) -> None:
        service = read(KIOSK_SERVICE)
        self.assertRegex(service, r"(?m)^User=bittern-kiosk$")
        self.assertRegex(service, r"(?m)^SupplementaryGroups=video render$")
        self.assertRegex(service, r"(?m)^PAMName=bittern-kiosk$")
        wrapper = read(KIOSK_WRAPPER)
        self.assertIn(
            "--enable-features=AcceleratedVideoDecoder,AcceleratedVideoDecodeLinuxGL",
            wrapper,
        )
        self.assertNotIn("VaapiVideoDecoder", wrapper)
        self.assertNotIn("--no-sandbox", wrapper)

    def test_kiosk_admin_terminal_unit_and_kit_wiring(self) -> None:
        service = read(KIOSK_TTY2_SERVICE)
        self.assertRegex(service, r"(?m)^Type=oneshot$")
        self.assertRegex(service, r"(?m)^ExecStart=/usr/bin/bittern kiosk-terminal$")
        self.assertRegex(service, r"(?m)^User=root$")
        self.assertRegex(service, r"(?m)^PrivateDevices=no$")
        self.assertRegex(service, r"(?m)^Wants=bittern-console-login\.service$")
        self.assertRegex(service, r"(?m)^ConditionPathExists=/dev/tty0$")
        self.assertRegex(service, r"(?m)^ConditionPathExists=/dev/tty2$")
        self.assertRegex(service, r"(?m)^ConditionPathExists=/var/lib/bittern/auth\.json$")
        self.assertNotRegex(service, r"(?m)^\[Install\]$")
        self.assertNotIn("WantedBy=", service)

        install_text = read(INSTALL)
        verify = verify_payload_files(install_text)
        self.assertIn("bittern-kiosk-tty2.service", verify)
        self.assertIn(
            'install -o root -g root -m 0644 \\\n        "$SCRIPT_DIR/bittern-kiosk-tty2.service" \\\n        /etc/systemd/system/bittern-kiosk-tty2.service',
            install_text,
        )
        self.assertNotIn("bittern-kiosk-tty2.service", enable_units_body(install_text))

        cleanup_text = read(CLEANUP)
        units = re.search(r"^BITTERN_UNITS='([^']*)'$", cleanup_text, re.MULTILINE)
        self.assertIsNotNone(units)
        self.assertIn("bittern-kiosk-tty2.service", units.group(1).split())

        makefile = read(MAKEFILE)
        self.assertRegex(
            makefile,
            r'install -m 0644 agent/packaging/bittern-kiosk-tty2\.service "\$\$kit/bittern-kiosk-tty2\.service"',
        )
        qemu = read(QEMU_RUN)
        self.assertIn('"bittern-kiosk-tty2.service"', qemu)
        kit_readme = read(README_KIT)
        self.assertIn("`bittern-kiosk-tty2.service`", kit_readme)
        self.assertIn("`kiosk-terminal`", kit_readme)

        cli = read(ROOT / "agent" / "cmd" / "bittern" / "main.go")
        self.assertIn('case "kiosk-terminal":', cli)
        self.assertIn("runKioskTerminal", cli)
        helper = read(ROOT / "agent" / "cmd" / "bittern" / "kiosk_terminal.go")
        self.assertIn("len(args) != 0", helper)
        self.assertIn("SwitchToAdminTerminal", helper)
        enable_check = read(ROOT / "tests" / "checks" / "unit_enablement.py")
        self.assertIn('ON_DEMAND_UNITS = frozenset({"bittern-kiosk-tty2.service"})', enable_check)

    def test_kiosk_vt_switch_pins_xkb_keymap_and_maps_function_keys(self) -> None:
        service = read(KIOSK_SERVICE)
        for line in (
            "Environment=XKB_DEFAULT_RULES=evdev",
            "Environment=XKB_DEFAULT_MODEL=pc105",
            "Environment=XKB_DEFAULT_LAYOUT=us",
            "Environment=XKB_DEFAULT_VARIANT=",
            "Environment=XKB_DEFAULT_OPTIONS=",
        ):
            self.assertIn(line, service)
        wrapper = read(KIOSK_WRAPPER)
        for line in (
            "XKB_DEFAULT_RULES=evdev",
            "XKB_DEFAULT_MODEL=pc105",
            "XKB_DEFAULT_LAYOUT=us",
            "XKB_DEFAULT_VARIANT=",
            "XKB_DEFAULT_OPTIONS=",
        ):
            self.assertIn(line, wrapper)

        library = ctypes.util.find_library("xkbcommon")
        if not library:
            self.skipTest("libxkbcommon is not installed on this host")
        try:
            lib = ctypes.CDLL(library)
        except OSError as error:
            self.skipTest(f"libxkbcommon cannot be loaded: {error}")

        class Names(ctypes.Structure):
            _fields_ = [
                ("rules", ctypes.c_char_p),
                ("model", ctypes.c_char_p),
                ("layout", ctypes.c_char_p),
                ("variant", ctypes.c_char_p),
                ("options", ctypes.c_char_p),
            ]

        lib.xkb_context_new.argtypes = [ctypes.c_int]
        lib.xkb_context_new.restype = ctypes.c_void_p
        lib.xkb_keymap_new_from_names.argtypes = [
            ctypes.c_void_p,
            ctypes.c_void_p,
            ctypes.c_int,
        ]
        lib.xkb_keymap_new_from_names.restype = ctypes.c_void_p
        lib.xkb_state_new.argtypes = [ctypes.c_void_p]
        lib.xkb_state_new.restype = ctypes.c_void_p
        lib.xkb_state_update_mask.argtypes = [ctypes.c_void_p] + [ctypes.c_uint32] * 6
        lib.xkb_state_key_get_syms.argtypes = [
            ctypes.c_void_p,
            ctypes.c_uint32,
            ctypes.POINTER(ctypes.POINTER(ctypes.c_uint32)),
        ]
        lib.xkb_state_key_get_syms.restype = ctypes.c_int
        lib.xkb_keysym_get_name.argtypes = [
            ctypes.c_uint32,
            ctypes.c_char_p,
            ctypes.c_size_t,
        ]

        context = lib.xkb_context_new(0)
        self.assertTrue(context, "xkb_context_new failed")
        names = Names(b"evdev", b"pc105", b"us", b"", b"")
        keymap = lib.xkb_keymap_new_from_names(
            context, ctypes.byref(names), 0
        )
        self.assertTrue(keymap, "xkb_keymap_new_from_names failed for kiosk defaults")
        state = lib.xkb_state_new(keymap)
        self.assertTrue(state, "xkb_state_new failed")
        # Control and Alt (Mod1) depressed.
        lib.xkb_state_update_mask(state, (1 << 2) | (1 << 3), 0, 0, 0, 0, 0)
        keycodes = [67, 68, 69, 70, 71, 72, 73, 74, 75, 76, 95, 96]
        for index, keycode in enumerate(keycodes, start=1):
            syms = ctypes.POINTER(ctypes.c_uint32)()
            count = lib.xkb_state_key_get_syms(state, keycode, ctypes.byref(syms))
            self.assertEqual(
                count,
                1,
                f"F{index} on Ctrl+Alt returned {count} keysyms, want one",
            )
            buffer = ctypes.create_string_buffer(64)
            lib.xkb_keysym_get_name(syms[0], buffer, len(buffer))
            self.assertEqual(
                buffer.value.decode("ascii"),
                f"XF86Switch_VT_{index}",
                f"Ctrl+Alt+F{index} did not map to XF86Switch_VT_{index}",
            )

    def test_installer_verifies_remote_access_commands_and_paths(self) -> None:
        text = read(INSTALL)
        install_packages = function_body(text, "install_packages")
        for token in (
            "command -v wg",
            "/usr/sbin/sshd",
            "/usr/lib/openssh/sftp-server",
            "command -v sudo",
            "/usr/bin/ssh-keygen",
        ):
            self.assertIn(token, install_packages)
        self.assertIn("debian", text)

    def test_admin_account_and_sudoers_sources(self) -> None:
        sysusers = read(SYSUSERS)
        self.assertRegex(
            sysusers,
            r"(?m)^g bittern-admin -$",
            "bittern-admin needs an explicit dedicated group for the read-only authorized-keys path",
        )
        self.assertRegex(
            sysusers,
            r"(?m)^u bittern-admin - .* /home/bittern-admin /bin/bash$",
            "bittern-admin needs a locked-password sysusers entry with /bin/bash and its home",
        )
        self.assertRegex(sysusers, r"(?m)^m bittern-admin sudo$")
        tmpfiles = read(TMPFILES)
        self.assertRegex(
            tmpfiles,
            r"(?m)^d /home/bittern-admin 0700 bittern-admin bittern-admin -$",
        )
        self.assertRegex(tmpfiles, r"(?m)^d /etc/bittern 0750 root bittern-admin -$")
        self.assertRegex(tmpfiles, r"(?m)^d /etc/bittern/ssh 0750 root bittern-admin -$")
        sudoers = read(SUDOERS)
        rule_lines = [
            line.strip()
            for line in sudoers.splitlines()
            if line.strip() and not line.lstrip().startswith("#")
        ]
        self.assertEqual(rule_lines, ["bittern-admin ALL=(ALL:ALL) NOPASSWD: ALL"])

    def test_admin_authorized_keys_path_is_target_readable_and_secrets_stay_root_only(self) -> None:
        """Model the installed POSIX modes for bittern-admin, sshd's target user.

        sshd switches to bittern-admin while opening the authoritative
        authorized_keys file. The parent directories must be traversable and
        readable through the dedicated group but not writable by it, while
        secrets.yaml stays unreadable even after traversal becomes possible.
        """
        entries = {}
        for raw in read(TMPFILES).splitlines():
            line = raw.strip()
            if not line or line.startswith("#"):
                continue
            fields = line.split()
            if fields[0] == "d" and len(fields) >= 6:
                entries[fields[1]] = (int(fields[2], 8), fields[3], fields[4])
        self.assertEqual(entries["/etc/bittern"], (0o750, "root", "bittern-admin"))
        self.assertEqual(entries["/etc/bittern/ssh"], (0o750, "root", "bittern-admin"))
        self.assertEqual(entries["/home/bittern-admin"], (0o700, "bittern-admin", "bittern-admin"))

        group_members = {
            "root": (0, {0}),
            "bittern-admin": (1000, {1000, 27}),
            "unrelated": (1001, {1001}),
        }
        gids = {"root": 0, "bittern-admin": 1000}
        uids = {"root": 0, "bittern-admin": 1000, "unrelated": 1001}

        def allowed(mode: int, user: str, group: str, target: str, need: int) -> bool:
            owner_uid = uids[user]
            owner_gid = gids[group]
            target_uid, target_gids = group_members[target]
            if target_uid == owner_uid:
                bits = (mode >> 6) & 0o7
            elif owner_gid in target_gids:
                bits = (mode >> 3) & 0o7
            else:
                bits = mode & 0o7
            return bits & need == need

        # /etc itself is the stock 0755 root:root parent.
        self.assertTrue(allowed(0o755, "root", "root", "bittern-admin", 0o1))
        for directory in ("/etc/bittern", "/etc/bittern/ssh"):
            mode, owner, group = entries[directory]
            self.assertTrue(
                allowed(mode, owner, group, "bittern-admin", 0o1),
                f"{directory} is not traversable by bittern-admin",
            )
            self.assertTrue(
                allowed(mode, owner, group, "bittern-admin", 0o4),
                f"{directory} is not readable by bittern-admin",
            )
            self.assertFalse(
                allowed(mode, owner, group, "bittern-admin", 0o2),
                f"{directory} is writable by bittern-admin",
            )
            self.assertFalse(
                allowed(mode, owner, group, "unrelated", 0o1),
                f"{directory} is exposed to an unrelated user",
            )
        # Root-owned 0644 authorized_keys is readable by the target user and
        # not writable by it; OpenSSH StrictModes accepts root:root 0644.
        self.assertTrue(allowed(0o644, "root", "root", "bittern-admin", 0o4))
        self.assertFalse(allowed(0o644, "root", "root", "bittern-admin", 0o2))
        self.assertEqual(0o644 & 0o022, 0)
        # Root-owned 0600 secrets.yaml is unreadable by bittern-admin even
        # though the parent directory is now traversable.
        self.assertFalse(allowed(0o600, "root", "root", "bittern-admin", 0o4))
        self.assertFalse(allowed(0o600, "root", "root", "bittern-admin", 0o2))
        install_text = read(INSTALL)
        ensure_admin = function_body(install_text, "ensure_admin_user")
        self.assertIn("/etc/bittern/secrets.yaml", ensure_admin)
        self.assertIn('"600 root:root"', ensure_admin)
        self.assertIn('"644 root:root"', ensure_admin)
        self.assertIn("runuser", ensure_admin)

    def test_installer_installs_account_sudoers_and_authorized_keys_location(self) -> None:
        text = read(INSTALL)
        self.assertIn("ADMIN_USER=bittern-admin", text)
        self.assertIn("ADMIN_GROUP=bittern-admin", text)
        self.assertIn("ADMIN_HOME=/home/bittern-admin", text)
        self.assertIn("ADMIN_SYSUSERS_FILE=/usr/lib/sysusers.d/bittern-admin.conf", text)
        self.assertIn("ADMIN_TMPFILES_FILE=/usr/lib/tmpfiles.d/bittern-admin.conf", text)
        self.assertIn("ADMIN_SUDOERS_FILE=/etc/sudoers.d/bittern-admin", text)
        self.assertIn("ADMIN_SSH_DIR=/etc/bittern/ssh", text)
        self.assertIn('install_root_file "$_source" "$ADMIN_SUDOERS_FILE" 0440', text)
        self.assertIn('"$_visudo" -cf "$_source"', text)
        self.assertIn('"$_visudo" -cf "$ADMIN_SUDOERS_FILE"', text)
        self.assertIn('"$_au_password"', text)
        self.assertIn("'!'*|'*'", text)
        self.assertIn("systemd-sysusers", text)
        self.assertIn("systemd-tmpfiles --create", text)
        self.assertIn("ssh-keygen -A", text)
        self.assertIn(
            'run install -d -o root -g "$_bittern_config_group" -m 0750 /etc/bittern "$ADMIN_SSH_DIR"',
            text,
        )
        self.assertIn(
            'run install -d -o root -g root -m 0750 /var/lib/bittern',
            text,
        )
        self.assertIn('if getent group "$ADMIN_GROUP" >/dev/null 2>&1; then', text)
        self.assertIn("install_root_file \"$SCRIPT_DIR/bittern-admin.sysusers.conf\"", text)
        self.assertIn("install_root_file \"$SCRIPT_DIR/bittern-admin.tmpfiles.conf\"", text)
        ensure_admin = function_body(text, "ensure_admin_user")
        self.assertIn('getent group "$ADMIN_GROUP"', ensure_admin)
        self.assertIn("chown root:\"$ADMIN_GROUP\"", ensure_admin)
        self.assertIn('"root:$ADMIN_GROUP 750"', ensure_admin)
        self.assertIn('test -x /etc/bittern', ensure_admin)
        self.assertIn('test -r "$ADMIN_SSH_DIR"', ensure_admin)
        self.assertIn('test ! -w /etc/bittern', ensure_admin)
        self.assertIn("secrets.yaml", ensure_admin)
        self.assertIn("test -r \"$_au_secrets\"", ensure_admin)

    def test_ssh_is_disabled_by_default_and_never_masked(self) -> None:
        text = read(INSTALL)
        self.assertIn("SSH_UNITS='ssh.socket ssh.service'", text)
        body = function_body(text, "disable_ssh_by_default")
        self.assertIn("systemctl disable --now", body)
        self.assertIn('systemctl disable "$_ds_unit"', body)
        self.assertIn("ssh_session_active", body)
        self.assertIn("systemctl is-enabled", body)
        self.assertIn("systemctl is-active", body)
        self.assertIn("not masked", body)
        self.assertIn("SSH_CONNECTION", text)
        self.assertIn("SSH_TTY", text)
        self.assertIn("reboot", body)
        self.assertIn("SSH listener", body)
        self.assertNotIn("systemctl mask", text)
        self.assertIn("\ndisable_ssh_by_default\n", text)
        enabled = enable_units_body(text)
        self.assertNotIn("ssh.service", enabled)
        self.assertNotIn("ssh.socket", enabled)
        self.assertIn("getty@tty1.service", text)
        self.assertIn("getty@tty2.service", text)
        self.assertIn("bittern-kiosk", text)
        # No password authentication contract: the core-rendered sshd drop-in
        # is public-key only; packaging must document that boundary.
        readme = read(README_KIT)
        self.assertIn("PasswordAuthentication no", readme)
        self.assertIn("root-equivalent", readme.lower())

    def test_kiosk_console_disables_getty_without_stopping_active_tty(self) -> None:
        text = read(INSTALL)
        body = function_body(text, "configure_kiosk_console")
        self.assertIn("getty@tty1.service getty@tty2.service", body)
        self.assertIn('systemctl disable "$_kc_unit"', body)
        self.assertNotIn("disable --now", body)
        self.assertNotIn("systemctl stop", body)
        self.assertIn("systemctl is-enabled", body)
        self.assertNotIn("systemctl is-active", body)
        self.assertIn("next boot", body)
        self.assertIn("reboot", body)

    def test_ssh_session_detection_matches_only_product_ssh_cgroups(self) -> None:
        text = read(INSTALL)
        body = function_body(text, "ssh_session_active")
        self.assertIn("SSH_CONNECTION", body)
        self.assertIn("SSH_TTY", body)
        self.assertIn("/proc/", body)
        match = re.search(r"grep -Eq '([^']+)'", body)
        self.assertIsNotNone(match, "ssh_session_active has no cgroup grep pattern")
        pattern = match.group(1)
        for unit in ("ssh.service", "ssh.socket", "ssh@1-abc.service"):
            self.assertRegex(f"/system.slice/{unit}", pattern)
        self.assertNotRegex("/system.slice/bittern-harness-ssh.service", pattern)

    def make_fake_systemctl(self, root: Path) -> Path:
        bin_dir = root / "bin"
        bin_dir.mkdir()
        script = bin_dir / "systemctl"
        script.write_text(FAKE_INSTALL_SYSTEMCTL, encoding="utf-8")
        script.chmod(0o755)
        return bin_dir

    def run_installer_shell(
        self,
        functions: tuple[str, ...],
        invocation: str,
        *,
        enabled: tuple[str, ...] = (),
        active: tuple[str, ...] = (),
        dry_run: int = 0,
        extra_env: dict[str, str] | None = None,
        fake_env: dict[str, str] | None = None,
    ) -> tuple[subprocess.CompletedProcess[str], str, set[str], set[str]]:
        text = read(INSTALL)
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            bin_dir = self.make_fake_systemctl(root)
            (root / "enabled").write_text(
                "".join(f"{unit}\n" for unit in enabled), encoding="utf-8"
            )
            (root / "active").write_text(
                "".join(f"{unit}\n" for unit in active), encoding="utf-8"
            )
            bodies = [
                f"{name}() {{\n{function_body(text, name)}}}" for name in functions
            ]
            ssh_units = re.search(r"^SSH_UNITS=.*$", text, re.MULTILINE)
            self.assertIsNotNone(ssh_units, "install.sh has no SSH_UNITS assignment")
            script = root / "run.sh"
            script.write_text(
                "#!/bin/sh\n"
                "set -eu\n"
                f"DRY_RUN={dry_run}\n"
                f"{ssh_units.group(0)}\n"
                "log() { printf '%s\\n' \"$*\"; }\n"
                "warn() { printf 'warning: %s\\n' \"$*\" >&2; }\n"
                "die() { printf 'error: %s\\n' \"$*\" >&2; exit 1; }\n"
                + "\n".join(bodies)
                + "\n"
                + invocation
                + "\n",
                encoding="utf-8",
            )
            env = os.environ.copy()
            for key in ("SSH_CONNECTION", "SSH_TTY", "SSH_CLIENT"):
                env.pop(key, None)
            env.update(
                {
                    "PATH": f"{bin_dir}{os.pathsep}{env.get('PATH', '')}",
                    "FAKE_SYSTEMCTL_ROOT": str(root),
                }
            )
            if extra_env:
                env.update(extra_env)
            if fake_env:
                env.update(fake_env)
            result = subprocess.run(
                ["sh", str(script)],
                env=env,
                text=True,
                capture_output=True,
                check=False,
            )
            log_path = root / "systemctl.log"
            log = log_path.read_text(encoding="utf-8") if log_path.exists() else ""
            enabled_state = {
                line
                for line in (root / "enabled").read_text(encoding="utf-8").splitlines()
                if line
            }
            active_state = {
                line
                for line in (root / "active").read_text(encoding="utf-8").splitlines()
                if line
            }
        return result, log, enabled_state, active_state

    def test_kiosk_console_shell_keeps_active_getty_until_reboot(self) -> None:
        units = ("getty@tty1.service", "getty@tty2.service")
        result, log, enabled, active = self.run_installer_shell(
            ("configure_kiosk_console",),
            "configure_kiosk_console",
            enabled=units,
            active=units,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("disable getty@tty1.service", log)
        self.assertIn("disable getty@tty2.service", log)
        self.assertNotIn("--now", log)
        self.assertEqual(enabled, set())
        self.assertEqual(active, set(units))
        self.assertIn("ends at reboot", result.stdout)

    def test_kiosk_console_shell_dry_run_plans_disable_without_stop(self) -> None:
        units = ("getty@tty1.service", "getty@tty2.service")
        result, log, enabled, active = self.run_installer_shell(
            ("configure_kiosk_console",),
            "configure_kiosk_console",
            enabled=units,
            active=units,
            dry_run=1,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("+ systemctl disable getty@tty1.service", result.stdout)
        self.assertIn("would verify: systemctl is-enabled getty@tty1.service is not enabled", result.stdout)
        self.assertNotIn("--now", result.stdout)
        self.assertFalse(
            [line for line in log.splitlines() if line.startswith("disable")]
        )
        self.assertEqual(enabled, set(units))
        self.assertEqual(active, set(units))

    def test_kiosk_console_shell_fails_when_getty_stays_enabled(self) -> None:
        result, _, _, _ = self.run_installer_shell(
            ("configure_kiosk_console",),
            "configure_kiosk_console",
            enabled=("getty@tty1.service",),
            active=("getty@tty1.service",),
            fake_env={"FAKE_STUBBORN_ENABLED": "getty@tty1.service"},
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("still enabled after installation", result.stderr)

    def test_ssh_disable_shell_stops_units_from_console(self) -> None:
        units = ("ssh.socket", "ssh.service")
        result, log, enabled, active = self.run_installer_shell(
            ("ssh_session_active", "disable_ssh_by_default"),
            "disable_ssh_by_default",
            enabled=units,
            active=units,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("disable --now ssh.socket", log)
        self.assertIn("disable --now ssh.service", log)
        self.assertEqual(enabled, set())
        self.assertEqual(active, set())
        self.assertIn("disabled and stopped", result.stdout)
        self.assertNotIn("warning:", result.stderr)

    def test_ssh_disable_shell_keeps_active_session_alive(self) -> None:
        units = ("ssh.socket", "ssh.service")
        for name, value in (
            ("SSH_CONNECTION", "192.0.2.10 40000 192.0.2.20 22"),
            ("SSH_TTY", "/dev/pts/0"),
        ):
            with self.subTest(marker=name):
                result, log, enabled, active = self.run_installer_shell(
                    ("ssh_session_active", "disable_ssh_by_default"),
                    "disable_ssh_by_default",
                    enabled=units,
                    active=units,
                    extra_env={name: value},
                )
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertIn("disable ssh.socket", log)
                self.assertIn("disable ssh.service", log)
                self.assertNotIn("--now", log)
                self.assertEqual(enabled, set())
                self.assertEqual(active, set(units))
                self.assertIn("disabled for the next boot", result.stdout)
                self.assertIn("reboot", result.stderr)
                self.assertIn("SSH listener", result.stderr)

    def test_ssh_disable_shell_dry_run_matches_session_and_console(self) -> None:
        units = ("ssh.socket", "ssh.service")
        result, log, enabled, active = self.run_installer_shell(
            ("ssh_session_active", "disable_ssh_by_default"),
            "disable_ssh_by_default",
            enabled=units,
            active=units,
            dry_run=1,
            extra_env={"SSH_TTY": "/dev/pts/0"},
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn(
            "+ systemctl disable ssh.socket (next boot only; active SSH session stays up)",
            result.stdout,
        )
        self.assertIn("would verify: ssh.socket is not enabled", result.stdout)
        self.assertNotIn("disable --now", result.stdout)
        self.assertIn("reboot", result.stderr)
        self.assertEqual(log, "")
        self.assertEqual(enabled, set(units))
        self.assertEqual(active, set(units))

        console, console_log, console_enabled, console_active = self.run_installer_shell(
            ("ssh_session_active", "disable_ssh_by_default"),
            "disable_ssh_by_default",
            enabled=units,
            active=units,
            dry_run=1,
        )
        self.assertEqual(console.returncode, 0, console.stdout + console.stderr)
        self.assertIn("+ systemctl disable --now ssh.socket", console.stdout)
        self.assertIn(
            "would verify: ssh.socket is not enabled and not active", console.stdout
        )
        self.assertNotIn("warning:", console.stderr)
        self.assertEqual(console_log, "")
        self.assertEqual(console_enabled, set(units))
        self.assertEqual(console_active, set(units))

    def test_kit_payload_membership_for_new_admin_files(self) -> None:
        verify = verify_payload_files(read(INSTALL))
        makefile = read(MAKEFILE)
        qemu = read(QEMU_RUN)
        readme = read(README_KIT)
        for name in NEW_KIT_FILES:
            self.assertIn(name, verify, f"verify_payload is missing {name}")
            self.assertRegex(
                makefile,
                rf'install -m 0644 packaging/{re.escape(name)} "\$\$kit/{re.escape(name)}"',
                f"Makefile beta-payload is missing {name}",
            )
            self.assertIn(f'"{name}"', qemu, f"QEMU installer payload is missing {name}")
            self.assertIn(f"`{name}`", readme, f"beta kit README contents table is missing {name}")
            self.assertTrue((ROOT / "packaging" / name).is_file())

    def test_makefile_kit_payload_sources_are_verified_by_installer(self) -> None:
        makefile = read(MAKEFILE)
        verify = verify_payload_files(read(INSTALL))
        sources = re.findall(
            r'install -m 0644 (packaging|agent/packaging)/([A-Za-z0-9._-]+) "\$\$kit/([A-Za-z0-9._-]+)"',
            makefile,
        )
        self.assertGreater(len(sources), 10)
        for directory, source, destination in sources:
            self.assertIn(destination, verify, f"Makefile installs {source} but verify_payload omits {destination}")
            self.assertTrue((ROOT / directory / source).is_file(), f"missing kit source {directory}/{source}")

    def test_installer_and_cleanup_shell_syntax(self) -> None:
        for script in (INSTALL, CLEANUP):
            result = subprocess.run(
                ["sh", "-n", str(script)],
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertEqual(result.returncode, 0, f"sh -n failed for {script}: {result.stderr}")

    def test_cleanup_handles_admin_sudoers_and_sshd_state(self) -> None:
        text = read(CLEANUP)
        for token in (
            "bittern-admin",
            "/usr/lib/sysusers.d/bittern-admin.conf",
            "/usr/lib/tmpfiles.d/bittern-admin.conf",
            "/etc/sudoers.d/bittern-admin",
            "/home/bittern-admin",
            "/etc/ssh/sshd_config.d",
            "BITTERN_SSH_UNITS='ssh.service ssh.socket'",
            "remove-account",
            "remove-ssh",
            "systemctl disable --now",
        ):
            self.assertIn(token, text)
        self.assertNotIn("systemctl mask", text)

    def test_sudoers_source_passes_visudo_when_available(self) -> None:
        visudo = shutil.which("visudo") or (
            "/usr/sbin/visudo" if os.access("/usr/sbin/visudo", os.X_OK) else None
        )
        if visudo is None:
            self.skipTest("visudo is not installed on this host")
        result = subprocess.run(
            [visudo, "-cf", str(SUDOERS)],
            capture_output=True,
            text=True,
            check=False,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_sshd_dropin_precedence_and_effective_config(self) -> None:
        sshd = shutil.which("sshd")
        if sshd is None and os.access("/usr/sbin/sshd", os.X_OK):
            sshd = "/usr/sbin/sshd"
        ssh_keygen = shutil.which("ssh-keygen") or (
            "/usr/bin/ssh-keygen" if os.access("/usr/bin/ssh-keygen", os.X_OK) else None
        )
        if sshd is None or ssh_keygen is None:
            self.skipTest("sshd and ssh-keygen are not installed on this host")
        golden_dropin = (
            ROOT
            / "tests"
            / "render"
            / "remote-access"
            / "expected"
            / "ssh"
            / "sshd_config.d"
            / "00-bittern-remote-access.conf"
        )
        self.assertTrue(golden_dropin.is_file())
        with tempfile.TemporaryDirectory() as temp:
            base = Path(temp)
            dropin_dir = base / "sshd_config.d"
            dropin_dir.mkdir()
            shutil.copy2(golden_dropin, dropin_dir / golden_dropin.name)
            # A later Debian/cloud drop-in must not override the first-value
            # settings from the 00-bittern drop-in when Debian's sshd_config
            # Includes the directory before its own defaults.
            (dropin_dir / "50-cloud-init.conf").write_text(
                "PasswordAuthentication yes\n"
                "PermitRootLogin yes\n"
                "StrictModes no\n"
                "AuthorizedKeysFile .ssh/authorized_keys\n",
                encoding="utf-8",
            )
            host_key = base / "ssh_host_ed25519_key"
            subprocess.run(
                [ssh_keygen, "-q", "-t", "ed25519", "-N", "", "-f", str(host_key)],
                check=True,
                capture_output=True,
            )
            config = base / "sshd_config"
            config.write_text(
                f"Include {dropin_dir}/*.conf\n"
                f"HostKey {host_key}\n"
                "AuthorizedKeysFile .ssh/authorized_keys .ssh/authorized_keys2\n"
                "PasswordAuthentication yes\n"
                "PermitRootLogin yes\n"
                "StrictModes no\n"
                "UsePAM no\n"
                "Subsystem sftp /usr/lib/openssh/sftp-server\n",
                encoding="utf-8",
            )
            result = subprocess.run(
                [sshd, "-T", "-f", str(config)],
                capture_output=True,
                text=True,
                check=False,
            )
            if result.returncode != 0 and "No such file or directory" in result.stderr and "/run/sshd" in result.stderr:
                self.skipTest(f"sshd -T needs /run/sshd: {result.stderr.strip()}")
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            effective = {}
            for line in result.stdout.splitlines():
                parts = line.split(None, 1)
                if len(parts) == 2:
                    effective[parts[0]] = parts[1]
            self.assertEqual(effective.get("authorizedkeysfile"), "/etc/bittern/ssh/authorized_keys")
            self.assertEqual(effective.get("strictmodes"), "yes")
            self.assertEqual(effective.get("pubkeyauthentication"), "yes")
            self.assertEqual(effective.get("passwordauthentication"), "no")
            self.assertEqual(effective.get("kbdinteractiveauthentication"), "no")
            self.assertEqual(effective.get("permitrootlogin"), "no")
            self.assertEqual(effective.get("authenticationmethods"), "publickey")
            self.assertEqual(effective.get("allowusers"), "bittern-admin")
            self.assertEqual(effective.get("denyusers"), "root")
            self.assertEqual(effective.get("usepam"), "yes")

    def test_docs_and_notices_name_the_new_packages_and_tradeoff(self) -> None:
        notices = read(NOTICES)
        for package in ("wireguard-tools", "openssh-server", "openssh-sftp-server", "sudo"):
            self.assertIn(package, notices)
        image_readme = read(IMAGE_README)
        for package in sorted(REQUIRED_PACKAGES):
            self.assertIn(package, image_readme)
        self.assertIn("/etc/bittern/ssh", image_readme)
        self.assertIn("bittern-admin", image_readme)
        agent_readme = read(AGENT_PACKAGING_README)
        self.assertIn("bittern-admin", agent_readme)
        self.assertIn("ssh.service", agent_readme)
        kit_readme = read(README_KIT)
        for package in sorted(REQUIRED_PACKAGES):
            self.assertIn(package, kit_readme)
        self.assertIn("0440", kit_readme)
        self.assertIn("/etc/bittern/ssh", kit_readme)


if __name__ == "__main__":
    unittest.main()
