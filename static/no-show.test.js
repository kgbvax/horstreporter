import { describe, it, expect } from 'vitest';
import { NO_ANSWER, currentNoShow, noShowSection, noShowSignLabel, NO_SHOW_STALE_MS } from './no-show.js';

const storm = { available: true, active: true, index: 'Kp', value: 5.3, from: 1798081200, to: 1798092000, until: 1798178400, source: 'GFZ Potsdam' };
const missing = (closed = false) => [
    { band: '30m', regions: [{ region: 'NA', live: 2, usual: 33.9, closed: false }] },
    { band: '20m', regions: [{ region: 'NA', live: 0, usual: 40, closed }] },
];
const answer = (over = {}) => ({
    state: 'clear', sign: false, not_your_radio: false, generated_at: 1798100000,
    storm: { available: true, active: false },
    paths: { status: 'ok', usual: 12, looks_normal: true, missing: [] },
    ...over,
});
const paths = (over) => ({ status: 'ok', usual: 12, looks_normal: false, missing: [], ...over });
const allText = (s) => [s.title, ...s.lines, ...s.missing.flatMap((m) => m.regions), ...s.outro].join('\n');

describe('noShowSection', () => {
    it('says nothing on an ordinary evening', () => {
        expect(noShowSection(answer(), 'en')).toBeNull();
        expect(noShowSection(null, 'en')).toBeNull();
    });

    it('warns in a storm and says that the paths look normal only when they do', () => {
        const calm = allText(noShowSection(answer({ state: 'storm', sign: true, storm }), 'en'));
        expect(calm).toMatch(/Magnetic storm: Kp 5\.3/);
        expect(calm).toMatch(/can fail/);
        expect(calm).toMatch(/look normal/);
        const unknown = allText(noShowSection(answer({ state: 'storm', sign: true, storm, paths: paths({ status: 'blind', reason: 'feed_low' }) }), 'en'));
        expect(unknown).not.toMatch(/look normal/);
        expect(unknown).toMatch(/feed is late or broken/);
    });

    it('names bands and regions, not the storm as the proven cause', () => {
        const s = noShowSection(answer({ state: 'no_show', sign: true, storm, paths: paths({ missing: missing() }), works_now: { band: '40m', region: 'EU', live: 120 } }), 'en');
        expect(s.missing.map((m) => m.band)).toEqual(['30m', '20m']);
        expect(s.title).toMatch(/not your radio/);
        expect(allText(s)).toMatch(/North America: 2 reports, usually 34/);
        expect(allText(s)).toMatch(/40m to Europe works now/);
        expect(allText(s)).toMatch(/cannot prove/);
        expect(s.sourceName).toBe('GFZ Potsdam');
    });

    it('AE9: never calls a usual path closed, and names the beacons only when they fail too', () => {
        const build = (closed, lang) => allText(noShowSection(answer({ state: 'uncertain', paths: paths({ missing: missing(closed) }) }), lang));
        for (const closed of [false, true]) {
            expect(build(closed, 'en')).not.toMatch(/closed/i);
            expect(build(closed, 'de')).not.toMatch(/\bzu\b/);
        }
        expect(build(true, 'en')).toMatch(/North America: no reports, usually 40\. The beacons fail too/);
        expect(build(true, 'de')).toMatch(/Nordamerika: keine Meldungen, sonst 40\. Baken fehlen auch/);
        expect(build(false, 'en')).not.toMatch(/beacons/);
        expect(build(false, 'de')).not.toMatch(/Baken/);
    });

    it('marks a path without a storm as not certain and states no storm', () => {
        const s = noShowSection(answer({ state: 'uncertain', paths: paths({ missing: missing() }) }), 'en');
        expect(allText(s)).toMatch(/Not certain/);
        expect(allText(s)).not.toMatch(/storm/i);
        expect(allText(s)).toMatch(/know no path that works now/);
        expect(s.sourceName).toBe('');
    });

    it('names the next opening, with a caution in a storm', () => {
        const next = { band: '17m', region: 'AS', start: '07:30', starts_in_min: 90 };
        const base = { paths: paths({ missing: missing() }), next_opening: next };
        expect(allText(noShowSection(answer({ ...base, state: 'uncertain' }), 'en'))).toMatch(/17m to Asia usually opens at about \d\d:\d\d\./);
        expect(allText(noShowSection(answer({ ...base, state: 'no_show', storm }), 'en'))).toMatch(/if the storm lets it/);
    });

    it('says the judgment of the next opening, and drops it with an old answer', () => {
        const data = (judgment, band = '10m') => answer({ state: 'uncertain', paths: paths({ missing: missing() }), next_opening: { band, region: 'NA', start: '14:00', starts_in_min: 60, judgment } });
        const outro = (d, lang) => noShowSection(d, lang).outro;
        expect(outro(data('doubtful'), 'en').at(-1)).toBe('Today I doubt it.');
        expect(outro(data('doubtful'), 'de').at(-1)).toBe('Heute habe ich da Zweifel.');
        expect(outro(data('likely'), 'en').at(-1)).toMatch(/probably open today/);
        expect(outro(data('likely'), 'de').at(-1)).toMatch(/wahrscheinlich/);
        // Without a judgment the text is the one without this field.
        expect(outro(data(undefined, '40m'), 'en').at(-1)).toMatch(/^40m to North America usually opens at about \d\d:\d\d\.$/);
        const at = 1798100000_000;
        const old = currentNoShow(data('doubtful'), at, at + NO_SHOW_STALE_MS + 1);
        expect(old.next_opening).toBeNull();
        expect(allText(noShowSection(old, 'en'))).not.toMatch(/doubt/);
    });

    it('has every state in both languages', () => {
        for (const state of ['no_show', 'storm', 'uncertain', 'blind', 'too_little']) {
            const status = ['blind', 'too_little'].includes(state) ? state : 'ok';
            const data = answer({ state, storm, sign: true, paths: paths({ status, missing: status === 'ok' ? missing(true) : [] }) });
            const en = allText(noShowSection(data, 'en'));
            const de = allText(noShowSection(data, 'de'));
            expect(en).not.toBe(de);
            expect(`${en}${de}`).not.toMatch(/undefined|NaN/);
        }
    });
});

