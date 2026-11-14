# defaults

`defaults/` is the single home for product defaults: interface addresses, DHCP pools and
reservations, ports, timeouts, health-check intervals, channel URLs, and pinned component versions.
Defaults are chosen so a first boot is safe and predictable, and every one can be overridden in
`appliance.yaml` unless it is a security invariant. The file records why a value exists, not only
what it is.

## Boundaries

In scope:

- Default network values for `lan0` and `cam0`, including the `10.77.0.0/24` camera segment
- DHCP pool, reservation range, lease time, and NTP option defaults
- Firewall policy defaults and the exceptions that are deliberately not configurable
- Update channel URLs, timeouts, retention targets, and pinned versions

Out of scope:

- Site-specific configuration, which belongs in `appliance.yaml`
- Templates and rendered output (templates, agent)
- Secrets and generated device identity
- Frigate runtime policy that belongs in the managed Frigate config

Status: not implemented yet.

Related: [architecture](../docs/architecture.md), [ADR 0005 and ADR 0006](../docs/adr/README.md).
