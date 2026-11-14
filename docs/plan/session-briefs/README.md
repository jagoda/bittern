# Session briefs

A session brief is a one-page work order for a fresh agent: one branch, one deliverable, and enough
context to start without reading the whole repository. A brief points at the ADRs and the
[implementation plan](../implementation-plan.md); it does not restate or replace them.

## Briefs

| Brief | Tickets | Branch | Status |
| --- | --- | --- | --- |
| [P0 config compiler](p0-config-compiler.md) | BIT-001, BIT-002, BIT-003 | `p0/config-compiler` | ready |
| [P0 runtime harness](p0-runtime-harness.md) | BIT-004, BIT-005 | `p0/runtime-harness` | ready |
| [P0 hardware reconnaissance](p0-hardware-recon.md) | OQ-09, OQ-10 (no ticket) | `recon/hardware` | proposed |

Status values: `ready` means the brief can be started now. `proposed` means the brief is a draft
that needs a priority decision before a branch is opened.

## Rules

- A brief never overrides an Accepted ADR. If execution needs a different decision, write an ADR
  first and update [open questions](../../open-questions.md).
- One brief, one branch, one deliverable. Do not fold unrelated cleanup into a brief.
- Stop and ask when a ticket needs an open question answered; do not pick an answer silently.
- Commit on the brief's branch, do not push, and end with a short review report that lists the
  commands run and their result.
- Leave the repository in a state where the checks that exist still pass.

Read the [vision](../../vision.md), the [architecture](../../architecture.md), and the reading list
in the brief before starting. Decisions already taken are in the [ADR index](../../adr/README.md).
