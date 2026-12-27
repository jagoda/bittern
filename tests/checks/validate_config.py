#!/usr/bin/env python3
"""Reference validator for Bittern's appliance.yaml schema version 7.

This is a development check, not the product CLI. It uses a real JSON Schema
validator for structural rules and a small set of explicit cross-field checks
for semantic rules. See schema/validation.md for the contract.

Usage:
    python3 tests/checks/validate_config.py [CONFIG]
    python3 tests/checks/validate_config.py --suite tests/schema/cases.json

Each error is printed as: JSON_PATH: RULE: MESSAGE
The script never reads secrets and never accesses the network.
"""

from __future__ import annotations

import argparse
import base64
import copy
import ipaddress
import json
import posixpath
import re
import sys
from pathlib import Path
from zoneinfo import ZoneInfo, ZoneInfoNotFoundError

ROOT = Path(__file__).resolve().parents[2]
SCHEMA_PATH = ROOT / "schema" / "appliance.schema.json"
EXAMPLE_PATH = ROOT / "schema" / "examples" / "four-cameras.yaml"
CASES_PATH = ROOT / "tests" / "schema" / "cases.json"
# MAX_PRE_CAPTURE in the pinned Frigate 0.18.3 source (frigate/const.py),
# verified 2026-12-14.
MAX_PRE_CAPTURE = 60

try:
    import yaml
except ModuleNotFoundError as exc:
    missing = "python3-yaml" if exc.name == "yaml" else exc.name
    print(
        f"dependency: missing {missing}; install with: "
        "sudo apt-get install python3-yaml python3-jsonschema",
        file=sys.stderr,
    )
    raise SystemExit(2)

try:
    from jsonschema import Draft202012Validator, FormatChecker
except ModuleNotFoundError as exc:
    missing = "python3-jsonschema" if exc.name == "jsonschema" else exc.name
    print(
        f"dependency: missing {missing}; install with: "
        "sudo apt-get install python3-yaml python3-jsonschema",
        file=sys.stderr,
    )
    raise SystemExit(2)


def json_path(parts: list[object]) -> str:
    path = "$"
    for part in parts:
        if isinstance(part, int):
            path += f"[{part}]"
        elif re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", str(part)):
            path += f".{part}"
        else:
            path += f"[{json.dumps(str(part))}]"
    return path


def load_document(path: Path) -> object:
    with path.open(encoding="utf-8") as handle:
        return yaml.safe_load(handle)


def load_schema() -> dict:
    with SCHEMA_PATH.open(encoding="utf-8") as handle:
        return json.load(handle)


def migrate_document(document: object) -> object:
    """Apply the same adjacent migrations as the Go product validator."""
    if not isinstance(document, dict):
        return document
    version = document.get("schema_version")
    if isinstance(version, bool) or not isinstance(version, int):
        return document
    if version == 1:
        document = migrate_v1_to_v2(document)
    version = document.get("schema_version")
    if version == 2:
        document = migrate_v2_to_v3(document)
    version = document.get("schema_version")
    if version == 3:
        document = migrate_v3_to_v4(document)
    version = document.get("schema_version")
    if version == 4:
        document = migrate_v4_to_v5(document)
    version = document.get("schema_version")
    if version == 5:
        document = migrate_v5_to_v6(document)
    version = document.get("schema_version")
    if version == 6:
        document = migrate_v6_to_v7(document)
    return document


def migrate_v1_to_v2(document: dict) -> dict:
    """Version 1 to version 2 changes the version and the recording shape."""
    result = copy.deepcopy(document)
    result["schema_version"] = 2
    storage = result.get("storage")
    if not isinstance(storage, dict):
        return result
    recording = storage.get("recording")
    if not isinstance(recording, dict):
        return result
    drives: list[dict[str, object]] = []
    if "device_role" in recording:
        drives.append({"device_role": recording.pop("device_role")})
    recording["drives"] = drives
    return result


def migrate_v2_to_v3(document: dict) -> dict:
    """Version 2 to version 3 changes only the version and adds no profiles."""
    result = copy.deepcopy(document)
    result["schema_version"] = 3
    return result


