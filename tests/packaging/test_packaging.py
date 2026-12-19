#!/usr/bin/env python3
"""Packaging checks for the WireGuard remote-access image/installer slice.

These tests read the repository files only. They keep the image package list,
installer package list and post-install checks, kit payload membership, account
and sudoers sources, and default-off SSH behavior aligned. Runtime QEMU/HIL
checks for the tunnel, sshd listener and sudo over SSH remain separate.
"""

from __future__ import annotations

import os
import re
import shutil
import subprocess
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
            r"(?m)^u bittern-admin - .* /home/bittern-admin /bin/bash$",
            "bittern-admin needs a locked-password sysusers entry with /bin/bash and its home",
        )
        self.assertRegex(sysusers, r"(?m)^m bittern-admin sudo$")
        tmpfiles = read(TMPFILES)
        self.assertRegex(
            tmpfiles,
            r"(?m)^d /home/bittern-admin 0700 bittern-admin bittern-admin -$",
        )
        self.assertRegex(tmpfiles, r"(?m)^d /etc/bittern/ssh 0750 root root -$")
        sudoers = read(SUDOERS)
        rule_lines = [
            line.strip()
            for line in sudoers.splitlines()
            if line.strip() and not line.lstrip().startswith("#")
        ]
        self.assertEqual(rule_lines, ["bittern-admin ALL=(ALL:ALL) NOPASSWD: ALL"])

    def test_installer_installs_account_sudoers_and_authorized_keys_location(self) -> None:
        text = read(INSTALL)
        self.assertIn("ADMIN_USER=bittern-admin", text)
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
        self.assertIn('install -d -o root -g root -m 0750 /etc/bittern "$ADMIN_SSH_DIR" /var/lib/bittern', text)
        self.assertIn("install_root_file \"$SCRIPT_DIR/bittern-admin.sysusers.conf\"", text)
        self.assertIn("install_root_file \"$SCRIPT_DIR/bittern-admin.tmpfiles.conf\"", text)

    def test_ssh_is_disabled_by_default_and_never_masked(self) -> None:
        text = read(INSTALL)
        self.assertIn("SSH_UNITS='ssh.socket ssh.service'", text)
        body = function_body(text, "disable_ssh_by_default")
        self.assertIn("systemctl disable --now", body)
        self.assertIn("systemctl is-enabled", body)
        self.assertIn("systemctl is-active", body)
        self.assertIn("not masked", body)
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
