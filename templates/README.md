# templates

`templates/` holds the inputs the renderer combines with `appliance.yaml` and the defaults. The set
covers systemd-networkd interface files, nftables rules, dnsmasq DHCP configuration, chrony NTP
configuration, the compose file, and Frigate config fragments for Git-managed mode. Templates are
data, not code: they contain no secrets and no site-specific values, only placeholders and the
comments needed to understand the intent.

## Boundaries

In scope:

- Template files for each generated system file, with their variable contracts documented
- Validation-friendly structure so generated output can be checked before apply
- Comments that explain security or compatibility choices, such as blocked ports and camera DHCP
  options

Out of scope:

- The rendering engine, validation, and apply pipeline (agent)
- Product default values (defaults)
- Secrets, credentials, and per-device identity (generated at first boot)
- Hand-maintained copies of generated files on a running appliance

Status: not implemented yet.

Related: [architecture](../docs/architecture.md), [ADR 0006](../docs/adr/README.md).
