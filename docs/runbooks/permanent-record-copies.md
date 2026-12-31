# Permanent record: deploy, copies and restore

Some tables hold data that nobody can build again. This page calls them the permanent tables. It tells you how to deploy the repair of the counts, how a machine at home fetches copies, and how you restore a copy.

The list of tables is in `scripts/record-export.sh`. A copy holds callsigns with their locators, so do not publish it.

## 1. Deploy the repair

Until the storage format version 3, a cell of `almanac_season_counts` stopped at 255 reports. After the deploy, a background job stores all days again that `dx_region_baseline_daily` still holds.

1. Make sure that `-almanac-disk-path` is set. Without it, the job waits.
2. Deploy as usual. The job starts 5 minutes after the start of the service. It needs about 1 to 2 minutes for each day.
3. Read the progress:

   ```bash
   curl -s https://<host>/api/stats | jq .postgres.almanac_record
   ```

   `state` becomes `done` when no day is left. `docs/api.md` explains the other fields.
4. Read the days that are proven complete:

   ```sql
   SELECT to_timestamp(day_index * 86400)::date AS day, layer, spot_total
   FROM almanac_complete_days ORDER BY day_index;
   ```

5. When `state` is `done` and `skipped_days` is absent, set `-dx-region-baseline-retention-days` back to 35.

The nightly deletion keeps a day that the repair can still use. It keeps it for 14 days at most, and not while the disk is more than 95% full. While it keeps a day, the log shows an error each hour.

Days that were stored before 23 December 2026 also get better signal shares. An older fault made the shares of busy cells wrong, and the repair calculates them again from the daily table.

### Go back to an older version

An older version does not know format 3. It stores no new day for a month that has such rows, and the deletion can later remove these days. It also deletes rows of `wspr_region_baseline_daily` and `prop_region_baseline_daily` that are older than the retention time. If you must go back, do these steps first:

1. Fetch a copy (section 3).
2. Set `-dx-region-baseline-retention-days=0`, so that nothing is deleted.

A version without the station record deletes the daily station counts at 35 days, also when their month is not stored. Before you go back to such a version, read `station_record` in `/api/stats`. If `months_waiting` is `null`, wait until the first run, 5 minutes after the start. If it is not 0, the counts of these months are lost after 35 days. The same is true for the present month if the old version runs for longer than that.

## 2. Prepare the server

Do this after the first deploy, because the deploy creates the table `almanac_complete_days`.

1. Create a user that can do nothing else:

   ```bash
   sudo useradd --system --create-home --home-dir /var/lib/horstrecord --shell /bin/bash horstrecord
   sudo chmod 755 /var/lib/horstrecord
   sudo install -m 755 scripts/record-export.sh /usr/local/bin/horstreporter-record-export
   ```

2. Create a database role with the same name. It can only read the permanent tables. As `postgres`, run this in the database:

   ```sql
   CREATE ROLE horstrecord LOGIN CONNECTION LIMIT 2;
   ALTER ROLE horstrecord SET default_transaction_read_only = on;
   GRANT USAGE ON SCHEMA public TO horstrecord;
   GRANT SELECT ON almanac_season_counts, almanac_area_activity, almanac_ingest_slots,
     almanac_lost_days, almanac_complete_days, dx_baseline_cluster, dx_baseline_global,
     wspr_region_baseline_daily, prop_region_baseline_daily, callsign_locators, dx_meta,
     station_record_counts, station_record_slots, station_record_months,
     proplab_sw_series TO horstrecord;
   ```

   The role has no password. It works through the local `peer` login of Postgres. If the database has no table `proplab_sw_series`, remove it from the command. In step 4, write `command="HORST_RECORD_EXTRA_TABLES= /usr/local/bin/horstreporter-record-export"` instead.
