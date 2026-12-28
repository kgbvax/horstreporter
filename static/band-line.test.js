import { describe, expect, it } from 'vitest';
import { bandLevels, bandLineText, pickBandLine } from './band-line.js';

const BANDS = ['80m', '40m', '30m', '20m', '17m', '15m', '12m', '10m'];
const clear = { state: 'clear', paths: { status: 'ok', missing: [] } };
const storm = { state: 'storm', paths: { status: 'ok', missing: [] } };
const usual = { '80m': ['EU', 'NA', 'AS', 'AF'], '40m': ['EU', 'NA', 'SA', 'AF', 'AS'], '30m': ['EU'], '20m': [], '17m': [], '15m': [], '12m': [], '10m': [] };
const pick = (over = {}) => pickBandLine({ bands: BANDS, usual, noShow: clear, ...over });
const facts = (over) => { const l = pick(over); return [l.fact, l.band, l.reason]; };

describe('pickBandLine', () => {
    it('prefers a busy band, then a quiet one, then the usual', () => {
        expect(facts({ levels: { '80m': 'above', '40m': 'normal', '30m': 'below' } })).toEqual(['above', '80m', 'usual']);
        expect(facts({ levels: { '40m': 'normal', '30m': 'below' } })).toEqual(['below', '30m', 'quieter']);
        expect(facts({ levels: { '80m': 'normal', '40m': 'normal' } })).toEqual(['normal', '40m', 'nothing_new']);
        expect(pick({ levels: { '80m': 'above' } }).regions).toEqual(['EU', 'NA', 'AS']);
    });

    it('does not call a band usual when the Almanac does not say so', () => {
        expect(facts({ levels: { '12m': 'above' } })).toEqual(['above', '12m', 'no_opening']);
        expect(facts({ levels: { '80m': 'above' }, usual: {} })).toEqual(['above', '80m', 'no_opening']);
    });

    it('treats a held sign as bad news, also when no path is missing', () => {
        expect(facts({ noShow: { ...clear, sign: true, gap_until: 1798100000 }, levels: { '80m': 'normal' } })).toEqual(['', '', 'bad_news']);
    });

    it('says nothing about a band without live reports or a band that is off', () => {
        expect(pick({ levels: { '40m': 'normal' } }).band).toBe('40m'); // 30m is absent, not silent
        expect(facts({ bands: ['20m'], levels: { '30m': 'below', '20m': 'normal' } })).toEqual(['nothing', '', 'quiet']);
        expect(pick({ bands: [] }).fact).toBe('bands_off');
    });

    it('names an opening he follows first, also during a storm', () => {
        const levels = { '80m': 'above' };
        expect(facts({ levels, why: { '15m': { code: 'cap' } } })).toEqual(['opening', '15m', 'cap']);
        expect(facts({ noShow: storm, why: { '10m': { code: 'confirming' } } })).toEqual(['opening', '10m', 'confirming']);
        expect(facts({ why: { '20m': { code: 'said' }, '10m': { code: 'min_gap', until: 5 } } })).toEqual(['opening', '10m', 'min_gap']);
        expect(facts({ why: { '20m': { code: 'answered' } } })).toEqual(['open', '20m', 'answered']);
        expect(facts({ levels, why: { '40m': { code: 'usual', kind: 'rising' } } })).toEqual(['rising', '40m', 'usual']);
        expect(pick({ why: { '40m': { code: 'usual', kind: 'dx_surge' } } }).fact).toBe('dx_surge');
    });

    it('leaves the fact to the storm or missing-paths section', () => {
        expect(facts({ noShow: storm, levels: { '80m': 'above' } })).toEqual(['', '', 'bad_news']);
        const uncertain = { state: 'uncertain', paths: { status: 'ok', missing: [{ band: '30m', regions: [] }] } };
        expect(facts({ noShow: uncertain, levels: { '30m': 'below', '40m': 'normal' } })).toEqual(['', '', 'bad_news']);
        expect(pick({ noShow: uncertain, why: { '30m': { code: 'confirming' } } }).band).toBe('');
        expect(facts({ noShow: uncertain, levels: { '30m': 'below', '80m': 'above' } })).toEqual(['above', '80m', 'usual']);
    });

    it('follows the storm rule after a strong storm and never calls the days after a storm nothing new', () => {
        const after = (sign) => ({ state: 'recovery', sign, paths: { status: 'ok', missing: [{ band: '40m', regions: [] }] } });
        const on40 = { '40m': { code: 'confirming' } };
        expect(facts({ noShow: after(true), levels: { '80m': 'above' } })).toEqual(['', '', 'bad_news']);
        expect(facts({ noShow: after(true), bands: [] })).toEqual(['', '', 'bad_news']);
        expect(pick({ noShow: after(true), why: on40 }).band).toBe('40m');
        expect(facts({ noShow: after(false), levels: { '80m': 'above' } })).toEqual(['above', '80m', 'usual']);
        expect(pick({ noShow: after(false), bands: [] }).fact).toBe('bands_off');
        expect(pick({ noShow: after(false), why: on40 }).band).toBe('');
        const nothingMissing = { state: 'recovery', sign: false, paths: { status: 'ok', missing: [] } };
        expect(facts({ noShow: nothingMissing, levels: { '80m': 'normal' } })).toEqual(['', '', 'bad_news']);
    });

    it('claims nothing about the bands when he cannot see', () => {
        const levels = { '30m': 'below' };
        expect(pick({ status: 'no_answer', levels }).fact).toBe('no_answer');
        for (const reason of ['feed_late', 'feed_low']) {
            expect(pick({ levels, noShow: { state: 'blind', paths: { status: 'blind', reason } } }).fact).toBe('feed');
        }
        // Only the path records are unreadable: the bands can still be judged.
        expect(pick({ levels, noShow: { state: 'blind', paths: { status: 'blind', reason: 'history' } } }).fact).toBe('below');
        // A callsign without a square: the server names that reason first.
        const noSquare = { state: 'too_little', paths: { status: 'too_little', reason: 'no_square' } };
        expect(pick({ levels, noShow: { ...noSquare, feed_lag_seconds: 1200 } }).fact).toBe('feed');
        expect(pick({ levels, noShow: noSquare }).fact).not.toBe('below');
        // Without a no-show answer nobody knows that the feed is good.
        expect(pick({ levels, noShow: null }).fact).not.toBe('below');
    });

    it('does not guess from too few reports', () => {
        expect(pick({ levels: { '40m': 'low_sample', '20m': 'no_baseline' } }).fact).toBe('too_few');
        expect(pick({ bands: ['12m', '10m'] }).fact).toBe('closed_hour');
        expect(pick({ bands: ['12m', '10m'], usual: { '12m': null, '10m': null } }).fact).toBe('too_few');
    });

    it('keeps the band while it still wins, and remembers that he spoke', () => {
        const levels = { '80m': 'normal', '40m': 'normal' };
        expect(pick({ levels, prevBand: '80m' }).band).toBe('80m');
        expect(pick({ levels: { ...levels, '80m': 'low_sample' }, prevBand: '80m' }).band).toBe('40m');
        expect(pick({ levels: { '12m': 'above' }, said: ['12m'] }).reason).toBe('said');
        // He called an opening, so a quiet band is not what he said.
        expect(pick({ levels: { '30m': 'below' }, said: ['30m'] }).reason).toBe('quieter');
        expect(pick({ levels: { '40m': 'normal' }, said: ['40m'] }).reason).toBe('nothing_new');
        // After a reload the episode starts again, but he did shout.
        expect(facts({ why: { '12m': { code: 'confirming' } }, said: ['12m'] })).toEqual(['open', '12m', 'said']);
    });
});

