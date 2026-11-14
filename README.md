# Bittern

**A quiet appliance for Frigate.**

Bittern is an open-source appliance layer around Frigate NVR: a reproducible OS image, a management
agent, and a small web UI that together turn a commodity two-NIC x86 mini-PC and a PoE switch into a
local-first camera appliance. Frigate does the video work. Bittern makes the device installable,
updatable, recoverable, and safe to hand to someone who does not want to administer a Linux server.

## Who it is for

- **The builder.** A technical person who flashes the image, joins the appliance to the house LAN,
  connects a PoE switch to the camera port, onboards cameras, and supports the device afterwards.
- **The operator.** A household member or small-site user who watches live views and recordings,
  receives alerts, and performs simple actions such as restarting a camera, without touching a shell
  or editing configuration files.
- **The future maintainer.** A developer or coding agent who inherits the project and needs the
  reasoning behind it, not just the code. The documentation set is written for this reader first.

## Status

Pre-implementation, documentation bootstrap only. This repository currently contains design
documentation and component README stubs: no application code, no image build, no CI, and no
release artifacts. The sequence of work to reach a first appliance release is in
[the implementation plan](docs/plan/implementation-plan.md). Facts about Frigate are dated
2026-11-14 and sourced in
[the Frigate assessment](docs/research/frigate-assessment.md).

## Shape of the appliance

```mermaid
flowchart LR
    ADMIN["Admin browser<br/>(house LAN)"] --> LAN0["lan0"]
    subgraph BITTERN["Bittern appliance"]
        LAN0 --> UI["bittern-ui"]
        UI --> AGENT["bitternd"]
        AGENT --> RENDER["renderer"]
        RENDER --> FRIGATE["Frigate container"]
        FRIGATE --> CAM0["cam0 (10.77.0.1)"]
    end
    CAM0 --> SWITCH["PoE switch"]
    SWITCH --> CAMS["Cameras<br/>(10.77.0.0/24)"]
```

The camera segment is a leaf network: DHCP and NTP only, no forwarding, and no general DNS. Remote
support, when enabled, runs over a Tailscale tailnet with outbound connections only. The full design
is in [docs/architecture.md](docs/architecture.md).

## What Bittern is not

- Not a fork of Frigate, and not a redistribution of a modified Frigate image.
- Not a cloud service. There is no Bittern account and no vendor backend.
- Not a turnkey commercial product with a warranty, support contract, or certification. It is a
  self-built appliance with a documented design.

## Documentation

| Document | What it covers |
| --- | --- |
| [docs/vision.md](docs/vision.md) | Problem, users, principles, v1 scope, and success criteria |
| [docs/architecture.md](docs/architecture.md) | Layers, network design, runtime components, config and update flows |
| [docs/adr/README.md](docs/adr/README.md) | Decision records and their current status |
| [docs/research/frigate-assessment.md](docs/research/frigate-assessment.md) | Dated findings on Frigate, licensing, security, and privacy |
| [docs/research/options-considered.md](docs/research/options-considered.md) | Alternatives evaluated before choosing Frigate |
| [docs/open-questions.md](docs/open-questions.md) | Undecided questions that must not be silently answered |
| [docs/plan/implementation-plan.md](docs/plan/implementation-plan.md) | Phased plan from documentation to a release |
| [docs/notes/2026-11-14-initial-design-session.md](docs/notes/2026-11-14-initial-design-session.md) | Narrative record of the founding design session |
| [AGENTS.md](AGENTS.md) | Working rules for coding agents in this repository |

## Prior art and relationship to Frigate

Bittern is an independent project. It uses Frigate unmodified as a container image, pinned by
digest, and treats Frigate's own UI and API as the NVR interface. Bittern is not affiliated with,
sponsored by, or endorsed by Frigate, Inc. The product name deliberately avoids the Frigate
trademark, and Bittern does not use the Frigate logo. Frigate, Frigate NVR, and Frigate+ are
trademarks of Frigate, Inc.; Frigate's trademark policy requires forks and products to rename and
remove the logo (verified 2026-11-14, see
[the assessment](docs/research/frigate-assessment.md)).

Bittern's own branding and naming constraints are recorded in ADR 0013, listed in the
[ADR index](docs/adr/README.md).

## License

Not yet decided. No `LICENSE` file exists in this repository, and nothing here should be treated as
licensed for reuse until an accepted decision record says otherwise. The options under consideration
and the questions that block a choice are tracked in
[docs/open-questions.md](docs/open-questions.md) and ADR 0013.

## Contributing

The project is not ready for external contributions. The design is still moving, and there is no
code to contribute to. If you are working in this repository anyway, read [AGENTS.md](AGENTS.md)
first: it defines the reading order, the documentation conventions, and the rules that keep the
design coherent.
