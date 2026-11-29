# 0041. Keep the app bundle manifest at version 1

*Subsystem declarations move out of the release manifest into a canonical payload file that the
version 1 manifest already covers by digest and per-file list, so an older agent can still see,
verify, and install every release while a newer agent applies the declarations.*

- Status: Accepted
- Date: 2026-11-29
- Deciders: maintainer
- Related: [ADR 0029](./0029-release-signing-and-key-custody.md),
  [ADR 0031](./0031-update-channel-on-github-releases.md),
  [ADR 0036](./0036-update-bundles-deliver-subsystem-changes.md),
  [ADR 0040](./0040-update-starts-from-the-active-bundle.md),
  [the manifest version 1 note](../notes/2026-11-29-manifest-version-1-declarations.md),
  [the unit delivery note](../notes/2026-11-28-unit-delivery-manifest-v2.md),
  [manifest v1 vector](../../tests/fixtures/release/manifest-v1/README.md),
  [declarations v1 vector](../../tests/fixtures/release/declarations-v1/README.md),
  [manifest implementation](../../agent/internal/release/manifest.go),
  [declarations implementation](../../agent/internal/release/declarations.go),
  [packer](../../agent/cmd/bittern-release/pack.go),
  [update verification](../../agent/internal/update/verify.go),
  [subsystem application](../../agent/internal/update/units.go)

## Context

[ADR 0036](./0036-update-bundles-deliver-subsystem-changes.md) section 5 made the app bundle
manifest version 2 when a bundle declared units or migrations, and the unit delivery change on
2026-11-28 implemented it ([the unit delivery
note](../notes/2026-11-28-unit-delivery-manifest-v2.md)). A version 2 bundle set
`compatibility.updater_min` to 2, the helper version that reads the section, and a version 1
manifest kept the old field set.

A reader that predates the change accepts only `manifest_version` 1 and rejects every unknown top
level field ([manifest.go](../../agent/internal/release/manifest.go), `validateManifestVersion`). It
checks the version before it trusts any field, which is the fail-closed behavior ADR 0029 requires.
The consequence was not considered when version 2 was chosen: an optional, additive feature was
carried in a place where the oldest reader has to refuse the whole release.

A field device recorded the result. The box runs generation 7. Generation 11 declares units, so its
manifest is version 2 and sets `updater_min` to 2. The generation 7 verifier refuses the manifest at
the version check and would also refuse `updater_min` 2, so the release is invisible to the device.
A newer CLI that lists releases reports generation 11 as available because it reads version 2. The
device cannot adopt generation 11 or any later generation until it installs a version 1 release that
was published after the change, and no such release exists. The format change created a one-way
wall.

The wall is a class, not one release. Every format change that an older reader must refuse at the
identity check will strand a device that is old enough, unless the oldest supported reader can still
see and install a release. The evidence and the principle are recorded in [the dated
note](../notes/2026-11-29-manifest-version-1-declarations.md) and `EN-9` in
[principles](../principles.md).

The rest of ADR 0036 is unchanged and still binding: the bounded unit allowlist, the migration
rules, the snapshot, the rollback, the ownership record, and the helper sandbox. This ADR replaces
only the manifest version decision and the carrier of the declarations.

## Decision

### 1. The manifest stays version 1 for every bundle

The release tooling emits `manifest_version` 1 for every app bundle, with the exact field set and
canonical bytes that the checked-in [v1 vector](../../tests/fixtures/release/manifest-v1/README.md)
fixes. A bundle that declares units is not a new manifest version. The tooling does not add a field,
does not reorder a key, and does not change the signature domain prefix
`bittern-release-manifest-v1\n`.

The reader still accepts a version 2 manifest that was already published, so an installed bundle
stays verifiable and a manual rollback to it does not depend on the withdrawn writer. Version 2 is a
read-only legacy input; it is never an output. A version 1 manifest that carries a `subsystems`
field is still refused with `manifest.version-field`, and an unknown top level field is still
refused with `manifest.unknown-field`, so a version 1 reader keeps failing closed on a malformed
manifest.

### 2. The declarations are a payload file

The subsystem declarations move to `usr/lib/bittern/subsystems.json` in the bundle payload. The
document is canonical JSON, sorted by key and byte order, with no whitespace and no trailing
newline. Its field set is:

| Field | Rule |
| --- | --- |
| `schema_version` | `1`. This versions the payload document, not the manifest. |
| `units` | Optional array. The ADR 0036 section 1 unit entries, sorted by `path`. |
| `migrations` | Optional array. The ADR 0036 section 1 migration entries, sorted by `id`. |

A present document declares at least one unit or migration. A bundle without a declaration does not
carry the file. The packer generates the document from the `usr/lib/bittern/units/<name>` build
convention, appends it to the archive with mode 0644, and lists it in the manifest `files` array with
its size, SHA-256, and mode. A build tree that already contains `usr/lib/bittern/subsystems.json` is
refused, because the document is generated, not authored.

A version 2 manifest that was already published keeps its manifest `subsystems` section, and the
update reads that section for that legacy bundle. A bundle that carries both the legacy section and
the payload document is refused with `declarations.conflict`, so there is exactly one declaration
source.

### 3. How the declarations are authenticated

There is no second artifact and no second signature. Four existing commitments cover the document,
in this order:

1. `manifest.files` names `usr/lib/bittern/subsystems.json` with the document's exact size, SHA-256,
   and mode 0644. A byte change, a truncation, or a mode change breaks the file entry.
2. `manifest.payload.sha256` commits to the archive that contains those bytes. The update verifies
   the archive digest before extraction, so a replaced payload is refused before the declarations
   are read.
3. The detached Ed25519 signature over the canonical manifest bytes commits to both the file entry
   and the payload digest. Until the signature verifies, no field is trusted.
4. The update transaction verifies the staged and promoted tree against `manifest.files` exactly:
   every path, size, digest, and mode, with no extra and no missing file. The declarations reader
   re-checks the file entry itself with `verifyDeclarationsFile`.

The unit entries then authenticate their source files. A declared unit `source` must already appear
in `manifest.files` with the same SHA-256 and mode, and the helper re-reads the source from the
verified bundle tree and checks the digest and mode again before it stages the unit. A bundle that
claims a unit it does not carry is refused with `declarations.unit-source` before any live write. A
declarations document that is present but not listed in `manifest.files` is refused with
`declarations.unlisted`, and an unknown `schema_version` is refused with `declarations.version`.

### 4. The packer does not raise `updater_min` for a declaration

A unit-bearing bundle installs on a helper that does not read declarations. The older helper verifies
the version 1 manifest, applies the payload, moves the pointer, and runs its own start and health
steps. It installs the declarations file and the unit source as ordinary payload files and does not
touch a unit path.

The packer therefore keeps `compatibility.updater_min` at the value the build passes, which is 1 for
the beta channel. A release that genuinely cannot run without its declared unit sets `updater_min` to
the helper version that applies declarations, and that is a visible, typed compatibility rejection
rather than an invisible format wall. The default stays 1 because the app fix is useful without the
unit and the unit can arrive on a later update.

The packer emits unit declarations only. The declarations schema reserves the `migrations` array, but
no step consumes a declared migration yet; candidate migration code is the open ADR 0036 `plan`
slice. When migration delivery lands it sets `updater_min` the same way, because a helper that
predates the declarations cannot apply the migration either.

### 5. The regression test

`TestV1OnlyAgentSeesVerifiesAndInstallsPackedRelease` in
[the packer tests](../../agent/cmd/bittern-release/pack_test.go) is the named regression test. It
packs a unit-bearing tree with the current tooling, signs it, and then reads it as a generation 7
agent would: it asserts the exact version 1 top level field set, `manifest_version` 1, and
`updater_min` at most 1; it verifies the signature and the payload digest; and it requires the
extracted file set to equal `manifest.files` exactly. A version 2 emission, or a new manifest field,
fails this test before it can strand a device.

`TestManifestV1OnlyReaderRejectsV2` keeps the old rule visible, so a future loosening of the reader
cannot quietly change what a version 1 device accepts. `TestUpdateRefusesDeclaredUnitNotCarried` and
`TestManifestRefusesDeclaredUnitNotCarried` cover the authentication refusal.

## Consequences

### Positive

- A generation 7 device can see, verify, and install every release the current tooling builds,
  including one that declares units. The wall is removed for every not-yet-updated device, not only
  for the ones that install a bridge release in time.
- The manifest field set, canonical form, signing input, and release asset list do not change. There
  is no second artifact, no second signature, and no new release asset.
- The declarations are still authenticated by the signature and the payload digest, and the
  allowlist, snapshot, rollback, and ownership rules are untouched.