def migrate_v3_to_v4(document: dict) -> dict:
    """Version 3 to version 4 adds the owner configuration plane defaults.

    Existing fields, including retention and the time zone, are preserved.
    """
    result = copy.deepcopy(document)
    result["schema_version"] = 4
    result["recording"] = {
        "mode": "continuous",
        "pre_capture_seconds": 5,
        "post_capture_seconds": 5,
    }
    result["camera_management"] = {"automatic": True}
    result["detection"] = {"enabled": True, "objects": ["person"]}
    return result


def migrate_v4_to_v5(document: dict) -> dict:
    """Version 4 to version 5 adds the kiosk policy default."""
    result = copy.deepcopy(document)
    result["schema_version"] = 5
    result["kiosk"] = {"idle_timeout": "15m"}
    return result


def migrate_v5_to_v6(document: dict) -> dict:
    """Version 5 to version 6 adds the opt-in remote-access block."""
    result = copy.deepcopy(document)
    result["schema_version"] = 6
    result["remote_access"] = {
        "wireguard": {"enabled": False},
        "ssh": {"enabled": False, "authorized_keys": []},
    }
    return result


def migrate_v6_to_v7(document: dict) -> dict:
    """Version 6 to version 7 adds kiosk.enabled defaulting to true."""
    result = copy.deepcopy(document)
    result["schema_version"] = 7
    kiosk = result.get("kiosk")
    if isinstance(kiosk, dict) and "enabled" not in kiosk:
        kiosk["enabled"] = True
    return result


def parse_kiosk_idle_timeout(value: str) -> int:
    """Return whole minutes in a schema duration like 15m, 2h, or 1h30m."""
    match = re.fullmatch(r"(?:([0-9]+)h)?(?:([0-9]+)m)?", value)
    if not value or match is None:
        raise ValueError(f"kiosk idle timeout {value!r} is not a duration")
    hours = int(match.group(1) or 0)
    minutes = int(match.group(2) or 0)
    return hours * 60 + minutes


def structural_errors(document: object, schema: dict) -> list[tuple[list[object], str, str]]:
    validator = Draft202012Validator(schema, format_checker=FormatChecker())
    errors: list[tuple[list[object], str, str]] = []
    for error in validator.iter_errors(document):
        parts = list(error.path)
        if error.validator == "additionalProperties":
            for key in re.findall(r"'([^']+)'", error.message):
                errors.append((parts + [key], "schema.unknown-key", "unknown key"))
            continue
        if error.validator == "required":
            for key in re.findall(r"'([^']+)'", error.message):
                errors.append((parts + [key], "schema.required", "required property is missing"))
            continue
        errors.append((parts, f"schema.{error.validator}", error.message))
    return errors


