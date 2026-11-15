# Bittern POC payload

POC payload, not a product image. Version `@PAYLOAD_VERSION@`, commit
`@PAYLOAD_COMMIT@`.

This archive installs the Bittern CLI, the status and UI daemon, and the
first-boot unit on a manual Debian 13 amd64 test machine. It is the bridge to
the GK41 hardware run. It has no update path, no reset path, and no support for
any machine that cannot be reinstalled.

## Contents

| File | Purpose |
| --- | --- |
| `bittern` | Operator CLI: `detect`, `render`, `first-boot`, `setup-token` |
| `bitternd` | Status API and TLS wizard daemon |
| `bittern-first-boot.service` | Oneshot provisioning unit |
| `bitternd.service` | Status and UI daemon unit |
| `install.sh` | Checksum-verified POC installer |
| `SHA256SUMS` | Checksums for every file above and this README |

## Install

```sh
tar -xzf bittern-poc-@PAYLOAD_VERSION@-@PAYLOAD_COMMIT_SHORT@.tar.gz
cd bittern-poc-@PAYLOAD_VERSION@-@PAYLOAD_COMMIT_SHORT@
sudo ./install.sh
sudo reboot
```

`install.sh` installs `docker.io`, `docker-cli`, `docker-compose`, `nftables`,
`dnsmasq`, `chrony`, `curl`, and `ca-certificates` with
`--no-install-recommends`. Debian 13 splits the Docker CLI (`/usr/bin/docker`)
into `docker-cli`, which `docker.io` only recommends, so `docker-cli` is
listed explicitly. The installer checks both `/usr/bin/docker` and
`/usr/bin/docker-compose` after the package step.

`install.sh --dry-run --os-release PATH` verifies the payload and prints the
planned changes without installing anything. The os-release override exists for
testing on a non-Debian-13 machine; it does not relax the Debian 13 or amd64
checks. A dry run does not require `/etc/dnsmasq.conf` to exist; it prints the
planned include action. In a real run, if the dnsmasq package does not provide
`/etc/dnsmasq.conf`, the installer creates a minimal one containing
`conf-dir=/etc/dnsmasq.d/,*.conf`.

## Before first boot

- Format and mount the dedicated recording drive at
  `/var/lib/bittern/media` by UUID. The mount must be present before first
  boot, or first boot leaves storage unconfigured.
- Plug in the USB Coral before first boot so detection records it.
- Connect the house LAN to one NIC and leave the camera NIC unplugged until
  the first boot has proposed the roles.
- Keep a local console attached. The rendered firewall has no SSH accept rule.

The full checklist is `docs/runbooks/gk41-poc.md` in the Bittern repository.
