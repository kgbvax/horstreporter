-- Who was on the air on this day, for each band, role and station.
-- half_hours is a number with 48 bits: bit 0 is 00:00 to 00:30 UTC, bit 47 is
-- 23:30 to 24:00. A bit is 1 when the station has a report in that half hour.
SELECT band, role, station, square, count(*) AS reports,
       bit_or(CAST(1 AS BIGINT) << CAST((time % 86400 - time % 1800) / 1800 AS INTEGER)) AS half_hours
FROM (
    SELECT time, band, 'sender' AS role, sender AS station, substr(sender_locator, 1, 4) AS square FROM day
    UNION ALL
    SELECT time, band, 'receiver', receiver, substr(receiver_locator, 1, 4) FROM day
) AS ends
GROUP BY band, role, station, square
ORDER BY band, role, station, square;