def semantic_errors(document: dict) -> list[tuple[list[object], str, str]]:
    errors: list[tuple[list[object], str, str]] = []

    def add(parts: list[object], rule: str, message: str) -> None:
        errors.append((parts, rule, message))

    timezone = document["identity"]["timezone"]
    try:
        if timezone == "Local":
            raise ValueError("Local is not an IANA name")
        ZoneInfo(timezone)
    except (ZoneInfoNotFoundError, ValueError):
        add(
            ["identity", "timezone"],
            "identity.timezone-invalid",
            f"unknown IANA time zone {timezone!r}",
        )

    network = document["network"]
    lan = network["lan0"]
    cam = network["cam0"]
    cam_dhcp = cam["dhcp"]

    try:
        lan_net = ipaddress.ip_network(lan["subnet"], strict=True)
    except ValueError as exc:
        add(["network", "lan0", "subnet"], "network.subnet-invalid", str(exc))
        return errors

    try:
        cam_if = ipaddress.ip_interface(cam["address"])
    except ValueError as exc:
        add(["network", "cam0", "address"], "network.address-invalid", str(exc))
        return errors
    cam_net = cam_if.network

    if lan_net.overlaps(cam_net):
        add(
            ["network", "lan0", "subnet"],
            "network.subnet-overlap",
            f"lan0 subnet {lan_net} overlaps cam0 subnet {cam_net}",
        )

    def check_gateway(value: str, subnet: object, parts: list[object], label: str) -> None:
        gateway = ipaddress.ip_address(value)
        if gateway not in subnet:
            add(parts, "network.gateway-outside-subnet", f"{label} {gateway} is outside {subnet}")

    if "gateway" in lan:
        check_gateway(lan["gateway"], lan_net, ["network", "lan0", "gateway"], "lan0 gateway")
    check_gateway(
        cam_dhcp["gateway"],
        cam_net,
        ["network", "cam0", "dhcp", "gateway"],
        "cam0 DHCP gateway",
    )
    check_gateway(
        cam_dhcp["ntp_server"],
        cam_net,
        ["network", "cam0", "dhcp", "ntp_server"],
        "cam0 NTP server",
    )

    range_keys = ("pool_start", "pool_end", "reservation_start", "reservation_end")
    range_values: dict[str, ipaddress.IPv4Address] = {}
    for key in range_keys:
        address = ipaddress.ip_address(cam_dhcp[key])
        range_values[key] = address
        if address not in cam_net:
            add(
                ["network", "cam0", "dhcp", key],
                "network.dhcp-range-outside-subnet",
                f"{address} is outside {cam_net}",
            )

    if range_values["pool_start"] > range_values["pool_end"]:
        add(
            ["network", "cam0", "dhcp", "pool_start"],
            "network.dhcp-range-order",
            "pool_start must not be after pool_end",
        )
    if range_values["reservation_start"] > range_values["reservation_end"]:
        add(
            ["network", "cam0", "dhcp", "reservation_start"],
            "network.dhcp-range-order",
            "reservation_start must not be after reservation_end",
        )
    if not errors:
        pool = (int(range_values["pool_start"]), int(range_values["pool_end"]))
        reservation = (
            int(range_values["reservation_start"]),
            int(range_values["reservation_end"]),
        )
        if max(pool[0], reservation[0]) <= min(pool[1], reservation[1]):
            add(
                ["network", "cam0", "dhcp"],
                "network.dhcp-ranges-overlap",
                "the DHCP pool and reservation range must not overlap",
            )

    seen_ids: dict[str, int] = {}
    seen_addresses: dict[str, int] = {}
    seen_macs: dict[str, int] = {}
    pool = (int(range_values["pool_start"]), int(range_values["pool_end"]))
    for index, camera in enumerate(document["cameras"]):
        base = ["cameras", index]
        camera_id = camera["id"]
        if camera_id in seen_ids:
            add(
                base + ["id"],
                "cameras.duplicate-id",
                f"camera id is already used at cameras[{seen_ids[camera_id]}]",
            )
        else:
            seen_ids[camera_id] = index

        reserved = bool(camera.get("mac", "").strip())
        if reserved:
            mac = camera["mac"].strip().lower()
            if mac in seen_macs:
                add(
                    base + ["mac"],
                    "cameras.duplicate-mac",
                    f"camera MAC address is already used at cameras[{seen_macs[mac]}]",
                )
            else:
                seen_macs[mac] = index

        address_text = camera["address"]
        if address_text in seen_addresses:
            add(
                base + ["address"],
                "cameras.duplicate-address",
                f"camera address is already used at cameras[{seen_addresses[address_text]}]",
            )
        else:
            seen_addresses[address_text] = index

        address = ipaddress.ip_address(address_text)
        if address in lan_net:
            add(
                base + ["address"],
                "cameras.address-on-lan",
                f"camera address {address} is on the lan0 subnet {lan_net}",
            )
            continue
        if address not in cam_net:
            add(
                base + ["address"],
                "cameras.address-outside-cam0",
                f"camera address {address} is outside the cam0 subnet {cam_net}",
            )
            continue
        if address == cam_if.ip:
            add(
                base + ["address"],
                "cameras.address-conflicts-with-appliance",
                f"camera address {address} is the cam0 appliance address",
            )
        if address in (cam_net.network_address, cam_net.broadcast_address):
            add(
                base + ["address"],
                "cameras.address-network-or-broadcast",
                f"camera address {address} is a network or broadcast address",
            )
        if pool[0] <= int(address) <= pool[1] and not reserved:
            add(
                base + ["address"],
                "cameras.address-in-dhcp-pool",
                f"camera address {address} is inside the DHCP pool; add the camera mac for a reservation",
            )

    validate_wireguard(document, lan_net, cam_net, add)

    try:
        idle_minutes = parse_kiosk_idle_timeout(document["kiosk"]["idle_timeout"])
        if idle_minutes < 1 or idle_minutes > 12 * 60:
            raise ValueError(
                f"kiosk idle timeout {document['kiosk']['idle_timeout']!r} is outside 1m to 12h"
            )
    except ValueError as exc:
        add(["kiosk", "idle_timeout"], "kiosk.idle-timeout-out-of-range", str(exc))

    if document["recording"]["pre_capture_seconds"] > MAX_PRE_CAPTURE:
        add(
            ["recording", "pre_capture_seconds"],
            "recording.pre-capture-out-of-range",
            f"pre_capture_seconds {document['recording']['pre_capture_seconds']} "
            f"is above the Frigate maximum of {MAX_PRE_CAPTURE}",
        )

    recording = document["storage"]["recording"]
    if "mount_point" in recording:
        mount_point = posixpath.normpath(recording["mount_point"])
        allowed_roots = ("/mnt", "/media", "/run/media")
        allowed = mount_point == "/var/lib/bittern/media" or any(
            mount_point == root or mount_point.startswith(root + "/") for root in allowed_roots
        )
        if not allowed:
            add(
                ["storage", "recording", "mount_point"],
                "storage.os-drive-path",
                "recording mount point must be /var/lib/bittern/media or under /mnt, "
                "/media, or /run/media; this path is on the OS drive",
            )

    return errors