describe('the word from the reports per station', () => {
    const holding = [{ band: '30m', activity_level: 'below' }, { band: '20m', activity_level: 'above' }, { band: '40m', activity_level: 'normal' }];
    const station = (band, level) => ({ band, meaning: 'per_station', level });
    const allReports = (band, reason) => ({ band, meaning: 'all_reports', reason });

    it('takes the level from the meaning of each band', () => {
        const old = { '30m': 'below', '20m': 'above', '40m': 'normal' };
        expect(bandLevels({ holding })).toEqual(old);
        expect(bandLevels({ holding, station_bands: [allReports('20m', 'learning'), allReports('80m', 'incomplete')] })).toEqual(old);
        expect(bandLevels({ holding, station_bands: [station('20m', 'below'), station('40m', 'too_few'), allReports('30m', 'few_stations')] }))
            .toEqual({ '30m': 'below', '20m': 'station_below', '40m': '' });
        // A weak band often has no live report near the operator, so no holding[].
        expect(bandLevels({ holding: [], station_bands: [station('80m', 'weak'), station('17m', 'above')] })).toEqual({ '80m': 'weak' });
        expect(bandLevels(null)).toEqual({});
    });

    it('says that stations get out worse, and not that fewer operators are there', () => {
        const line = pick({ levels: bandLevels({ holding, station_bands: [station('20m', 'below')] }) });
        expect([line.fact, line.band, line.reason]).toEqual(['station_below', '20m', 'bad_news']);
        for (const lang of ['en', 'de']) {
            const t = bandLineText(line, lang);
            expect(t.fact).toMatch(lang === 'en' ? /20m get out worse than usual/ : /20m kommen die Stationen schlechter raus/);
            expect(t.fact + t.reason).not.toMatch(/operator|Funker|quiet|weniger los/);
        }
    });

    it('keeps the texts of all reports', () => {
        const line = pick({ levels: bandLevels({ holding: [holding[0]], station_bands: [allReports('30m', 'learning')] }) });
        expect(bandLineText(line, 'en')).toEqual({ fact: '30m is quieter than usual.', reason: 'At this hour it usually reaches Europe. Fewer reports can also mean fewer operators. I do not shout a guess.' });
        expect(bandLineText(line, 'de')).toEqual({ fact: 'Auf 30m ist weniger los als sonst.', reason: 'Um diese Zeit geht es da meist nach Europa. Weniger Meldungen können auch weniger Funker heißen. Ich brülle keine Vermutung heraus.' });
    });

    it('ranks good news, then a weak band, then a worse one', () => {
        const levels = { '80m': 'station_above', '40m': 'weak', '20m': 'station_below', '30m': 'below' };
        expect(facts({ levels })).toEqual(['station_above', '80m', 'usual']);
        expect(facts({ levels, said: ['80m'] })[2]).toBe('said');
        expect(facts({ levels: { ...levels, '80m': '' } })).toEqual(['weak', '40m', 'bad_news']);
        expect(facts({ levels: { '20m': 'station_below', '30m': 'below' } })).toEqual(['station_below', '20m', 'bad_news']);
        expect(facts({ levels: { '40m': 'station_normal' } })).toEqual(['station_normal', '40m', 'nothing_new']);
        expect(facts({ levels: { '20m': 'station_normal' } })).toEqual(['nothing', '', 'quiet']);
        // Too few stations: no level at all.
        expect(pick({ levels: { '40m': '' } }).fact).toBe('too_few');
    });

    it('does not call a band livelier whose stations get out worse', () => {
        const why = { '40m': { code: 'usual', kind: 'rising' } };
        expect(pick({ why, levels: { '40m': 'station_above' } }).fact).toBe('rising');
        expect(pick({ why, levels: { '40m': 'station_below' } }).fact).toBe('station_below');
        expect(pick({ why, levels: { '40m': 'weak' } }).fact).toBe('weak');
    });
});

