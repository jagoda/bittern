#!/bin/sh
# Copy repository-owned templates and the JSON Schema into the Go module.
#
# go:embed cannot reach outside agent/, so the Go build needs a local copy.
# This script is idempotent and rewrites the generated tree on every run. The
# generated tree is gitignored and must never be edited by hand.
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$script_dir/../.." && pwd)
dest="$repo_root/agent/internal/assets"

rm -rf "$dest/templates" "$dest/schema"
mkdir -p "$dest/templates" "$dest/schema"

# Copy templates only. templates/README.md documents the directory rather than
# feeding the renderer, so it stays out of the embedded tree.
find "$repo_root/templates" -type f ! -name 'README.md' -print | while IFS= read -r source; do
    relative=${source#"$repo_root/templates/"}
    mkdir -p "$dest/templates/$(dirname -- "$relative")"
    cp "$source" "$dest/templates/$relative"
done

cp "$repo_root/schema/appliance.schema.json" "$dest/schema/appliance.schema.json"
