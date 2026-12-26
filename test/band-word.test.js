import { describe, expect, it } from 'vitest';
import { bandDetail, bandHeaderTexts, formatCount, formatFactor, reportsPair, reportsTitle, verdictText } from '../static/band-word.js';

const row = (metrics, dxReady = true) => ({ band: '20m', metrics, dxReady, reports: 5, minutes: 60 });

describe('verdictText', () => {
    it('relabels above / below normal as lively / quiet', () => {
        expect(verdictText(row({ activity_level: 'above' }))).toBe('lively');
        expect(verdictText(row({ activity_level: 'below' }))).toBe('quiet');
    });

    it('is blank for normal and before dx metrics arrive', () => {
        expect(verdictText(row({ activity_level: 'normal' }))).toBe('');
        expect(verdictText(row(null, false))).toBe('');
        expect(verdictText(null)).toBe('');
    });

    it('says no reports for a silent band, not scored for one with live reports but no dx entry', () => {
        expect(verdictText({ ...row(null, true), reports: 0 })).toBe('no reports');
        expect(verdictText(row(null, true))).toBe('not scored');
    });

    it('adds the reach qualifier, also to an otherwise blank verdict', () => {
        expect(verdictText(row({ activity_level: 'above', reach_level: 'longer' }))).toBe('lively, longer reach');
        expect(verdictText(row({ activity_level: 'normal', reach_level: 'shorter' }))).toBe('shorter reach');
        expect(verdictText(row({ activity_level: 'normal', reach_level: 'typical' }))).toBe('');
    });

    it('marks a band that only has a sample through the widened area', () => {
        expect(verdictText(row({ activity_level: 'normal', area_widened: true }))).toBe('wide area');
        expect(verdictText(row({ activity_level: 'above', reach_level: 'longer', area_widened: true }))).toBe('lively, longer reach, wide area');
        expect(verdictText(row({ activity_level: 'normal', area_widened: false }))).toBe('');
    });

    it('keeps the low sample and no baseline qualifiers', () => {
        expect(verdictText(row({ activity_level: 'low_sample' }))).toBe('low sample');
        expect(verdictText(row({ activity_level: 'no_baseline' }))).toBe('no baseline');
    });
});

describe('formatCount', () => {
    it.each([
        [0, 'none'], [7, '7'], [412, '412'], [999, '999'],
        [1000, '1.0k'], [1034, '1.0k'], [1234, '1.2k'], [9949, '9.9k'], [9960, '10k'],
        [40213, '40k'], [99500, '100k'], [999499, '999k'], [999500, '1.0M'],
        [1200000, '1.2M'], [9960000, '10M'], [25000000, '25M'],
    ])('%s → %s', (n, text) => {
        expect(formatCount(n)).toBe(text);
    });

    it('is blank for missing or negative input', () => {
        expect(formatCount(NaN)).toBe('');
        expect(formatCount(undefined)).toBe('');
        expect(formatCount(-3)).toBe('');
    });
});

describe('formatFactor', () => {
    it.each([
        [0, '×0'], [0.04, '×0'], [0.05, '×0.1'], [0.12, '×0.1'], [0.41, '×0.4'], [0.89, '×0.9'],
        [0.9, '×1'], [0.95, '×1'], [1.1, '×1'], [1.11, '×1.1'], [2.37, '×2.4'],
        [9.96, '×10'], [12.6, '×13'], [99, '×99'], [150, '>×99'],
        [1.47, '×1.47'], [1.5, '×1.50'], [0.66, '×0.66'], [0.7, '×0.70'], [1.6, '×1.6'], [0.6, '×0.6'],
    ])('%s → %s', (ratio, text) => {
        expect(formatFactor(ratio)).toBe(text);
    });

    it('is blank for missing or negative input', () => {
        expect(formatFactor(NaN)).toBe('');
        expect(formatFactor(-1)).toBe('');
    });
});

describe('reportsPair', () => {
    it('shows the bucketed region reports and their factor against normal', () => {
        expect(reportsPair(row({ activity_level: 'above', regional_spots: 1234, regional_expected: 812.4, activity_ratio: 2.37 }))).toBe('1.2k · ×2.4');
        expect(reportsPair(row({ activity_level: 'below', regional_spots: 0, regional_expected: 9, activity_ratio: 0 }))).toBe('none · ×0');
    });

    it('falls back to reports / normal without an activity ratio', () => {
        expect(reportsPair(row({ activity_level: 'above', regional_spots: 30, regional_expected: 12 }))).toBe('30 · ×2.5');
    });

    it('shows the count alone when no factor can be computed', () => {
        expect(reportsPair(row({ activity_level: 'low_sample', regional_spots: 5, regional_expected: 0 }))).toBe('5');
    });

    it('is blank without a baseline comparison', () => {
        expect(reportsPair(row({ activity_level: 'no_baseline', regional_spots: 10, regional_expected: 0 }))).toBe('');
        expect(reportsPair(row(null))).toBe('');
        expect(reportsPair(row({ activity_level: 'normal' }))).toBe('');
    });
});

describe('reportsTitle', () => {
    it('keeps the exact numbers for the tooltip', () => {
        expect(reportsTitle(row({ activity_level: 'above', regional_spots: 1234, regional_expected: 812.4, activity_ratio: 1.5191 })))
            .toBe('1,234 station reports in your region · normal 812 · ×1.52');
        expect(reportsTitle(row(null))).toBe('');
    });
});

