#!/bin/sh
# Render the QEMU-only management variant of the firewall fixture.
# The committed product-like fixture does not allow SSH; the harness needs it to drive the guest.
set -eu
BASE=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
ROOT=$(CDPATH='' cd -- "$BASE/../../../.." && pwd)
OUT=${1:-"$ROOT/build/qemu/frigate-harness.nft"}
mkdir -p "$(dirname -- "$OUT")"
sed 's|^[[:space:]]*# __HARNESS_MANAGEMENT__$|        iifname "lan0" ct state new tcp dport 22 accept|' \
    "$BASE/frigate-fixture.nft" > "$OUT"
printf '%s\n' "$OUT"