def valid_wireguard_key(value: str) -> bool:
    if not isinstance(value, str) or len(value) != 44 or not value.endswith("="):
        return False
    if value != value.strip() or any(ch.isspace() or ch == "\x00" for ch in value):
        return False
    if any(ch not in "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=" for ch in value[:-1]):
        return False
    try:
        decoded = base64.b64decode(value, validate=True)
    except Exception:
        return False
    return len(decoded) == 32


def valid_wireguard_endpoint(value: str) -> bool:
    if not isinstance(value, str) or value != value.strip() or not value:
        return False
    if any(ch.isspace() or ch == "\x00" for ch in value):
        return False
    if value.startswith("["):
        close = value.find("]")
        if close < 0 or close + 1 >= len(value) or value[close + 1] != ":":
            return False
        host = value[1:close]
        port_text = value[close + 2:]
    else:
        if value.count(":") != 1:
            return False
        host, port_text = value.rsplit(":", 1)
    if not host or not port_text.isdigit():
        return False
    port = int(port_text)
    if port < 1 or port > 65535:
        return False
    try:
        ipaddress.ip_address(host)
        return True
    except ValueError:
        pass
    if len(host) > 253 or host.endswith("."):
        return False
    labels = host.split(".")
    for label in labels:
        if not label or len(label) > 63 or label.startswith("-") or label.endswith("-"):
            return False
        if not re.fullmatch(r"[A-Za-z0-9-]+", label):
            return False
    return True


