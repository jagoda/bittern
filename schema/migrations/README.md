# Migrations

No migrations exist yet. Schema version 1 is current, so there is no old document to migrate and no
version 2 to migrate to.

The migration contract, test requirements, and the version 2 stub layout are in
[validation.md](../validation.md#migration-contract). When a version 2 is accepted, this directory
gets `v1_to_v2/` with input fixtures, expected documents, a short change note, and the pure-function
test. Do not add migration logic before there is a version that needs it.

Related: [schema README](../README.md), [open questions](../../docs/open-questions.md).
