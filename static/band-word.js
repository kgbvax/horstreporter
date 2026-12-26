import { bandAreaTag } from './live-area.js';

// band-word.js — the texts of a band in the Now rows (cond-now.js): the word,
// the crowd note, the number and the lines of the row details. Pure, no DOM.
//
// A word has one of two meanings. "Per station" compares the reports per
// station with their usual value, "all reports" compares the number of reports.
// The server chooses per band (station_bands in /api/dx_conditions). Without
// that list every band has the second meaning.

// Backend activity_level → the word shown in the row. "normal" is blank on
// purpose: a row says something only when there is something to say.
const LEVEL_WORDS = {
    above: 'lively',
    below: 'quiet',
    low_sample: 'low sample',
    no_baseline: 'no baseline',
};

// The same for the word from the reports per station. It has the same words for
// a better and a worse band, and says when there is nothing to compare.
const STATION_WORDS = {
    above: 'lively',
    below: 'quiet',
    weak: 'weak',
    too_few: 'too few stations to judge',
};

// The row text and the sentence of the details.
const STATION_NOTES = {
    more: ['more stations heard', 'More stations than usual are heard.'],
    fewer: ['fewer stations heard', 'Fewer stations than usual are heard.'],
};

// The station_bands entry of a row when its word applies, else null: the row
// then keeps the word from all reports.
function stationWord(row) {
    return row?.station?.meaning === 'per_station' ? row.station : null;
}

// Verdict text for a row model (see band-lab.js getBandRow). '' while dx
// metrics have not arrived, so a row never flashes a verdict computed from
// missing data. A band with live reports but no dx entry (only RBN / WSPR, or
// nothing at or above the conditions SNR floor) is "not scored", not "no reports".
export function verdictText(row) {
    if (!row) return '';
    const m = row.metrics;
    const station = stationWord(row);
    if (!m && !station) return row.dxReady ? (row.reports > 0 ? 'not scored' : 'no reports') : '';
    const parts = [];
    const word = station ? STATION_WORDS[station.level] : LEVEL_WORDS[String(m.activity_level || '')];
    if (word) parts.push(word);
    const reach = String(m?.reach_level || '');
    if (reach === 'longer' || reach === 'shorter') parts.push(`${reach} reach`);
    const tag = bandAreaTag(m);
    if (tag) parts.push(tag);
    return parts.join(', ');
}

// Spot count bucketed for a glance: "none", exact up to 999, then 1.2k / 40k /
// 1.2M. Never shows "1000" or "10.0k" (rounding carries into the next unit).
export function formatCount(n) {
    const v = Number(n);
    if (!Number.isFinite(v) || v < 0) return '';
    const r = Math.round(v);
    if (r === 0) return 'none';
    if (r < 1000) return String(r);
    if (r < 10000) {
        const s = (r / 1000).toFixed(1);
        return s === '10.0' ? '10k' : `${s}k`;
    }
    if (r < 1e6) {
        const k = Math.round(r / 1000);
        return k >= 1000 ? '1.0M' : `${k}k`;
    }
    const s = (r / 1e6).toFixed(1);
    return Number(s) >= 10 ? `${Math.round(r / 1e6)}M` : `${s}M`;
}

// The cuts of the two meanings: the level changes at these ratios
// (classifyActivityLevel and readStationBand on the server).
const ALL_REPORTS_CUTS = [1.5, 0.67];
const PER_STATION_CUTS = [1.4, 0.71];

// A value against normal as a factor: ×0.4, ×1 (within ±10% of normal),
// ×2.4, ×13, capped at >×99; ×0 below 0.05.
export function formatFactor(ratio, cuts = ALL_REPORTS_CUTS) {
    const r = Number(ratio);
    if (!Number.isFinite(r) || r < 0) return '';
    if (r < 0.05) return '×0';
    if (r >= 0.9 && r <= 1.1) return '×1';
    if (r > 99) return '>×99';
    if (r >= 10) return `×${Math.round(r)}`;
    // Near the lively and quiet cuts one decimal can put the number on the
    // wrong side of the verdict next to it (1.47 "normal" read ×1.5; 0.66 quiet
    // and 0.70 normal both read ×0.7): show two there.
    const pct = Math.round(r * 100);
    if (cuts.some((cut) => pct >= Math.round(cut * 100) - 5 && pct < Math.round(cut * 100) + 5)) return `×${(pct / 100).toFixed(2)}`;
    const s = r.toFixed(1);
    return s === '10.0' ? '×10' : `×${s}`;
}

// The numbers behind a row's reports line, or null without a baseline
// comparison. The ratio is the backend's like-for-like activity_ratio (what the
// verdict is derived from), else reports / normal.
function reportsFigures(row) {
    const m = row?.metrics;
    if (!m || m.activity_level === 'no_baseline') return null;
    const spots = Number(m.regional_spots);
    const expected = Number(m.regional_expected);
    if (!Number.isFinite(spots) || !Number.isFinite(expected)) return null;
    let ratio = Number(m.activity_ratio);
    if (m.activity_ratio == null || !Number.isFinite(ratio)) ratio = expected > 0 ? spots / expected : NaN;
    return { spots, expected, ratio };
}

// "1.2k · ×2.4": the region's reports in the window, bucketed, and their
// factor against the normal for this time of day. Blank without a baseline
// comparison; count only when no factor can be computed.
export function reportsPair(row) {
    const f = reportsFigures(row);
    if (!f) return '';
    return [formatCount(f.spots), formatFactor(f.ratio)].filter(Boolean).join(' · ');
}

