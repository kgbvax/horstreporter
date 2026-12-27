#!/bin/bash
# Runs on the home machine (Linux or macOS), at least once a week.
# Fetches the daily report files that it does not have yet, tests them, and
# keeps them for good. An interrupted transfer continues at the next run.
# Setup: docs/runbooks/report-archive.md
#
# Usage: archive-fetch.sh <ssh host> <folder>
#   <folder>/<year>/pskreporter-YYYY-MM-DD.parquet   the reports of one day
#   <folder>/<year>/pskreporter-YYYY-MM-DD.json      its counts and gap record
#   <folder>/<year>/pskreporter-YYYY-MM-DD.sha256    written last: the day is complete
#   <folder>/replaced/                               days that got a newer revision (.r2)
#   <folder>/.partial/                               unfinished transfers
set -euo pipefail
shopt -s nullglob
export LC_ALL=C

[ $# -eq 2 ] || { echo "usage: $0 <ssh host> <folder>" >&2; exit 2; }
HOST="$1"
DIR="$2"
BASE='pskreporter-([0-9]{4})-[0-9]{2}-[0-9]{2}(\.r[0-9]+)?'

warn() { echo "archive-fetch: $*" >&2; }
die() { warn "$*"; exit 1; }
# -n: ssh must not read the list that the main loop reads.
remote() { ssh -n -o BatchMode=yes -o ConnectTimeout=30 -o ServerAliveInterval=30 "$HOST" "$@"; }
sum_of() { local s; s=$(if command -v sha256sum >/dev/null; then sha256sum; else shasum -a 256; fi <"$1"); echo "${s%% *}"; }
size_of() { wc -c <"$1" | tr -d ' '; }

mkdir -p "$DIR/.partial"
cd "$DIR"

# Two runs at once would write into the same unfinished file. An active run
# touches the lock for each day, so an old lock belongs to a run that died.
LOCK=.partial/lock
if ! mkdir "$LOCK" 2>/dev/null; then
    other=$(cat "$LOCK/pid" 2>/dev/null || true)
    if [ -z "$(find "$LOCK" -maxdepth 0 -mmin +360)" ]; then
        if [ -z "$other" ]; then die "another run starts now, or it died: wait 6 hours or remove $DIR/$LOCK"; fi
        if kill -0 "$other" 2>/dev/null; then die "another run is active (process $other)"; fi
    fi
    warn "the last run did not end cleanly, its transfer continues"
    touch "$LOCK"
fi
echo $$ >"$LOCK/pid"
trap 'rm -f "$LOCK/pid"; rmdir "$LOCK"' EXIT

# fetch <checksum> <bytes> <name>: complete and tested in .partial/ afterwards.
fetch() {
    local part=".partial/$3.${1:0:16}" have=0
    if [ -f "$part" ]; then have=$(size_of "$part"); fi
    if [ "$have" -lt "$2" ]; then
        remote "get $3 $have" >>"$part" || { warn "$3: the transfer stopped, the next run continues it"; return 1; }
    fi
    if [ "$(size_of "$part")" -lt "$2" ]; then warn "$3: the transfer stopped, the next run continues it"; return 1; fi
    if [ "$(sum_of "$part")" != "$1" ]; then
        rm -f "$part"
        warn "$3: the checksum is wrong, the next run fetches it again"
        return 1
    fi
}

revision() { if [[ "$1" =~ \.r([0-9]+)$ ]]; then echo "${BASH_REMATCH[1]}"; else echo 1; fi; }

# keep_day <base> <year>: move the tested files of a day to their place. The
# caller tests the result, which turns off set -e in here: name each failure.
keep_day() {
    local i
    mkdir -p "$2" || return 1
    for i in "${!names[@]}"; do
        # The checksum file is the last one of a day and marks it as complete, so
        # the others must be on the disk before it, also after a power failure.
        if [[ "${names[$i]}" == *.sha256 ]]; then sync || return 1; fi
        mv ".partial/${names[$i]}.${sums[$i]:0:16}" "$2/${names[$i]}" || return 1
    done
    sync
}

# drop_older <base> <year>: older revisions move away, so that a program that
# reads all files does not count a day twice.
drop_older() {
    local old
    for old in "$2/${1%.r*}".*; do
        [[ "${old##*/}" =~ ^($BASE)\.(parquet|json|sha256)$ ]] || continue
        if [ "$(revision "${BASH_REMATCH[1]}")" -lt "$(revision "$1")" ]; then
            mkdir -p replaced && mv "$old" replaced/ || return 1
        fi
    done
}

# damaged <year>: the files of the day at home do not have the listed sizes.
damaged() {
    local i
    for i in "${!names[@]}"; do
        if [ ! -f "$1/${names[$i]}" ] || [ "$(size_of "$1/${names[$i]}")" != "${sizes[$i]}" ]; then return 0; fi
    done
    return 1
}

failed=0 fetched=0
finish_day() {
    local base="$1" year sum i old have=""
    [[ "$base" =~ ^$BASE$ ]] || return 1
    year="${BASH_REMATCH[1]}"
    sum="${sums[${#sums[@]} - 1]}"
    touch "$LOCK"
    for old in "$year/${base%.r*}".*sha256 "replaced/$base.sha256"; do
        old="${old##*/}"
        if [ "$(revision "${old%.sha256}")" -gt "$(revision "$base")" ]; then return 0; fi # home has a newer one
    done
    if [ -s "$year/$base.sha256" ]; then
        if [ "$(sum_of "$year/$base.sha256")" != "$sum" ]; then
            warn "$base: the server now offers other contents under this name, the day at home stays as it is"
            return 1
        fi
        if damaged "$year"; then warn "$base: the files at home are damaged and are fetched again"; else have=1; fi
    elif [ -f "replaced/$base.sha256" ]; then
        have=1
    fi
    if [ -z "$have" ]; then
        for i in "${!names[@]}"; do
            fetch "${sums[$i]}" "${sizes[$i]}" "${names[$i]}" || return 1
        done
        keep_day "$base" "$year" || { warn "$base: the files could not be moved to their place"; return 1; }
        fetched=$((fetched + 1))
    fi
    drop_older "$base" "$year" || { warn "$base: an older revision could not be moved away"; return 1; }
    [ "$state" = new ] || return 0
    remote "done $base $sum" || { warn "$base is complete, but the server did not record it"; return 1; }
}

list=$(remote list) || die "the server does not answer"
names=() sums=() sizes=()
while read -r state sum size name; do
    [ -n "$state" ] || continue
    if ! [[ "$name" =~ ^$BASE\.(parquet|json|sha256)$ && "$sum" =~ ^[0-9a-f]{64}$ && "$size" =~ ^[0-9]+$ ]]; then
        warn "the server sent a line that is not a file: $state $sum $size $name"
        failed=$((failed + 1))
        continue
    fi
    names+=("$name") sums+=("$sum") sizes+=("$size")
    if [[ "$name" == *.sha256 ]]; then
        finish_day "${name%.sha256}" || failed=$((failed + 1))
        names=() sums=() sizes=()
    fi
done <<<"$list"

echo "archive-fetch: $fetched new days, $failed with a problem"
[ "$failed" -eq 0 ]
