# Report archive: daily files, home machine and gap record

The server writes one file for each finished UTC day. The file holds every PSKReporter report that the server stored for that day. A machine at home fetches the files and keeps them for good. The gap record counts what was lost, so that a later reader can tell a closed band from a broken feed.

The files hold callsigns with their locators. They show who was active, where and when. Do not put a file or a gap record into a public repository or on a public address. Use an encrypted disk at home.

PSKReporter gives its data for free. If you publish a result from the files, add its credit line: "Data from PSK Reporter by Philip Gladstone. Live spots from mqtt.pskreporter.info by Tom Fanning M0LTE." On 26 December 2026, the terms of use of the feed (<http://mqtt.pskreporter.info/#terms>) said nothing about storage. If you are not sure that they allow it, ask on the mailing list that the page names.

## 1. What a day consists of

| File | Contents |
|---|---|
| `pskreporter-YYYY-MM-DD.parquet` | the reports |
| `pskreporter-YYYY-MM-DD.json` | the reports for each band, and the part of the gap record for this day |
| `pskreporter-YYYY-MM-DD.sha256` | the checksums of the two other files, in the format of `sha256sum -c` |

The checksum file is written last. A day without it is not finished.

Parquet is an open table format. DuckDB, Python, R and many other programs read it. The columns are `time` (Unix seconds, UTC), `band`, `mode`, `signal_db`, `sender`, `sender_locator`, `receiver` and `receiver_locator`. An empty `sender_locator` means that the report had none. The rows are in blocks of 15 minutes. In a block, they are sorted by band, sender and time.

A published file never changes. If late reports arrive, the server writes a new revision with its own name (`pskreporter-YYYY-MM-DD.r2.parquet`) and removes the old one.

Measured with 23 December 2026: 32.0 million reports need 151 MB, or 4.7 bytes for each report. A year needs about 55 GB, and the 60 days on the server need about 9 GB. (On that day, the raw reports after 22:14 UTC are missing, so a complete day is a little larger.)

## 2. What the server does

- After 03:00 UTC, it writes the file of the day before. It then reads the file back and compares the number of reports of each band with the database. Only a file with equal numbers is published.
- Six hours before the raw reports of a day reach their normal age, it counts them again. If the numbers are still equal, the deletion of these raw reports can start. If not, it writes a new revision first.
- Without an equal count, it keeps the raw reports. It tries again every 15 minutes and logs an error each time.
- If the data volume is 90% full, it deletes the raw reports at their normal age in any case. `report_archive_days.lost_at` and `note` then name the loss. If the day has no file, the home machine gets a `.json` file with the note.
- If the clock of the server and the reports of the feed differ by an hour or more, or if the feed is silent, it writes nothing and deletes no raw reports.
- After 60 days, it deletes the files of a day, also when they did not arrive at home.

A file can be equal to the database and still miss a part of the day, because the server could not store it. The archive compares each half hour with the reports that were counted on arrival. If a half hour has arrivals but no stored report, `note` in the `.json` file names it, and `days_with_holes` in `/api/stats` counts the day. For example, the raw reports from 23 December 2026 22:14 UTC to 24 December 06:36 UTC were never stored.

Reports with a wrong clock can carry a time that is many days old. If such a report arrives after the last count of its day, no file contains it. The gap record counts reports that are more than one day old as `late_day`.

The work runs at half speed, so it needs about 25 minutes a day for the file and about 10 minutes for the second count. After the first start, it needs some hours for the days that the database still holds.

## 3. Turn it on

1. Create a user that can only read the files, and the folder on the data volume. The service runs as `hk`:

   ```bash
   sudo useradd --system --create-home --home-dir /var/lib/horstarchive --shell /bin/bash horstarchive
   sudo chmod 755 /var/lib/horstarchive
   sudo install -d -m 2750 -o hk -g horstarchive /mnt/HC_Volume_106974081/report-archive
   sudo install -m 755 scripts/archive-export.sh /usr/local/bin/horstreporter-archive-export
   ```

2. Deploy as usual, without new flags. An older version does not know them and does not start with them, so a rollback after a failed deploy needs the old flags.
3. When the new version runs, add these flags and restart the service:

   ```text
   -report-archive-dir=/mnt/HC_Volume_106974081/report-archive
   -report-archive-arrived-file=/var/lib/horstarchive/arrived
   ```

   If the folder is not on the volume of `dx_raw_spots`, also set `-report-archive-disk-path` to a path on that volume.
4. Read the state:

   ```bash
   curl -s https://<host>/api/stats | jq .report_archive
   ```

   `docs/api.md` explains the fields.

The gap record needs no flag. It starts with the first start of a version that has it.

To turn the archive off, remove the flags. The raw reports are then deleted by their age only. The files stay where they are. If you turn it on again later, the days in between get files with a note about the missing half hours.

Before you go back to a version without the archive, remove the flags.

## 4. Fetch the files at home

1. On the home machine, create a key: `ssh-keygen -t ed25519 -f ~/.ssh/horstarchive -N ''`.
2. On the server, create the folder with `sudo install -d -m 755 /var/lib/horstarchive/.ssh`. As root, write one line to `/var/lib/horstarchive/.ssh/authorized_keys`, with the public key at the end:

   ```text
   restrict,command="/usr/local/bin/horstreporter-archive-export" ssh-ed25519 AAAA...
   ```

   Then run `sudo chmod 644 /var/lib/horstarchive/.ssh/authorized_keys`. This key can only start the export script. The script lists and reads the files and notes which days arrived. It gives no shell and cannot delete a file.
3. On the home machine, add the server to `~/.ssh/config`:

   ```text
   Host horstarchive
     HostName <server>
     User horstarchive
     IdentityFile ~/.ssh/horstarchive
     IdentitiesOnly yes
   ```

4. Copy `scripts/archive-fetch.sh` into `~/bin` and run it once:

   ```bash
   ~/bin/archive-fetch.sh horstarchive ~/horstarchive
   ```

5. Run it each day. For cron, this line starts it at 06:30:

   ```text
   30 6 * * * $HOME/bin/archive-fetch.sh horstarchive $HOME/horstarchive >>$HOME/horstarchive/fetch.log 2>&1
   ```

The script fetches each day that is not at home yet, up to 60 days back. An interrupted transfer continues at the next run. A day counts as complete only after its checksums fit, and a complete day is never written again. If a newer revision arrives, the older one moves to `replaced/`.

Look at `report_archive.last_home_day` in `/api/stats` now and then. If it is more than 60 days old, days are lost at home.

## 5. Calculate something from the files

`docs/reference/report-archive/` has three examples for one day. They need [DuckDB](https://duckdb.org), but not HorstReporter and not its database.

```bash
docs/reference/report-archive/example.sh ~/horstarchive/2026/pskreporter-2026-12-23.parquet out
```

| Query | Result |
|---|---|
| `attendance.sql` | who was on the air: reports and active half hours for each band, role and station |
| `distances.sql` | reports in 19 distance classes for each 15 minutes, band, field and end of the path |
| `field-pairs.sql` | reports, stations and signal classes for each half hour, mode, band and pair of fields |

A field is the first two letters of a locator. The results of `attendance.sql` hold callsigns.

`cmd/pathrecord` reads CSV files. This command makes one from a day:

```bash
duckdb -c "COPY (SELECT time AS spot_time, band, sender AS sender_callsign, receiver AS receiver_callsign, sender_locator, receiver_locator FROM 'pskreporter-2026-12-23.parquet' ORDER BY time) TO 'day.csv.gz' (HEADER)"
```

## 6. Read the gap record

`ingest_quarters` has one row for each quarter of an hour, source and run of the program. All numbers belong to the quarter in which the reports arrived.

| Column | Meaning |
|---|---|
| `arrived` | reports that the storage code received. PSKReporter: FT8 and FT4 only |
| `skipped` | reports without a known band or without a receiver square. The server never stores them |
| `stored` | reports in the database |
| `lost` | reports that the server dropped, because the database was too slow or refused them |
| `late_day` | reports that were more than one day old on arrival. They also count in the other columns |
| `delay_p50_s` | typical delay of the feed in seconds (the median). 3585 means one hour or more |

Reports that arrived and are not in `skipped`, `stored` or `lost` still waited when the program ended. The `.json` file calls them `unknown`.

`program_runs` has one row for each run of the program with its version (the git commit). If `stopped_at` is empty for an old run, the program ended without a clean stop. `last_seen_at` is then correct to about one minute.

A quarter of an hour without a row had no running program. A row with `arrived = 0` means that the program ran and the feed was silent. This query lists the times without a running program:

```sql
SELECT to_timestamp(ended) AS ended, to_timestamp(started_at) AS started, version
FROM (SELECT started_at, version, lag(COALESCE(stopped_at, last_seen_at)) OVER (ORDER BY started_at) AS ended
      FROM program_runs) AS r
WHERE ended < started_at ORDER BY started_at;
```

The server never deletes these two tables.