def validate_wireguard(document: dict, lan_net: object, cam_net: object, add) -> None:
    remote = document["remote_access"]
    wg = remote["wireguard"]
    base = ["remote_access", "wireguard"]
    enabled = wg.get("enabled", False)

    address = wg.get("address", "")
    if not isinstance(address, str) or not address.strip():
        if enabled:
            add(base + ["address"], "remote_access.wireguard-required", "address is required when remote access is enabled")
    else:
        try:
            if any(ch.isspace() for ch in address) or "%" in address:
                raise ValueError("invalid address")
            interface = ipaddress.ip_interface(address)
            if interface.ip.is_unspecified:
                raise ValueError("unspecified")
            if interface.ip in lan_net or interface.ip in cam_net:
                add(base + ["address"], "remote_access.wireguard-address-overlap", "tunnel address must not be on lan0 or cam0")
        except ValueError:
            add(base + ["address"], "remote_access.wireguard-address-invalid", "the tunnel address must be an IP address with a CIDR prefix")

    peer_key = wg.get("peer_public_key", "")
    if not isinstance(peer_key, str) or not peer_key.strip():
        if enabled:
            add(base + ["peer_public_key"], "remote_access.wireguard-required", "peer_public_key is required when remote access is enabled")
    elif not valid_wireguard_key(peer_key):
        add(base + ["peer_public_key"], "remote_access.wireguard-key-invalid", "peer_public_key must be a 32-byte base64 WireGuard key")

    endpoint = wg.get("endpoint", "")
    if not isinstance(endpoint, str) or not endpoint.strip():
        if enabled:
            add(base + ["endpoint"], "remote_access.wireguard-required", "endpoint is required when remote access is enabled")
    elif not valid_wireguard_endpoint(endpoint):
        add(base + ["endpoint"], "remote_access.wireguard-endpoint-invalid", "endpoint must be host:port")

    allowed = wg.get("allowed_ips", [])
    if not isinstance(allowed, list) or len(allowed) == 0:
        if enabled:
            add(base + ["allowed_ips"], "remote_access.wireguard-required", "allowed_ips is required when remote access is enabled")
    else:
        for index, raw in enumerate(allowed):
            path = base + ["allowed_ips", index]
            try:
                if not isinstance(raw, str) or any(ch.isspace() for ch in raw) or "%" in raw:
                    raise ValueError("invalid")
                network = ipaddress.ip_network(raw, strict=True)
                if str(network) != raw:
                    raise ValueError("not canonical")
            except ValueError:
                add(path, "remote_access.wireguard-allowed-ips-invalid", "allowed IPs must be CIDR networks without host bits")
                continue
            if network.prefixlen == 0:
                add(path, "remote_access.wireguard-allowed-ips-invalid", "allowed IP default route is not supported")
                continue
            if network.overlaps(lan_net) or network.overlaps(cam_net):
                add(path, "remote_access.wireguard-allowed-ips-overlap", "allowed IPs must not overlap lan0 or cam0")

    ssh = remote["ssh"]
    ssh_base = ["remote_access", "ssh"]
    if ssh.get("enabled", False) and not enabled:
        add(ssh_base + ["enabled"], "remote_access.ssh-requires-wireguard", "SSH requires the WireGuard tunnel to be enabled")
    seen_fingerprints: dict[str, int] = {}
    for index, line in enumerate(ssh.get("authorized_keys", [])):
        path = ssh_base + ["authorized_keys", index]
        try:
            fingerprint = openssh_key_fingerprint(line)
        except ValueError as exc:
            add(path, "remote_access.ssh-key-invalid", str(exc))
            continue
        if fingerprint in seen_fingerprints:
            add(path, "remote_access.ssh-key-duplicate", f"SSH key is already listed at authorized_keys[{seen_fingerprints[fingerprint]}]")
        else:
            seen_fingerprints[fingerprint] = index


def openssh_key_fingerprint(line: object) -> str:
    if not isinstance(line, str) or line != line.strip() or not line:
        raise ValueError("enter exactly one SSH public key line")
    if any(ord(ch) < 32 or ord(ch) == 127 for ch in line):
        raise ValueError("the SSH public key contains a control character")
    fields = line.split()
    if len(fields) < 2:
        raise ValueError("the SSH public key needs a key type and base64 key")
    key_type = fields[0]
    supported = {
        "ssh-ed25519",
        "ssh-rsa",
        "ecdsa-sha2-nistp256",
        "ecdsa-sha2-nistp384",
        "ecdsa-sha2-nistp521",
    }
    if key_type not in supported:
        raise ValueError("unsupported SSH key type")
    try:
        blob = base64.b64decode(fields[1], validate=True)
    except Exception:
        raise ValueError("the SSH public key is not valid base64")
    offset = 0

    def read_string() -> bytes:
        nonlocal offset
        if len(blob) - offset < 4:
            raise ValueError("the SSH public key blob is truncated")
        length = int.from_bytes(blob[offset:offset + 4], "big")
        offset += 4
        if length < 0 or length > len(blob) - offset:
            raise ValueError("the SSH public key blob is truncated")
        value = blob[offset:offset + length]
        offset += length
        return value

    wire_type = read_string()
    if wire_type != key_type.encode():
        raise ValueError("the SSH public key type does not match its blob")
    if key_type == "ssh-ed25519":
        key = read_string()
        if len(key) != 32 or not any(key):
            raise ValueError("an ssh-ed25519 key must contain a 32-byte public key")
    elif key_type.startswith("ecdsa-sha2-"):
        curve_name = key_type[len("ecdsa-sha2-"):]
        point_sizes = {"nistp256": 65, "nistp384": 97, "nistp521": 133}
        curve = read_string()
        if curve != curve_name.encode():
            raise ValueError("the ECDSA key curve does not match its type")
        point = read_string()
        if len(point) != point_sizes[curve_name] or not point or point[0] != 4:
            raise ValueError("the ECDSA public point has the wrong length or encoding")
    elif key_type == "ssh-rsa":
        e_raw = read_string()
        n_raw = read_string()
        def mpint(raw: bytes) -> int:
            if raw and raw[0] == 0:
                raw = raw[1:]
            return int.from_bytes(raw, "big")
        e = mpint(e_raw)
        n = mpint(n_raw)
        if e <= 0 or e % 2 == 0 or e.bit_length() > 32:
            raise ValueError("the RSA public exponent is invalid")
        if n.bit_length() < 2048 or n.bit_length() > 16384:
            raise ValueError("an ssh-rsa key must be at least 2048 bits and at most 16384 bits")
    if offset != len(blob):
        raise ValueError("the SSH public key blob has trailing data")
    return "SHA256:" + base64.b64encode(__import__("hashlib").sha256(blob).digest()).decode().rstrip("=")


