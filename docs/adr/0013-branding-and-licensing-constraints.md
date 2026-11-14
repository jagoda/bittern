# 0013. Branding and licensing constraints

- Status: Accepted (license open)
- Date: 2026-11-14
- Deciders: project owner
- Related: [ADR-0003](./0003-frigate-as-nvr-engine.md),
  [ADR-0011](./0011-monorepo-layout-and-naming.md),
  [Frigate assessment](../research/frigate-assessment.md), [open questions](../open-questions.md)

## Context

Frigate's source code is MIT-licensed, which permits reuse with attribution. The names Frigate,
Frigate NVR, and Frigate+ are trademarks of Frigate, Inc. and are not covered by the code license.
The trademark policy requires forks and products to rename and remove the logo. Bittern is an
independent project and must not imply endorsement or official status.

Licensing varies by artifact:

- Frigate code is MIT.
- Frigate+ models are licensed only for cameras the user owns or operates. The terms prohibit
  deploying at customers' sites or bundling with hardware without a commercial license.
- The default bundled models are Apache-2.0.
- The ffmpeg builds used by Frigate are GPL.
- go2rtc is MIT.

Bittern's own license has not been chosen. The project must not add a LICENSE file or declare a
license in package metadata until an ADR accepts one.

## Decision

**Branding**

- The product is Bittern, an independent project. Do not use Frigate, Frigate NVR, or Frigate+ in
  product, binary, service, package, or domain names.
- Do not use the Frigate logo or visual identity. Bittern needs its own mark or none.
- Descriptive references are allowed: "Bittern is an appliance for Frigate NVR", "works with
  Frigate". The first prominent mention includes a disclaimer that Bittern is not affiliated with
  or endorsed by Frigate, Inc.
- The disclaimer appears in the README, the UI About page, and release notes.

**Frigate+**

- Do not bundle, preload, or enable Frigate+ models or services.
- A user may connect their own Frigate+ subscription under Frigate's terms. Bittern does not
  redistribute Frigate+ artifacts.
- Selling hardware with Frigate+ models preloaded requires a commercial license from Frigate, Inc.
  That is out of scope and needs a separate recorded decision.

**Third-party licenses**

- Keep upstream copyright and license notices intact.
- Generate an SBOM and a third-party notices file for every release.
- Review GPL obligations for bundled ffmpeg binaries before distributing an image, and comply with
  applicable source-offer requirements.
- Assume Apache-2.0 obligations for default models and MIT obligations for go2rtc.

**Bittern's own license**

- License: undecided. No LICENSE file is added and no license is declared in package metadata until
  an ADR accepts one.
- The choice is tracked in [open questions](../open-questions.md) and blocks any public release.
- The candidate set is at least Apache-2.0 and MIT. No decision is made here.

## Consequences

### Positive

- Clear separation from Frigate, Inc. reduces trademark and endorsement risk.
- The project avoids redistributing artifacts it has no right to redistribute.
- Release artifacts carry traceable third-party notices and an SBOM.
- Leaving the license undecided avoids granting rights before the owner decides.

### Negative / costs

- Every name, logo, domain, and package must pass branding review before release.
- The project cannot sell hardware with Frigate+ models preloaded.
- GPL compliance for ffmpeg requires source-offer work and legal review.
- Without a license the repository is not open source in practice, even if public. This blocks
  release and contribution clarity.
- The disclaimer and notices add friction to the UI and documentation.

### Follow-ups

- Write an ADR for the project license (at least Apache-2.0 versus MIT) and add the LICENSE file
  only after it is accepted.
- Perform trademark and domain clearance for Bittern before launch.
- Create a third-party notices file and wire SBOM generation into release.
- Obtain legal review of GPL ffmpeg distribution and of Frigate+ terms for any integration.
- Add branding review to the release checklist.
- Decide whether Bittern accepts contributions, and under what terms, before publishing.

## Alternatives considered

- Keep the Frigate name and logo for continuity. Rejected: violates the trademark policy and
  implies official status.
- Bundle Frigate+ models for a better out-of-box experience. Rejected: requires a commercial
  license and conflicts with the give-away model.
- Choose a license now without review. Rejected: it affects contributions, commercial use, and
  patent terms; it deserves its own ADR.
- Publish without a license and without a decision. Rejected as a long-term state; acceptable only
  as a temporary pre-release condition.
- Use a source-available or copyleft license. Not rejected on merit, but out of scope here; the
  open question records the candidate set.

## References

- Frigate trademark policy: <https://github.com/blakeblackshear/frigate/blob/dev/TRADEMARK.md>
- Frigate license: <https://github.com/blakeblackshear/frigate/blob/dev/LICENSE>
- Frigate+ terms: <https://plus.frigate.video/terms-and-conditions>
- [Frigate assessment](../research/frigate-assessment.md)
- [Open questions](../open-questions.md)
