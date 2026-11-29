# Release manifest legacy vector v2

This directory is the checked-in canonical vector for the withdrawn manifest version 2 from ADR 0036
section 5. It carries one bundle-declared unit and one typed migration, so the legacy field set, the
canonical form, and the signing input stay fixed while the reader keeps a read-only compatibility
path.

The version 2 manifest is **not an output**. [ADR 0041](../../../../docs/adr/0041-keep-the-app-bundle-manifest-at-version-1.md)
withdrew it after a version 1-only device could not see a version 2 release. The release tooling emits
version 1 for every bundle, and the declarations live in
[`usr/lib/bittern/subsystems.json`](../declarations-v1/README.md). The reader still accepts this form
so an already-published bundle stays verifiable and a manual rollback to it does not depend on the
withdrawn writer.

| File | Content |
| --- | --- |
| `manifest.json` | The 1157 canonical manifest bytes, with no trailing newline |
| `manifest.sha256` | SHA-256 of `manifest.json` |
| `signing-input.bin` | The 28-byte domain prefix `bittern-release-manifest-v1\n` and the manifest |
| `signing-input.sha256` | SHA-256 of `signing-input.bin` |

Expected values:

| Check | Value |
| --- | --- |
| `wc -c < manifest.json` | `1157` |
| `sha256sum manifest.json` | `0e25336c650488efed2def1d53d4c39efe1fecbfa9f78f375e4ef45aab3c94da` |
| `wc -c < signing-input.bin` | `1185` |
| `sha256sum signing-input.bin` | `c4d970b90c3bb22d209b6bac2b8195f45e2f2afe9b26b1880e60c8f22ca1641c` |
| Unit source digest | `e082fe494bda1a6cd93285077b7e125ee7c27e90ba3bd2e23d28e8f9aed63950` |

The unit source is `usr/lib/bittern/units/bittern-bundle-example.service` and its canonical file entry
has the same digest and mode `0644`. The unit entry points at `/etc/systemd/system/` and declares
`enabled: true` and `reload: true`. The migration entry names `appliance-schema-2-to-3`.

Like the v1 vector, this is a canonical-form test, not a signable release. The key id is the
placeholder `2222...` and the payload digest is a placeholder. The tests substitute a per-run key id
before signing, as ADR 0029 section 9 requires.

The v1 vector remains unchanged at [manifest-v1](../manifest-v1/README.md). The verifier accepts both;
the release tooling emits version 1 for every bundle. The signature domain prefix stays
`bittern-release-manifest-v1\n` because it names the signature envelope, not the field set.

To regenerate `signing-input.bin`:

```sh
printf 'bittern-release-manifest-v1\n' > signing-input.bin
cat manifest.json >> signing-input.bin
sha256sum -c manifest.sha256 signing-input.sha256
```

Related: [ADR 0036](../../../../docs/adr/0036-update-bundles-deliver-subsystem-changes.md),
[the v1 vector](../manifest-v1/README.md), [the release verifier](../../../../agent/internal/release/verify.go).
