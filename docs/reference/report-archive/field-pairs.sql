-- Paths with their direction: for each half hour, mode, band, sender field and
-- receiver field (the first two letters of a locator), the reports, the
-- different stations, and the reports in six classes of the signal value.
-- The numbers of stations are correct for one row only. Do not add them.
WITH reports AS (
    SELECT time - time % 1800 AS half_hour, mode, band, substr(sender_locator, 1, 2) AS sender_field,
           substr(receiver_locator, 1, 2) AS receiver_field, sender, receiver, signal_db
    FROM day WHERE length(sender_locator) >= 4 AND length(receiver_locator) >= 4
), counts AS (
    SELECT half_hour, mode, band, sender_field, receiver_field, count(*) AS reports,
           count(CASE WHEN signal_db < -18 THEN 1 END) AS db_below_18,
           count(CASE WHEN signal_db BETWEEN -18 AND -13 THEN 1 END) AS db_18_to_13,
           count(CASE WHEN signal_db BETWEEN -12 AND -7 THEN 1 END) AS db_12_to_7,
           count(CASE WHEN signal_db BETWEEN -6 AND -1 THEN 1 END) AS db_6_to_1,
           count(CASE WHEN signal_db BETWEEN 0 AND 5 THEN 1 END) AS db_0_to_5,
           count(CASE WHEN signal_db > 5 THEN 1 END) AS db_above_5
    FROM reports GROUP BY 1, 2, 3, 4, 5
), senders AS (
    SELECT half_hour, mode, band, sender_field, receiver_field, count(*) AS senders
    FROM (SELECT DISTINCT half_hour, mode, band, sender_field, receiver_field, sender FROM reports) AS s
    GROUP BY 1, 2, 3, 4, 5
), receivers AS (
    SELECT half_hour, mode, band, sender_field, receiver_field, count(*) AS receivers
    FROM (SELECT DISTINCT half_hour, mode, band, sender_field, receiver_field, receiver FROM reports) AS r
    GROUP BY 1, 2, 3, 4, 5
)
SELECT half_hour, mode, band, sender_field, receiver_field, reports, senders, receivers,
       db_below_18, db_18_to_13, db_12_to_7, db_6_to_1, db_0_to_5, db_above_5
FROM counts
JOIN senders USING (half_hour, mode, band, sender_field, receiver_field)
JOIN receivers USING (half_hour, mode, band, sender_field, receiver_field)
ORDER BY half_hour, mode, band, sender_field, receiver_field;