describe('the days after a storm', () => {
    const day = 86400;
    const at = 1798100000;
    const recovery = (over = {}) => ({ region: 'NA', value: 5.3, ended: at - 3600, until: at + 2 * day, source: 'GFZ Potsdam', ...over });
    const calm = (over = {}) => answer({ state: 'recovery', recovery: recovery(), ...over });

    it('names the last day of the recovery, not the day that starts at its end', () => {
        const until = new Date(2026, 11, 28).getTime() / 1000; // midnight in the browser's time zone
        expect(allText(noShowSection(calm({ recovery: recovery({ until }) }), 'en'))).toContain('until 27 Dec');
    });
    const date = (sec, locale) => new Date(sec * 1000).toLocaleDateString(locale, { day: 'numeric', month: 'short' });

    it('says that a storm ended, how strong it was and until when the path can be weak', () => {
        const s = noShowSection(calm(), 'en');
        expect(allText(s)).toContain(`ended on ${date(at - 3600, 'en-GB')}`);
        expect(allText(s)).toMatch(/Kp 5\.3/);
        expect(allText(s)).toContain(`40m and 80m to North America can still be weak until ${date(at + 2 * day, 'en-GB')}`);
        expect(allText(s)).toMatch(/look normal/);
        expect(s.sourceName).toBe('GFZ Potsdam');
        const de = allText(noShowSection(calm({ recovery: recovery({ region: 'EU' }) }), 'de'));
        expect(de).toMatch(/Kp 5,3/);
        expect(de).toContain(`40m und 80m nach Europa können noch bis ${date(at + 2 * day, 'de-DE')} schwach sein`);
        expect(de).not.toMatch(/undefined|NaN/);
    });

    it('calls a missing path not certain until the server is sure', () => {
        const early = allText(noShowSection(calm({ paths: paths({ missing: missing() }) }), 'en'));
        expect(early).toMatch(/Not certain/);
        const sure = noShowSection(calm({ state: 'no_show', sign: true, paths: paths({ missing: missing() }) }), 'en');
        expect(sure.title).toMatch(/not your radio/);
        expect(allText(sure)).toMatch(/ended on[^]*cannot prove/);
        expect(allText(sure)).not.toMatch(/Not certain/);
    });

    it('has its own label, and only with a sign', () => {
        expect(noShowSignLabel(calm(), 'en')).toBe('');
        expect(noShowSignLabel(calm({ sign: true }), 'en')).toMatch(/storm is over/);
        expect(noShowSignLabel(calm({ sign: true }), 'de')).toMatch(/sturm ist vorbei/);
    });

    it('keeps the message and the sign of an old answer until their own end', () => {
        const data = answer({ state: 'no_show', sign: true, recovery: recovery({ sign_until: at + day }), paths: paths({ missing: missing() }) });
        const old = (sec) => currentNoShow(data, at * 1000, sec * 1000);
        expect(old(at + 600)).toMatchObject({ state: 'recovery', sign: true });
        expect(allText(noShowSection(old(at + 600), 'en'))).toMatch(/can still be weak[^]*no fresh answer/);
        expect(old(at + 600).paths.missing).toEqual([]);
        expect(old(at + day)).toMatchObject({ state: 'recovery', sign: false });
        expect(old(at + 2 * day)).toMatchObject({ state: 'blind', sign: false });
        expect(allText(noShowSection(old(at + 2 * day), 'en'))).not.toMatch(/storm/i);
        const ordinary = currentNoShow(calm({ state: 'no_show', sign: true }), at * 1000, (at + 600) * 1000);
        expect(ordinary).toMatchObject({ state: 'recovery', sign: false });
    });
});

