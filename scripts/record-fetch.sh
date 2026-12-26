#!/bin/bash
# Runs on the home machine (Linux or macOS), at least once a week.
# Fetches a copy of the permanent tables, tests it, and only then keeps it.
# Setup and restore: docs/runbooks/permanent-record-copies.md
#
# Usage: record-fetch.sh <ssh host> <folder>
#   <folder>/record-YYYY-MM-DD.sql.gz           the last copies (HORST_RECORD_KEEP, default 8)
#   <folder>/monthly/record-YYYY-MM-DD.sql.gz   the first good copy of each month, kept for good
set -euo pipefail

[ $# -eq 2 ] || { echo "usage: $0 <ssh host> <folder>" >&2; exit 2; }
HOST="$1"
DIR="$2"
KEEP="${HORST_RECORD_KEEP:-8}"

die() { echo "record-fetch: $*" >&2; exit 1; }
remote() { ssh -o BatchMode=yes -o ConnectTimeout=30 -o ServerAliveInterval=30 "$HOST" "$@"; }
sha256() { if command -v sha256sum >/dev/null; then sha256sum; else shasum -a 256; fi; }

[[ "$KEEP" =~ ^[1-9][0-9]*$ ]] || die "HORST_RECORD_KEEP must be a number above 0"
mkdir -p "$DIR/monthly"
today=$(date -u +%Y-%m-%d)
# The dates in the names decide what is old, so a wrong clock must not pass.
for f in "$DIR"/record-????-??-??.sql.gz "$DIR"/monthly/record-????-??-??.sql.gz; do
    [ -e "$f" ] || continue
    day="${f##*/record-}"
    [[ ! "${day%.sql.gz}" > "$today" ]] || die "$f is newer than today ($today): correct the clock or move the file away"
done
# A file of its own for each run, so that two runs cannot mix their data.
part=$(mktemp "$DIR/.record.XXXXXX")
monthly=""
trap 'rm -f "$part" ${monthly:+"$monthly"}' EXIT

remote dump >"$part" || die "the transfer failed, the earlier copies are unchanged"
gzip -t "$part" || die "the copy is damaged, the earlier copies are unchanged"
# pg_dump writes this line last, so a copy without it is cut off.
gzip -dc "$part" | tail -n 10 | grep -q '^-- PostgreSQL database dump complete' ||
    die "the copy is not complete, the earlier copies are unchanged"
sum=$(sha256 <"$part")
sum="${sum%% *}"

copy="$DIR/record-$today.sql.gz"
mv "$part" "$copy"
if ! compgen -G "$DIR/monthly/record-${today%-*}-??.sql.gz" >/dev/null; then
    monthly=$(mktemp "$DIR/monthly/.record.XXXXXX")
    cp "$copy" "$monthly"
    mv "$monthly" "$DIR/monthly/record-$today.sql.gz"
fi

# The date is in the name, so the sorted list is oldest first.
copies=("$DIR"/record-????-??-??.sql.gz)
for ((i = 0; i < ${#copies[@]} - KEEP; i++)); do
    [ "${copies[$i]}" = "$copy" ] || rm -f "${copies[$i]}"
done

remote "done $sum" || die "the copy is good and kept, but the server did not record it"
echo "record-fetch: $copy is complete ($(wc -c <"$copy" | tr -d ' ') bytes)"
