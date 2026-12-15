#!/bin/sh
# Regenerate defaults/timezones.txt from the system tzdata.
#
# The owner's time-zone select needs the full IANA list, not a hand-picked
# subset. The list is checked in so the image, the Go build and the tests read
# one deterministic value; this script is the only writer. It reads the host
# zoneinfo tree, skips the posix/ and right/ variants and the metadata files,
# keeps every zone name and link, and sorts the result. Re-run it after a
# tzdata update and commit the regenerated file.
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$script_dir/../.." && pwd)
zoneinfo=${ZONEINFO_ROOT:-/usr/share/zoneinfo}
output="$repo_root/defaults/timezones.txt"

if [ ! -d "$zoneinfo" ]; then
    printf 'generate-timezones: %s is not a zoneinfo tree; install tzdata first\n' "$zoneinfo" >&2
    exit 1
fi

version=$(sed -n '1s/^# version //p' "$zoneinfo/tzdata.zi" 2>/dev/null || true)
if [ -z "$version" ]; then
    version=unknown
fi

temporary=$(mktemp "$repo_root/defaults/.timezones.XXXXXX")
trap 'rm -f "$temporary"' EXIT HUP INT TERM

{
    printf '# IANA time zones for the configuration select.\n'
    printf '# Generated from tzdata %s by agent/scripts/generate-timezones.sh.\n' "$version"
    printf '# Do not edit by hand; re-run the script and commit the result.\n'
    find "$zoneinfo" -mindepth 1 \
        \( -path "$zoneinfo/posix" -o -path "$zoneinfo/posix/*" \
        -o -path "$zoneinfo/right" -o -path "$zoneinfo/right/*" \) -prune \
        -o \( -type f -o -type l \) -print |
        sed "s|^$zoneinfo/||" |
        grep -v -E '^(localtime|posixrules|Factory|leapseconds|leap-seconds\.list|iso3166\.tab|zone\.tab|zone1970\.tab|zonenow\.tab|tzdata\.zi)$' |
        LC_ALL=C sort -u
} >"$temporary"

mv "$temporary" "$output"
trap - EXIT HUP INT TERM
printf 'wrote %s from tzdata %s\n' "$output" "$version"
