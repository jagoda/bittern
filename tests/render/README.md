# Render golden suite

`tests/render/` holds the committed contract for the BIT-003 renderer. Each valid case pairs an
`appliance.yaml` with an expected output tree. The Go test in `agent/internal/render` renders into a
temporary directory and compares the tree byte for byte.

| Case | Input | Expected output | Checks |
| --- | --- | --- | --- |
| `four-cameras` | `schema/examples/four-cameras.yaml` | `four-cameras/expected/` | The dual-NIC example with four cameras, a recording mount point, and no NIC match, so no `.link` file is emitted |
| `ipv6-off` | `ipv6-off/appliance.yaml` | `ipv6-off/expected/` | `cam0` is IPv4-only; Tailscale adds no inbound tailnet service rule; `lan0` matches by MAC and `cam0` by PCI path in the `.link` files |
| `overlap` | `overlap/appliance.yaml` | none | `lan0` and `cam0` overlap; validation fails at `$.network.lan0.subnet` with `network.subnet-overlap` and no file is written |

The `overlap` case deliberately has no `expected/` directory. The test asserts that validation fails
and that the output directory stays empty. `networkd/10-lan0.link` and `networkd/10-cam0.link` are
renderer output when the document has `network.*.match`; the files carry the same do-not-edit header
as every other generated file.

## Running

```sh
make render
```

This regenerates the embedded asset copy and runs the golden suite offline. The suite also renders
each valid case a second time from a fresh load and asserts the two trees are byte-identical.

Regenerate the expected files after an intentional renderer change:

```sh
cd agent && go test ./internal/render -update
```

Review the diff before committing. Do not hand-edit a file under an `expected/` directory; the
renderer is the source of truth and the test fails on any one-character drift.

## Validation hooks

The same test writes the rendered files to a temporary tree and runs the native checkers when they
are installed:

- `dnsmasq --test` on `dnsmasq/dnsmasq.conf`.
- `nft -c` on `nftables/bittern.nft`. In this container the check skips with
  `cache initialization failed: Operation not permitted`; the ruleset is not validated.
- `chronyd -p` on `chrony/chrony.conf`.

A missing checker skips that hook. A checker that rejects the output fails the test. Do not treat a
skip as a pass for the firewall.

Related: [tests](../README.md), [agent](../../agent/README.md), [schema validation](../../schema/validation.md).