def validate_document(document: object, schema: dict) -> list[tuple[list[object], str, str]]:
    document = migrate_document(document)
    errors = structural_errors(document, schema)
    if errors:
        return errors
    return semantic_errors(document)  # type: ignore[arg-type]


def format_error(error: tuple[list[object], str, str]) -> str:
    parts, rule, message = error
    return f"{json_path(parts)}: {rule}: {message}"


def display_path(path: Path) -> str:
    try:
        return path.resolve().relative_to(ROOT).as_posix()
    except ValueError:
        return str(path)


def run_suite(manifest_path: Path, schema: dict) -> int:
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    cases = manifest.get("cases", [])
    if not cases:
        print(f"schema: {display_path(manifest_path)}: no test cases", file=sys.stderr)
        return 1

    failures = 0
    for case in cases:
        name = case["name"]
        config_path = manifest_path.parent / case["file"]
        try:
            document = load_document(config_path)
            errors = validate_document(document, schema)
        except (OSError, yaml.YAMLError) as exc:
            print(f"FAIL: {name}: cannot read {display_path(config_path)}: {exc}")
            failures += 1
            continue

        expected = sorted(
            (item["path"], item["rule"]) for item in case.get("expected", [])
        )
        actual = sorted((json_path(parts), rule) for parts, rule, _ in errors)
        if actual == expected:
            print(f"PASS: {name}")
            continue

        failures += 1
        print(f"FAIL: {name} ({display_path(config_path)})")
        if errors:
            for error in errors:
                print(f"  actual:   {format_error(error)}")
        else:
            print("  actual:   (no errors)")
        expected_paths = {path for path, _ in expected}
        actual_paths = {path for path, _ in actual}
        for path, rule in expected:
            if (path, rule) not in actual:
                print(f"  expected: {path}: {rule}")
        for path in sorted(actual_paths - expected_paths):
            print(f"  unexpected path: {path}")

    if failures:
        print(f"schema: {failures} of {len(cases)} cases failed", file=sys.stderr)
        return 1
    print(f"schema: {len(cases)} cases passed")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description="Validate a Bittern appliance.yaml document.")
    parser.add_argument(
        "config",
        nargs="?",
        type=Path,
        default=EXAMPLE_PATH,
        help=f"configuration file to validate (default: {display_path(EXAMPLE_PATH)})",
    )
    parser.add_argument(
        "--suite",
        type=Path,
        help="run the fixture suite in this manifest instead of one configuration",
    )
    args = parser.parse_args()

    try:
        schema = load_schema()
    except (OSError, json.JSONDecodeError) as exc:
        print(f"schema: cannot read {display_path(SCHEMA_PATH)}: {exc}", file=sys.stderr)
        return 2

    if args.suite:
        return run_suite(args.suite, schema)

    try:
        document = load_document(args.config)
    except (OSError, yaml.YAMLError) as exc:
        print(f"schema: cannot read {display_path(args.config)}: {exc}", file=sys.stderr)
        return 2

    errors = validate_document(document, schema)
    for error in errors:
        print(format_error(error))
    if errors:
        return 1
    print(f"valid: {display_path(args.config)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