describe('bandLineText', () => {
    it('has every text in both languages', () => {
        const lines = [
            ...['no_qth', 'looking', 'no_answer', 'feed', 'bands_off'].map((x) => [x, x]),
            ...['cap', 'cooldown', 'min_gap', 'confirming'].map((x) => ['opening', x]),
            ['open', 'said'], ['open', 'answered'], ['rising', 'usual'], ['dx_surge', 'usual'], ['above', 'no_opening'],
            ['below', 'quieter'], ['normal', 'nothing_new'], ['closed_hour', 'quiet'], ['nothing', 'quiet'], ['too_few', 'no_guess'],
            ['station_above', 'usual'], ['station_below', 'bad_news'], ['station_normal', 'nothing_new'], ['weak', 'bad_news'],
        ];
        const seen = { en: new Set(), de: new Set() };
        for (const [fact, reason] of lines) {
            for (const lang of ['en', 'de']) {
                const t = bandLineText({ fact, reason, band: '20m', regions: [], until: Date.UTC(2026, 11, 25, 18) }, lang);
                expect(t.fact, `${lang} ${fact}`).toMatch(/\w.*\.$/);
                expect(t.reason, `${lang} ${reason}`).toMatch(reason === 'bad_news' ? /^$/ : /\w.*\.$/);
                expect(t.fact + t.reason).not.toMatch(/undefined|Invalid/);
                seen[lang].add(t.fact);
            }
        }
        expect([...seen.de].some((x) => seen.en.has(x))).toBe(false);
        expect(bandLineText({ fact: '', reason: 'bad_news', band: '', regions: [], until: 0 }, 'en')).toEqual({ fact: '', reason: '' });
        expect(bandLineText({ fact: 'weak', reason: 'bad_news', band: '80m', regions: ['EU'], until: 0 }, 'en').reason).toBe('At this hour it usually reaches Europe.');
    });

    it('names the usual regions', () => {
        const line = { fact: 'above', reason: 'usual', band: '80m', regions: ['EU', 'NA', 'CAR'], until: 0 };
        expect(bandLineText(line, 'en')).toEqual({ fact: '80m is busier than usual.', reason: 'At this hour it usually reaches Europe, North America and the Caribbean. That is not news, that is Tuesday.' });
        expect(bandLineText(line, 'de').reason).toBe('Um diese Zeit geht es da meist nach Europa, nach Nordamerika und in die Karibik. Das ist keine Nachricht, das ist Dienstag.');
    });
});