describe('honest limits', () => {
    const uncertain = (over) => answer({ state: 'uncertain', paths: paths({ missing: missing() }), ...over });

    it('does not clear the radio when the whole area went quiet', () => {
        const s = allText(noShowSection(uncertain({ paths: paths({ missing: missing(), area_quiet: true }) }), 'en'));
        expect(s).toMatch(/one busy station that stopped/);
        expect(s).not.toMatch(/not your radio/);
    });

    it('does not call an unread Almanac "no opening"', () => {
        const s = allText(noShowSection(uncertain({ openings_unknown: true }), 'en'));
        expect(s).toMatch(/cannot look up/);
        expect(s).not.toMatch(/Go to bed/);
    });

    it('asks for a locator when the place is not known', () => {
        const little = (reason) => allText(noShowSection(answer({ state: 'too_little', paths: paths({ status: 'too_little', reason }) }), 'en'));
        expect(little('no_square')).toMatch(/Enter a locator/);
        expect(little('short_history')).toMatch(/ten days/);
        expect(little('')).toMatch(/too few reports/);
    });

    it('uses the singular and the article of a region', () => {
        const one = [{ band: '30m', regions: [{ region: 'NA', live: 1, usual: 12, closed: false }] }];
        const data = uncertain({ paths: paths({ missing: one }), works_now: { band: '20m', region: 'CAR', live: 30 } });
        expect(allText(noShowSection(data, 'de'))).toMatch(/1 Meldung, sonst 12[^]*20m in die Karibik geht jetzt/);
        expect(allText(noShowSection(data, 'en'))).toMatch(/1 report, usually 12[^]*20m to the Caribbean works now/);
    });

    it('says that he cannot see when the server never answered', () => {
        expect(currentNoShow(NO_ANSWER, 0, NO_SHOW_STALE_MS)).toBeNull();
        expect(allText(noShowSection(currentNoShow(NO_ANSWER, 0, NO_SHOW_STALE_MS + 1), 'en'))).toMatch(/no fresh answer/);
    });
});

