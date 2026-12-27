#!/bin/bash
# Runs on the server as the forced command of the home machine's SSH key.
# Gives out the daily report files (-report-archive-dir) and nothing else.
# Setup: docs/runbooks/report-archive.md
#
# Accepted SSH commands:
#   list                     one line per file: <new|arrived> <checksum> <bytes> <name>
#   get <name> <offset>      the file from this byte on
#   done <base> <checksum>   the day arrived complete; checksum of <base>.sha256
set -euo pipefail
shopt -s nullglob
export LC_ALL=C

DIR="${HORST_ARCHIVE_DIR:-/mnt/HC_Volume_106974081/report-archive}"
STATE_DIR="${HORST_ARCHIVE_STATE_DIR:-/var/lib/horstarchive}"
ARRIVED="$STATE_DIR/arrived" # read by horstreporter (-report-archive-arrived-file)
BASE='pskreporter-[0-9]{4}-[0-9]{2}-[0-9]{2}(\.r[0-9]+)?'

die() { echo "archive-export: $*" >&2; exit 1; }
sum_of() { local s; s=$(sha256sum <"$1"); echo "${s%% *}"; }
size_of() { stat -c %s -- "$1"; }
# 1 for a name without .rN
revision() { if [[ "$1" =~ \.r([0-9]+)$ ]]; then echo "${BASH_REMATCH[1]}"; else echo 1; fi; }

list() {
    local f base state sum name lines size other best
    cd "$DIR"
    # The checksum file is written last, so a day without it is not finished.
    for f in pskreporter-*.sha256; do
        [[ "$f" =~ ^$BASE\.sha256$ ]] || continue
        base="${f%.sha256}"
        # The server deletes a day after 60 days, maybe right now, and a newer
        # revision replaces an older one: offer only the newest.
        best=$(revision "$base")
        for other in "${base%.r*}".sha256 "${base%.r*}".r*.sha256; do
            if [ "$(revision "${other%.sha256}")" -gt "$best" ]; then continue 2; fi
        done
        state=new
        if [ -f "$ARRIVED" ] && grep -q "^${base//./\\.} " "$ARRIVED"; then state=arrived; fi
        lines=""
        while read -r sum name; do
            size=$(size_of "$name") || { echo "archive-export: $base is skipped" >&2; continue 2; }
            lines+="$state $sum $size $name"$'\n'
        done <"$f"
        sum=$(sum_of "$f") && size=$(size_of "$f") || continue
        printf '%s' "$lines$state $sum $size $f"$'\n'
    done
}

confirm() {
    local f="$DIR/$1.sha256"
    [ -f "$f" ] || die "no such day"
    [ "$2" = "$(sum_of "$f")" ] || die "the checksum differs from the file on the server"
    exec 9>"$STATE_DIR/lock"
    flock 9
    if [ -f "$ARRIVED" ] && grep -q "^${1//./\\.} " "$ARRIVED"; then return; fi
    echo "$1 $2 $(date +%s)" >>"$ARRIVED"
    chmod 644 "$ARRIVED"
}

request="${SSH_ORIGINAL_COMMAND:-}"
if [ "$request" = list ]; then
    list
elif [[ "$request" =~ ^get\ ($BASE\.(parquet|json|sha256))\ ([0-9]{1,15})$ ]]; then
    exec tail -c "+$((10#${BASH_REMATCH[4]} + 1))" -- "$DIR/${BASH_REMATCH[1]}"
elif [[ "$request" =~ ^done\ ($BASE)\ ([0-9a-f]{64})$ ]]; then
    confirm "${BASH_REMATCH[1]}" "${BASH_REMATCH[3]}"
else
    die "command refused"
fi
