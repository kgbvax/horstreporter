#!/bin/bash
# Runs on the server as the forced command of the home machine's SSH key.
# Sends a compressed SQL copy of the permanent tables and nothing else.
# Setup and restore: docs/runbooks/permanent-record-copies.md
#
# Accepted SSH commands:
#   dump            write the copy to standard output
#   done <sha256>   the home machine tested the last copy: record its date
set -euo pipefail

DB="${HORST_RECORD_DB:-dxdata}"
STATE_DIR="${HORST_RECORD_STATE_DIR:-/var/lib/horstrecord}"
SENT="$STATE_DIR/last-sent"       # "<sha256> <bytes> <unix time of the dump>"
STATUS="$STATE_DIR/last-good.json" # read by horstreporter (-record-copy-status)

# Every table that cannot be rebuilt. Not in the list: the raw reports and
# dx_region_baseline_daily (large, short retention), geomag_kp (fetched again
# from GFZ) and proplab_cell_buckets (large, frozen).
TABLES=(
    almanac_season_counts almanac_area_activity almanac_ingest_slots
    almanac_lost_days almanac_complete_days
    station_record_counts station_record_slots station_record_months
    dx_baseline_cluster dx_baseline_global
    wspr_region_baseline_daily prop_region_baseline_daily
    callsign_locators dx_meta
)
# Tables that the app does not create itself, so another server can lack them.
read -ra extra <<<"${HORST_RECORD_EXTRA_TABLES-proplab_sw_series}"
TABLES+=(${extra[@]+"${extra[@]}"})

die() { echo "record-export: $*" >&2; exit 1; }

dump() {
    exec 9>"$STATE_DIR/lock"
    flock -n 9 || die "another copy is running"
    local work args=() t started
    work=$(mktemp -d "$STATE_DIR/tmp.XXXXXX")
    # shellcheck disable=SC2064
    trap "rm -rf '$work'" EXIT
    # One --table per name with --strict-names: a missing table is an error.
    for t in "${TABLES[@]}"; do args+=("--table=public.$t"); done
    started=$(date +%s)
    mkfifo "$work/sum" "$work/size"
    sha256sum <"$work/sum" >"$work/sha256" &
    wc -c <"$work/size" >"$work/bytes" &
    nice -n 10 pg_dump --strict-names --no-owner --no-privileges "${args[@]}" -d "$DB" |
        nice -n 10 gzip -1 | tee "$work/sum" "$work/size"
    wait
    read -r sha _ <"$work/sha256"
    read -r bytes <"$work/bytes"
    echo "$sha $bytes $started" >"$work/sent"
    mv "$work/sent" "$SENT"
}

confirm() {
    local sha bytes started
    [ -f "$SENT" ] || die "no copy was sent"
    read -r sha bytes started <"$SENT"
    [ "$1" = "$sha" ] || die "checksum differs from the copy that was sent"
    printf '{"dumped_unix":%d,"bytes":%d,"sha256":"%s"}\n' "$started" "$bytes" "$sha" >"$STATUS.tmp"
    chmod 644 "$STATUS.tmp"
    mv "$STATUS.tmp" "$STATUS"
}

request="${SSH_ORIGINAL_COMMAND:-}"
if [ "$request" = dump ]; then
    dump
elif [[ "$request" =~ ^done\ ([0-9a-f]{64})$ ]]; then
    confirm "${BASH_REMATCH[1]}"
else
    die "command refused"
fi
