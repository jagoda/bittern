# Release declarations canonical vector v1

This directory is the checked-in canonical vector for the payload declarations document defined by
[ADR 0041](../../../../docs/adr/0041-keep-the-app-bundle-manifest-at-version-1.md). The document
carries the [ADR 0036](../../../../docs/adr/0036-update-bundles-deliver-subsystem-changes.md)
subsystem declarations in `usr/lib/bittern/subsystems.json` instead of in the release manifest, so
the manifest stays version 1 and an older agent can still see and install the release.

| File | Content |
| --- | --- |
| `declarations.json` | The 335 canonical declarations bytes, with no trailing newline |
| `declarations.sha256` | SHA-256 of `declarations.json` |

Expected values:

| Check | Value |
| --- | --- |
| `wc -c < declarations.json` | `335` |
| `sha256sum declarations.json` | `a7b828371bd4c0f1ff741f4f57f550d0a9a3505311e8aba4027f8908e80f338f` |
| Unit source digest | `e082fe494bda1a6cd93285077b7e125ee7c27e90ba3bd2e23d28e8f9aed63950` |

The unit source is `usr/lib/bittern/units/bittern-bundle-example.service`. The document is covered
twice by the signed v1 manifest: `files` names the document path with this size and digest, and
`payload.sha256` covers the archive that contains it. The document is not signed directly and has no
second signature.

The vector is a canonical-form test, not a release. It fixes the field set, the key order, and the
digest so a second implementation cannot drift.

To regenerate `declarations.sha256`:

```sh
sha256sum -c declarations.sha256
```

Related: [ADR 0041](../../../../docs/adr/0041-keep-the-app-bundle-manifest-at-version-1.md),
[the manifest v1 vector](../manifest-v1/README.md),
[the unit delivery note](../../../../docs/notes/2026-11-29-manifest-version-1-declarations.md).