describe('sign and age of the answer', () => {
    it('labels only an answer with a sign', () => {
        expect(noShowSignLabel(answer(), 'en')).toBe('');
        expect(noShowSignLabel(answer({ state: 'storm', sign: true }), 'en')).toMatch(/storm/);
        expect(noShowSignLabel(answer({ state: 'no_show', sign: true }), 'de')).toMatch(/Funkgerät/);
    });

    it('explains a held sign, also when no path is missing any more', () => {
        const gap_until = 1798100000;
        const clear = answer({ sign: true, gap_until, paths: paths({}) });
        const some = answer({ state: 'uncertain', sign: true, gap_until, paths: paths({ missing: missing() }) });
        for (const lang of ['en', 'de']) {
            for (const data of [clear, some]) {
                const s = noShowSection(data, lang);
                expect(s.title).toMatch(/not back yet|noch nicht wieder da/);
                expect(allText(s)).toMatch(/at least 90 minutes\. One better moment|mindestens 90 Minuten .*Ein besserer Moment/);
                expect(allText(s)).not.toMatch(/Not certain|Noch nicht sicher|undefined/);
                expect(noShowSignLabel(data, lang)).toMatch(/not back yet|noch nicht wieder da/);
            }
        }
        expect(noShowSection(answer(), 'en')).toBeNull();
    });

    it('keeps the storm as the headline of a held sign after a storm', () => {
        const recovery = { region: 'NA', value: 5.3, ended: 1798096400, until: 1798272800, source: 'GFZ Potsdam' };
        const data = answer({ state: 'recovery', sign: true, gap_until: 1798100000, recovery, paths: paths({}) });
        expect(noShowSection(data, 'en').title).toMatch(/storm is over/);
        expect(allText(noShowSection(data, 'en'))).toMatch(/One better moment/);
        expect(noShowSignLabel(data, 'en')).toMatch(/storm is over/);
    });

    it('drops a held sign with an old answer', () => {
        const at = 1798100000_000;
        const old = currentNoShow(answer({ state: 'uncertain', sign: true, gap_until: 1798100000 }), at, at + NO_SHOW_STALE_MS + 1);
        expect(old.sign).toBe(false);
        expect(allText(noShowSection(old, 'en'))).not.toMatch(/One better moment/);
    });

    it('drops path statements after five minutes and keeps the storm until its end', () => {
        const data = answer({ state: 'no_show', sign: true, storm, paths: paths({ missing: missing() }), works_now: { band: '40m', region: 'EU', live: 9 } });
        const at = 1798100000_000;
        expect(currentNoShow(data, at, at + NO_SHOW_STALE_MS)).toBe(data);
        const old = currentNoShow(data, at, at + NO_SHOW_STALE_MS + 1);
        expect(old).toMatchObject({ state: 'storm', sign: true, works_now: null });
        expect(old.paths.missing).toEqual([]);
        expect(allText(noShowSection(old, 'en'))).toMatch(/no fresh answer/);
        expect(currentNoShow(data, at, storm.until * 1000 + 1)).toMatchObject({ state: 'blind', sign: false });
        const noStorm = answer({ state: 'no_show', sign: true });
        expect(currentNoShow(noStorm, at, at + NO_SHOW_STALE_MS + 1)).toMatchObject({ state: 'blind', sign: false });
    });

    it('does not say that nothing works when the line below names a band', () => {
        const data = { state: 'uncertain', generated_at: 0, storm: { active: false }, paths: { status: 'ok', missing: [{ band: '40m', regions: [{ region: 'NA', live: 1, usual: 30 }] }] } };
        expect(noShowSection(data, 'en').outro.join(' ')).toMatch(/no path that works/);
        expect(noShowSection(data, 'en', true).outro.join(' ')).not.toMatch(/no path that works/);
    });
});