- The version 1 reader's fail-closed rule stays intact. The compatibility problem is solved by not
  asking the old reader to understand a new version, not by loosening the reader.
- The declarations document has its own `schema_version`, so its format can change without touching
  the manifest.

### Negative / costs

- A helper that predates declarations installs the bundle but does not apply its units. The unit
  becomes live only when a later generation declares it again and a helper that reads declarations
  runs that update. This is the price of never breaking the old reader.
- A release that requires a unit must set `updater_min` explicitly. Forgetting it means the app
  installs without the unit rather than failing; the release review and the declarations tests have
  to catch that.
- The declarations document adds one payload file and one canonical form to test and maintain. The
  version 2 reader remains as legacy code until the published version 2 bundles are no longer a
  plausible rollback target.
- A declarations document with an unknown `schema_version` makes the update fail closed before any
  live write. A future declarations version change has to add a graceful skip for older readers
  before it ships, exactly as `EN-9` requires.
- The packer now generates a payload file, so the payload is not a pure copy of the build tree. The
  document is deterministic and tested, but the build tree is no longer the complete payload.

### Follow-ups

- Add a QEMU case that starts from a generation with the pre-ADR-0041 verifier and installs a
  unit-bearing release, then confirms the app is live and the unit is not. The Go regression test
  covers the format gate; the QEMU case covers the transaction.
- When the published version 2 bundles are no longer a plausible rollback target, remove the legacy
  version 2 reader and its vector.
- If declarations ever need a new `schema_version`, add the skip path first: an older reader must
  install the app and retain the existing unit set rather than refuse the bundle.
- Update the release preflight and the beta kit README to say that `updater_min` is a deliberate
  compatibility gate, not an automatic consequence of a unit declaration.

## Alternatives considered

- **Keep manifest version 2 and accept that pre-v2 agents cannot update.** This leaves the wall in
  place for every device older than the change. The only recovery is a manual kit reinstall, which
  the project treats as a defect, and a v1 bridge release only helps a device that installs it
  before the next v2 release. It also repeats the mistake for the next format change.
- **Publish one version 1 bridge generation, then return to version 2.** A version 1 generation can
  carry the new code, and after it commits the active bundle's helper reads version 2 (ADR 0040), so
  a device that installs the bridge is fixed. It does not fix a device that is offline during the
  bridge, that installs later from a factory image, or that misses the bridge for any other reason;
  that device is walled again at the next version 2 release. It also does not help with rollback to
  an older version 2 bundle if the reader is removed. It is a one-time rescue, not a format rule.
- **Keep the declarations in the manifest as an additive field under version 1.** The reader rejects
  every unknown field, so the field is not additive for an existing reader; it is a breaking change
  with a misleading version. A lenient reader that ignored it would silently skip units, which is
  worse than a visible rejection.
- **A separate signed declarations asset beside the manifest.** This adds a third release artifact,
  a second signature, a second fetch path, a second verification order, and a change to the release
  asset list and its naming check. The payload already has a digest and a per-file list, so the
  separate asset adds no trust and more failure modes.
- **Change the reader to ignore an unknown manifest version.** A version 1 reader that ignored a
  version 2 manifest would install a bundle whose declarations it cannot apply and whose field set
  it does not understand. That is a silent skip, not a compatible refusal, and it contradicts ADR
  0029's fail-closed rule. The right fix is to stop asking the old reader to parse a new version.

## References

- [ADR 0029: release signing and key custody](./0029-release-signing-and-key-custody.md)
- [ADR 0031: update channel on GitHub Releases](./0031-update-channel-on-github-releases.md)
- [ADR 0036: update bundles deliver subsystem changes](./0036-update-bundles-deliver-subsystem-changes.md)
- [ADR 0040: start the update from the active bundle](./0040-update-starts-from-the-active-bundle.md)
- [Manifest version 1 and payload declarations note](../notes/2026-11-29-manifest-version-1-declarations.md)
- [Unit delivery and manifest version 2 note](../notes/2026-11-28-unit-delivery-manifest-v2.md)
- [Manifest v1 vector](../../tests/fixtures/release/manifest-v1/README.md)
- [Declarations v1 vector](../../tests/fixtures/release/declarations-v1/README.md)
- [Update transaction specification](../notes/2026-11-22-update-transaction-spec.md)
- [Principles: EN-9](../principles.md)