// Exact numbers for the line's tooltip: "1,234 station reports in your region
// · normal 812 · ×1.52". regional_spots counts path ends in the region (the
// cluster baseline counts the same way, so the factor is like-for-like): a
// report with both stations in the region counts twice, which is why it is
// not labelled plain "reports" and can exceed what the map shows.
export function reportsTitle(row) {
    const f = reportsFigures(row);
    if (!f) return '';
    const parts = [`${Math.round(f.spots).toLocaleString('en-US')} station reports in your region`, `normal ${Math.round(f.expected).toLocaleString('en-US')}`];
    if (Number.isFinite(f.ratio) && f.ratio >= 0) parts.push(`×${f.ratio.toFixed(2)}`);
    return parts.join(' · ');
}

const whole = (n) => Math.round(Number(n)).toLocaleString('en-US');
const oneDecimal = (n) => Number(n).toLocaleString('en-US', { maximumFractionDigits: 1 });

/**
 * The lines of the row header. For the word per station the number is the
 * factor alone, because the total of reports does not explain it.
 */
export function bandHeaderTexts(row) {
    const verdict = verdictText(row);
    const s = stationWord(row);
    if (!s) return { verdict, note: '', pair: reportsPair(row), title: reportsTitle(row) };
    const compared = Number.isFinite(s.ratio);
    return {
        verdict,
        note: STATION_NOTES[s.note]?.[0] || '',
        pair: compared ? formatFactor(s.ratio, PER_STATION_CUTS) : '',
        title: compared ? `${oneDecimal(s.reports_per_station)} reports per station · normal ${oneDecimal(s.usual_reports_per_station)} · ×${s.ratio.toFixed(2)}` : '',
    };
}

// Why a band still has the word from all reports.
function allReportsReason(s) {
    switch (s?.reason) {
        case 'learning': return `HorstReporter does not know the usual reports per station for this hour yet: ${s.good_days} of 10 days are collected.`;
        case 'few_stations': return 'Your region usually has too few stations on this band to compare the reports per station.';
        case 'incomplete': return 'The reports per station cannot be compared now, because the data is not complete.';
        default: return '';
    }
}

function perStationLines(s) {
    const lines = ['Meaning: reports per station. The word compares how many reports each station in your region gets with the usual value for this hour. It always covers 30 minutes.'];
    if (s.level === 'weak') lines.push('Far fewer stations than usual are heard, but stations in your region still report others. So the band itself is weak.');
    if (s.level === 'too_few') lines.push('There are usually enough stations to compare, but now fewer than 20 are heard.');
    if (Number.isFinite(s.ratio)) {
        lines.push(`Reports per station: ${oneDecimal(s.reports_per_station)}, usually ${oneDecimal(s.usual_reports_per_station)} (×${s.ratio.toFixed(2)}).`);
    } else {
        lines.push(`Reports per station: no comparison now, usually ${oneDecimal(s.usual_reports_per_station)}.`);
    }
    const note = STATION_NOTES[s.note]?.[1];
    lines.push(`Stations heard at least twice: ${whole(s.stations)}, usually ${whole(s.usual_stations)}.${note ? ` ${note}` : ''}`);
    lines.push(`Reports in total: ${whole(s.sent_reports)}. "Usually" is the middle value of ${s.good_days} days.`);
    return lines;
}

function allReportsLines(row) {
    const lines = ['Meaning: all reports. The word compares the number of reports in your region with the usual number for this hour. More reports can also mean more operators.'];
    const m = row.metrics;
    const f = reportsFigures(row);
    if (f) {
        const factor = Number.isFinite(f.ratio) && f.ratio >= 0 ? ` (×${f.ratio.toFixed(2)})` : '';
        lines.push(`Reports in the last ${row.minutes} minutes: ${whole(f.spots)}, usually ${whole(f.expected)}${factor}. A report with both ends in your region counts twice.`);
    }
    if (!m) {
        lines.push(row.reports > 0 ? 'There are reports, but none that can be scored: FT8 or FT4 at -15 dB or more.' : `There are no reports from your area in the last ${row.minutes} minutes.`);
    } else if (m.activity_level === 'low_sample') {
        lines.push('There are too few reports for a comparison.');
    } else if (m.activity_level === 'no_baseline') {
        lines.push('The usual number of reports is not known for this hour.');
    }
    const reason = allReportsReason(row.station);
    if (reason) lines.push(reason);
    return lines;
}

/**
 * The row details: what the word means, the numbers behind it, and why a band
 * still has the word from all reports.
 * @returns {{title: string, lines: string[]}}
 */
export function bandDetail(row, band) {
    if (!row?.dxReady) return { title: band, lines: ['The conditions are loading.'] };
    const s = stationWord(row);
    const lines = s ? perStationLines(s) : allReportsLines(row);
    const reach = row.metrics?.reach_level;
    if (reach === 'longer' || reach === 'shorter') lines.push(`${reach === 'longer' ? 'Longer' : 'Shorter'} reach: the long paths are at least 30% ${reach} than usual.`);
    if (bandAreaTag(row.metrics)) lines.push('Wide area: your own squares have too few reports, so squares around them count too.');
    return { title: `${band}: ${verdictText(row) || 'as usual'}`, lines };
}
