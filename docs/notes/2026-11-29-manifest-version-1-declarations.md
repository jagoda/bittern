# Manifest version 1 and payload declarations

- Date: 2026-11-29
- Status: landed. Supersedes the manifest version 2 carrier in
  [the unit delivery note](2026-11-28-unit-delivery-manifest-v2.md);
  [ADR 0041](../adr/0041-keep-the-app-bundle-manifest-at-version-1.md) records the decision.
- Related: [ADR 0029](../adr/0029-release-signing-and-key-custody.md),
  [ADR 0031](../adr/0031-update-channel-on-github-releases.md),
  [ADR 0036](../adr/0036-update-bundles-deliver-subsystem-changes.md),
  [ADR 0040](../adr/0040-update-starts-from-the-active-bundle.md),
  [the manifest v1 vector](../../tests/fixtures/release/manifest-v1/README.md),
  [the declarations v1 vector](../../tests/fixtures/release/declarations-v1/README.md),
  [principles EN-9](../principles.md#en-9-every-format-change-proves-the-oldest-supported-reader-can-see-and-install-a-release).

## Finding

A field device runs generation 7. Generation 11 declares units, so its manifest is
`manifest_version` 2 and its `compatibility.updater_min` is 2. The generation 7 verifier accepts only
version 1 and rejects an unknown top level field, so it refuses the generation 11 manifest at the
version check before it trusts a field. The release is invisible to the device. A newer CLI that
lists releases reports generation 11 as available because it reads version 2. The device cannot adopt
generation 11 or any later generation that keeps the version 2 field set.

The mechanism is general. An older reader has to fail closed on an unknown version, which is correct
under [ADR 0029](../adr/0029-release-signing-and-key-custody.md). The defect was putting an optional
addition behind a version the older reader must refuse. A version bump is only safe when a reader
that accepts the old form can still install a release the current tooling builds. Generation 11 had
no such release.

## Options and consequences

| Option | Consequence |
| --- | --- |
| Keep manifest version 2 | Every device older than the change stays walled. Recovery is a manual kit reinstall, and the next format change repeats the class. |
| Publish one version 1 bridge generation, then return to version 2 | A device that installs the bridge is fixed, because the active bundle's helper then reads version 2 ([ADR 0040](../adr/0040-update-starts-from-the-active-bundle.md)). A device that misses the bridge is walled again at the next version 2 release, and the bridge's own units are not applied by the old helper. This is a rescue, not a rule. |
| Move the declarations to a signed payload file and keep the manifest at version 1 | The old reader sees, verifies, and installs every release the tooling builds. It installs the declarations as an ordinary file and ignores them. The new reader parses and applies them. No second asset, signature, or release asset name. |
| Add the declarations as a field under version 1 | Rejected. The reader refuses unknown fields, so it is a breaking change with a misleading version. A lenient reader would silently skip units. |
| A separate signed declarations asset | Rejected. It adds a third artifact, a second signature, a second verification order, and a release asset list change for no new trust. |

The chosen option is the payload file. It is the only one that removes the wall for devices that
never install a bridge release, and it needs no new trust primitive.

## Authentication

The declarations document is `usr/lib/bittern/subsystems.json`. It is covered four ways:

1. `manifest.files` lists the document with its size, SHA-256, and mode 0644.
2. `manifest.payload.sha256` covers the archive that contains the document.
3. The detached Ed25519 signature covers the canonical manifest bytes, including both.
4. The update transaction requires the extracted and promoted tree to equal `manifest.files` exactly,
   and the declarations reader re-checks the file entry with `verifyDeclarationsFile`.

A declared unit source must already be in `manifest.files` with the same digest and mode, and the
helper re-reads it from the verified tree and checks both again. A bundle that claims a unit it does
not carry is refused with `declarations.unit-source` before any live write. A document that is not
listed in `files` is refused with `declarations.unlisted`; an unknown declarations schema version is
refused with `declarations.version`.

## What a generation 7 agent can now do

- See a release built by the current tooling: the chunk check reads a version 1 manifest with the
  field set it already knows.
- Verify it: the signature, the payload digest, and the file list are unchanged.
- Install it: the transaction extracts the declarations file and the unit source as ordinary payload
  files, commits the generation, and starts the new agent.

It cannot apply the declarations. That helper has no subsystem step. The unit becomes live only when
a later generation declares it and a helper that reads declarations runs that update. This is why the
packer does not raise `updater_min` for a declaration: the app fix is useful without the unit.

It also ignores a migration declaration. The packer emits unit declarations only, the `migrations`
array is reserved, and candidate migration code is still the open ADR 0036 `plan` slice. A future
migration delivery must set `updater_min` to the helper that applies it, because the old helper
cannot run the migration either.

## What still needs a decision

- The declarations file has `schema_version` 1. A future bump has to add the graceful skip path
  first, so an older declarations reader installs the app and keeps the existing units instead of
  refusing the bundle.
- The version 2 reader stays as a read-only legacy path until the published version 2 bundles are no
  longer a plausible manual rollback target.

## Tests

| Test | What it asserts |
| --- | --- |
| `TestV1OnlyAgentSeesVerifiesAndInstallsPackedRelease` | The current packer output passes the generation 7 field set, version, `updater_min`, signature, payload digest, and exact extracted file set. |
| `TestManifestV1OnlyReaderRejectsV2` | The old rule still refuses a version 2 manifest, so a future loosening is visible. |
| `TestManifestV1RejectsSubsystems` | A version 1 manifest with a `subsystems` field is refused. |
| `TestPackKeepsManifestV1AndCarriesDeclarationsInPayload` | A unit-bearing bundle emits version 1, keeps `updater_min` 1, and lists the declarations file with its digest and mode. |
| `TestManifestReadsDeclarationsFromPayload` | The manifest command validates the declarations against the archive file list. |
| `TestManifestRefusesDeclaredUnitNotCarried` | A document that names a unit the archive does not carry is refused. |
| `TestUpdateRefusesDeclaredUnitNotCarried` | The update refuses the same claim before any live write. |
| `TestUpdateRefusesConflictingDeclarationCarriers` | A legacy version 2 section and the payload document together are refused. |
| `TestDeclarationsVector` | The declarations canonical bytes and digest match the checked-in vector. |

## Next concrete step

Add the QEMU case from the ADR 0041 follow-ups: start the guest with the pre-ADR-0041 helper, install
a unit-bearing generation, assert the app committed, and assert the unit is absent. That proves the
transaction, not only the format gate.
