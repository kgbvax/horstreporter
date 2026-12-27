#!/bin/bash
# Calculates the three example summaries of one day from its archive file.
# Needs DuckDB (https://duckdb.org), and neither HorstReporter nor its database.
#
# A full day needs about 1 GB of memory and one or two minutes.
#
# Usage: example.sh <pskreporter-YYYY-MM-DD.parquet> <output folder>
set -euo pipefail
[ $# -eq 2 ] || { echo "usage: $0 <day.parquet> <output folder>" >&2; exit 2; }
here=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$2"
for name in attendance distances field-pairs; do
    # The query without its last semicolon goes into COPY.
    query=$(sed '$ s/;[[:space:]]*$//' "$here/$name.sql")
    "${DUCKDB:-duckdb}" -c "SET threads = 1; SET memory_limit = '1GB'; SET preserve_insertion_order = false; SET temp_directory = '$2/.tmp';
CREATE VIEW day AS SELECT * FROM read_parquet('$1');
COPY (
$query
) TO '$2/$name.csv' (HEADER);" >/dev/null
    echo "$2/$name.csv: $(($(wc -l <"$2/$name.csv") - 1)) rows"
done