// An entry of station_bands with the reports per station, as in docs/api.md.
const station = (over = {}) => ({
    band: '20m', meaning: 'per_station', level: 'normal', ratio: 1, good_days: 28,
    reports_per_station: 100, usual_reports_per_station: 100, stations: 40, usual_stations: 40, sent_reports: 4020, ...over,
});
const allReports = (over = {}) => ({ band: '20m', meaning: 'all_reports', good_days: 28, ...over });
const lively = { activity_level: 'above', regional_spots: 1234, regional_expected: 812, activity_ratio: 1.52 };
const withStation = (metrics, entry) => ({ ...row(metrics), station: entry });
const text = (r) => { const d = bandDetail(r, '20m'); return [d.title, ...d.lines].join('\n'); };

describe('the word from the reports per station', () => {
    it('AE1: only the crowd grew, so there is no word, and the note names the crowd', () => {
        const r = withStation(lively, station({ note: 'more', stations: 68 }));
        expect(bandHeaderTexts(r)).toMatchObject({ verdict: '', note: 'more stations heard', pair: '×1' });
        expect(text(r)).toContain('20m: as usual');
        expect(text(r)).toContain('More stations than usual are heard.');
    });

    it('AE2: a hidden loss reads quiet, with the note', () => {
        const r = withStation({ ...lively, activity_level: 'normal', activity_ratio: 1 }, station({ level: 'below', ratio: 0.68, note: 'more', reports_per_station: 68, stations: 52 }));
        expect(bandHeaderTexts(r)).toMatchObject({ verdict: 'quiet', note: 'more stations heard', pair: '×0.68' });
    });

    it('R4: the row has the factor alone, the details have all numbers', () => {
        const r = withStation(lively, station({ level: 'above', ratio: 1.45, reports_per_station: 62.4, usual_reports_per_station: 43, stations: 50, usual_stations: 43, sent_reports: 3130 }));
        expect(bandHeaderTexts(r).pair).toBe('×1.4');
        expect(bandHeaderTexts(r).title).toBe('62.4 reports per station · normal 43 · ×1.45');
        for (const part of ['Meaning: reports per station', '62.4, usually 43 (×1.45)', '50, usually 43', 'in total: 3,130', '28 days', '30 minutes']) {
            expect(text(r)).toContain(part);
        }
    });

    it('shows two decimals near its own limits', () => {
        const pair = (ratio) => bandHeaderTexts(withStation(null, station({ ratio }))).pair;
        expect([1.34, 1.39, 1.4, 1.5, 0.71, 0.72, 0.8].map(pair)).toEqual(['×1.3', '×1.39', '×1.40', '×1.5', '×0.71', '×0.72', '×0.8']);
    });

    it('AE10: a weak band without live reports says weak and not "no reports"', () => {
        const r = { ...withStation(null, station({ level: 'weak', ratio: undefined, stations: 8, usual_stations: 54 })), reports: 0 };
        expect(bandHeaderTexts(r)).toEqual({ verdict: 'weak', note: '', pair: '', title: '' });
        expect(text(r)).toContain('the band itself is weak');
        expect(text(r)).not.toMatch(/NaN|undefined|no reports/);
    });

    it('says when there are too few stations to judge', () => {
        const r = withStation(lively, station({ level: 'too_few', ratio: undefined, stations: 15, usual_stations: 25 }));
        expect(bandHeaderTexts(r)).toMatchObject({ verdict: 'too few stations to judge', pair: '' });
        expect(text(r)).toContain('15, usually 25');
    });

    it('keeps the reach beside the new word and explains it', () => {
        const r = withStation({ ...lively, reach_level: 'longer', area_widened: true }, station({ level: 'below', ratio: 0.5 }));
        expect(verdictText(r)).toBe('quiet, longer reach, wide area');
        expect(text(r)).toMatch(/at least 30% longer/);
        expect(text(r)).toMatch(/squares around them/);
    });
});

describe('the word from all reports', () => {
    it('AE3: names the days that are collected', () => {
        const r = withStation(lively, allReports({ reason: 'learning', good_days: 6 }));
        expect(bandHeaderTexts(r)).toMatchObject({ verdict: 'lively', note: '', pair: '1.2k · ×1.52' });
        expect(text(r)).toContain('Meaning: all reports');
        expect(text(r)).toContain('6 of 10 days are collected');
    });

    it('AE8: a thin area keeps its word and says why', () => {
        const r = withStation(lively, allReports({ reason: 'few_stations' }));
        expect(verdictText(r)).toBe('lively');
        expect(text(r)).toContain('usually has too few stations');
    });

    it('names incomplete data as the reason', () => {
        expect(text(withStation(lively, allReports({ reason: 'incomplete' })))).toContain('the data is not complete');
    });

    it('without station_bands the row is as before and the details have no number of stations', () => {
        const r = row(lively);
        expect(bandHeaderTexts(r)).toEqual({ verdict: 'lively', note: '', pair: reportsPair(r), title: reportsTitle(r) });
        expect(text(r)).toContain('Meaning: all reports');
        expect(text(r)).toContain('1,234, usually 812 (×1.52)');
        expect(text(r)).not.toMatch(/station/i);
    });

    it('has details for a band without a score and before the first answer', () => {
        expect(text({ ...row(null), reports: 0 })).toContain('There are no reports from your area in the last 60 minutes.');
        expect(text(row(null))).toContain('none that can be scored');
        expect(text(row({ activity_level: 'no_baseline' }))).toContain('not known for this hour');
        expect(text(null)).toContain('loading');
        expect(text(row(null, false))).toContain('loading');
    });
});
