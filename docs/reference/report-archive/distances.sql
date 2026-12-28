-- Distances for each 15 minutes, band and field (the first two letters of a
-- locator), once for each end of a path. km_from is the lower limit of the
-- class: 250 km steps up to 3000 km, then 4000, 5000, 7500, 10000, 12500, 15000.
-- Reports without two usable squares are left out.
WITH squares AS (
    SELECT DISTINCT sender_locator AS loc FROM day
    UNION
    SELECT DISTINCT receiver_locator FROM day
), places AS ( -- center of the square, or of the subsquare when there is one
    SELECT loc,
           radians(-180 + 20 * (ascii(loc) - 65) + 2 * (ascii(substr(loc, 3, 1)) - 48)
               + CASE WHEN fine THEN (ascii(substr(loc, 5, 1)) - 64.5) / 12.0 ELSE 1 END) AS lon,
           radians(-90 + 10 * (ascii(substr(loc, 2, 1)) - 65) + (ascii(substr(loc, 4, 1)) - 48)
               + CASE WHEN fine THEN (ascii(substr(loc, 6, 1)) - 64.5) / 24.0 ELSE 0.5 END) AS lat
    FROM (
        SELECT loc, length(loc) >= 6 AND ascii(substr(loc, 5, 1)) BETWEEN 65 AND 88
                    AND ascii(substr(loc, 6, 1)) BETWEEN 65 AND 88 AS fine
        FROM squares
    ) AS s
    WHERE length(loc) >= 4 AND ascii(loc) BETWEEN 65 AND 82 AND ascii(substr(loc, 2, 1)) BETWEEN 65 AND 82
      AND ascii(substr(loc, 3, 1)) BETWEEN 48 AND 57 AND ascii(substr(loc, 4, 1)) BETWEEN 48 AND 57
), paths AS (
    SELECT d.time - d.time % 900 AS quarter, d.band,
           substr(d.sender_locator, 1, 2) AS sender_field, substr(d.receiver_locator, 1, 2) AS receiver_field,
           2 * 6371 * asin(least(1, sqrt(power(sin((r.lat - s.lat) / 2), 2)
                + cos(s.lat) * cos(r.lat) * power(sin((r.lon - s.lon) / 2), 2)))) AS km
    FROM day AS d
    JOIN places AS s ON s.loc = d.sender_locator
    JOIN places AS r ON r.loc = d.receiver_locator
), classes AS (
    SELECT quarter, band, sender_field, receiver_field,
           CASE WHEN km < 3000 THEN CAST(floor(km / 250) * 250 AS INTEGER)
                   WHEN km < 4000 THEN 3000 WHEN km < 5000 THEN 4000 WHEN km < 7500 THEN 5000
                   WHEN km < 10000 THEN 7500 WHEN km < 12500 THEN 10000 WHEN km < 15000 THEN 12500
                   ELSE 15000 END AS km_from, count(*) AS n
    FROM paths GROUP BY 1, 2, 3, 4, 5
)
SELECT quarter, band, path_end, field, km_from, CAST(sum(n) AS BIGINT) AS reports
FROM (
    SELECT quarter, band, 'sender' AS path_end, sender_field AS field, km_from, n FROM classes
    UNION ALL
    SELECT quarter, band, 'receiver', receiver_field, km_from, n FROM classes
) AS ends
GROUP BY quarter, band, path_end, field, km_from
ORDER BY quarter, band, path_end, field, km_from;