3. On the home machine, create a key: `ssh-keygen -t ed25519 -f ~/.ssh/horstrecord -N ''`.
4. On the server, create the folder with `sudo install -d -m 755 /var/lib/horstrecord/.ssh`. As root, write one line to `/var/lib/horstrecord/.ssh/authorized_keys`, with the public key at the end:

   ```text
   restrict,command="/usr/local/bin/horstreporter-record-export" ssh-ed25519 AAAA...
   ```

   Then run `sudo chmod 644 /var/lib/horstrecord/.ssh/authorized_keys`. The file belongs to root, so the user cannot change it. This key can only start the export script. It gives no shell.
5. Add `-record-copy-status=/var/lib/horstrecord/last-good.json` to the flags of the service. `record_copy` in `/api/stats` then shows the age of the last good copy.

### Add the station record to an existing setup

The export stops if a table is missing or if the role cannot read it. If you did the steps above before the station record existed, keep this order:

1. Deploy the version with the station record. The start creates its three tables.
2. As `postgres`, run this in the database:

   ```sql
   GRANT SELECT ON station_record_counts, station_record_slots, station_record_months TO horstrecord;
   ```

3. Install the new script: `sudo install -m 755 scripts/record-export.sh /usr/local/bin/horstreporter-record-export`.

## 3. Fetch copies at home

1. Add the server to `~/.ssh/config`:

   ```text
   Host horstrecord
     HostName <server>
     User horstrecord
     IdentityFile ~/.ssh/horstrecord
     IdentitiesOnly yes
   ```

2. On the home machine, create the folder `~/bin` and copy `scripts/record-fetch.sh` into it. Run it once:

   ```bash
   ~/bin/record-fetch.sh horstrecord ~/horstrecord
   ```

3. Run it each week. For cron, this line starts it on Sunday at 05:00:

   ```text
   0 5 * * 0 $HOME/bin/record-fetch.sh horstrecord $HOME/horstrecord >>$HOME/horstrecord/fetch.log 2>&1
   ```

   If the machine is off at that time, cron does not repeat the run. Look at `record_copy.age_seconds` now and then. More than 8 days (691200) is too old.

The script tests each copy before it keeps it. A failed copy never replaces a good one. The folder keeps the last 8 copies, and `monthly/` keeps the first good copy of each month for good.

A copy reads the tables for some minutes. Do not fetch while the repair runs, because `VACUUM` cannot free space during a copy.

## 4. Restore a copy

Restore into a new and empty database. Do not restore into the live database.

The commands use `dxuser`, the database user of the app. If the server is new, create this user first (`sudo -u postgres createuser --pwprompt dxuser`). The user must own the restored tables, so do not load the copy as `postgres`.

1. Create the database and load the copy:

   ```bash
   sudo -u postgres createdb -O dxuser horst_restore
   ```

   ```bash
   gzip -dc record-YYYY-MM-DD.sql.gz | psql -X -v ON_ERROR_STOP=1 -1 -q "host=localhost dbname=horst_restore user=dxuser"
   ```

   The option `-1` loads everything or nothing.
2. Compare the result with the live database, if it still exists:

   ```sql
   SELECT 'season' AS t, count(*), sum(length(counts)) FROM almanac_season_counts
   UNION ALL SELECT 'complete days', count(*), sum(spot_total) FROM almanac_complete_days
   UNION ALL SELECT 'ingest', count(*), sum(spot_total) FROM almanac_ingest_slots
   UNION ALL SELECT 'stations', count(*), sum(length(counts)) FROM station_record_counts
   UNION ALL SELECT 'locators', count(*), NULL FROM callsign_locators;
   ```

3. To use the restored database, run `CREATE EXTENSION postgis;` in it as a superuser. Then point the service to it. The first start creates the tables that are not in the copy.

This procedure was done once on 26 December 2026 on a separate Postgres 17. The copy held two real months of the seasonal record (504,992 rows, 262 MB compressed). All rows and sums were equal, and the app accepted the database.
