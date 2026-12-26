# Path record: skip zone and sporadic E openings

`cmd/pathrecord` reads files with PSKReporter reports and writes two small tables.
It runs offline. It does not use the database, and the server does not use it.

```bash
go run ./cmd/pathrecord -out <directory> <file.csv.gz>...
```

The input is CSV with a header, plain or compressed with gzip. The program finds these columns by name:
`spot_time`, `band`, `sender_callsign`, `receiver_callsign`, `sender_locator`, `receiver_locator`.
If there is a column `source_type`, only rows with `mqtt` count.
Give the files in time order.
The input holds callsigns, so keep it out of public places. The two tables hold only counts.

A new run replaces both tables. For the skip zone, give at least four days in one run, because all days share one noon reference.
An opening that crosses midnight needs both days in the same run.
One day of reports needs about two minutes on one processor core.

## `skip-edge.csv`

The skip zone is the ring around a station that shortwave jumps over.
The table has the near edge of this ring for each quarter hour on 40m and 30m, at three places.

| Column | Meaning |
|---|---|
| `start_utc` | start of the quarter hour |
| `band` | `40m` or `30m` |
| `place` | area of the path midpoints: `dourbes` (45-55°N, 0-10°E), `pruhonice` (45-55°N, 10-20°E), `rome` (40-45°N, 10-20°E) |
| `pairs` | station pairs in this quarter hour and its two neighbors |
| `edge_km` | near edge in km, in steps of 50, or 0 if no distance is skipped |

The program counts the distances of all station pairs and divides them by those at noon on 40m, from 10:00 to 14:00 UTC.
This removes the pattern of where stations live.
The edge is the distance where this ratio falls below one third of its peak.

### Comparison with ionosondes

An ionosonde is a radar station that measures the ionosphere.
Its values give a skip distance through the formula of ITU-R P.1240. The comparison has no fitted number.
It uses the quarter hours with a predicted distance from 300 to 1,300 km in December 2026.

| Data | Quarter hours | Median difference | Correlation | With values of other days |
|---|---|---|---|---|
| 40m, 05:00 to 10:00 UTC, 22 to 25 December | 153 | 100 km | 0.90 | 175 to 200 km |
| 30m, 08:00 to 18:00 UTC, 22 to 25 December | 395 | 75 km | 0.82 | 125 km |
| 40m, 13:00 to 20:00 UTC, 26 December | 54 | 50 km | 0.94 | 125 to 375 km |

The method was chosen on the evenings of 22 to 25 December. The three rows are data that the choice did not use.
The limit was fixed before the comparison: at most 150 km and a correlation of at least 0.7.
An earlier and simpler measure, the share of paths below 600 km, failed its test with a correlation of 0.3.

### Limits

- The test covers five days in one winter at three places in Europe. Summer and other regions are not tested.
- The noon reference is correct only if 40m skips no distance at noon. In a deep solar minimum this can be wrong.
- Below 300 km and above 1,300 km, the comparison says nothing.
- Waves that travel through the ionosphere are not shown yet.

## `openings.csv`

Sporadic E is a small dense cloud at a height of about 100 km. It reflects 6m and 10m for minutes or hours.
The table has one line for each opening.

| Column | Meaning |
|---|---|
| `start_utc`, `end_utc` | first and last quarter hour |
| `band` | `6m` or `10m` |
| `proven` | `true` if two separate halves of the receivers find at least half of the quarter hours |
| `both_halves` | the share of quarter hours that both halves find |
| `reports`, `senders`, `receivers` | counts of the opening |
| `median_km` | median distance of the paths |
| `lat_from` to `lon_to` | area of the path midpoints, so the approximate place of the cloud |

A field of 5 by 10 degrees counts in a quarter hour if all of these are true:

- At least 10 senders in 6 squares and at least 10 receivers have paths from 500 to 2,400 km.
- No receiver has more than half of these reports.
- At least 60% of all paths above 200 km are from 500 to 2,400 km.
- The median distance is from 900 to 2,200 km. On 10m the upper limit is 1,800 km, because the F2 layer opens the longer distances.

Fields that touch become one opening. An opening has at least two quarter hours and 100 reports.

### Result for 22 to 25 December 2026

The 93 hours have 10 openings on 6m, all proven, and 16 on 10m, 12 of them proven. The five with the most reports:

| UTC | Band | Reports | Senders | Receivers | Median distance | Area of the midpoints |
|---|---|---|---|---|---|---|
| 22 Dec 17:00 to 23 Dec 00:45 | 6m | 91,640 | 871 | 768 | 1,398 km | 30-50°N, 60-100°W |
| 24 Dec 13:45 to 23:15 | 10m | 37,755 | 976 | 848 | 1,250 km | 25-50°N, 70-100°W |
| 22 Dec 16:45 to 23 Dec 01:15 | 10m | 31,174 | 575 | 641 | 1,180 km | 30-45°N, 70-100°W |
| 25 Dec 15:15 to 21:00 | 10m | 4,348 | 456 | 435 | 1,084 km | 30-45°N, 70-110°W |
| 23 Dec 18:30 to 21:00 | 10m | 2,768 | 119 | 128 | 1,694 km | 20-40°S, 40-70°W |

Europe has four openings on 10m, all on 24 December, and none on 6m.

The large 6m opening agrees with an independent measurement.
The ionosonde at Millstone Hill (Massachusetts) saw sporadic E up to 11.8 MHz on 22 December from 16:00 to 24:00 UTC.
On 23 and 25 December, the highest values in the same hours were 3.6 and 4.7 MHz.
Alpena (Michigan) shows a weaker difference: 5.1 MHz against 2.9 and 4.5 MHz.

### Limits

- A region with few stations has no openings in the table, even if the band is open. The table shows where stations heard each other, not where the band was closed.
- When the solar flux is high, 10m is open through the F2 layer on most days. The limit of 1,800 km is not tested for such days.
- The two halves of the receivers hear the same senders. They show that no single receiver made the opening, but they do not prove the cause.
- The place of the cloud is correct only for one hop, and only to the size of a field.

## Sources of the comparison

- Dourbes, Pruhonice, Millstone Hill and Alpena: Global Ionosphere Radio Observatory (GIRO), Lowell GIRO Data Center, CC BY-NC-SA 4.0. The data come from the operators of these stations.
- Rome: INGV, electronic Space Weather upper atmosphere (eSWua).

The program uses none of these data. Because of the license, do not put GIRO values into the app.
