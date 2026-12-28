// Horst-Kevin's sign: what /api/no_show means, in his words.
//
// The server decides (cmd/horstreporter/no_show.go); this module only turns its
// answer into text. Pure, no DOM. A storm is always a fact with a time, never
// the proven cause. A missing path is never called "closed", because it is
// usually open at this hour and half of these paths come back soon. "closed" of
// the server only adds that the beacons fail too.

import { WSPR_REGION_NAMES } from './utils.js';

// An answer older than this no longer says anything about paths.
export const NO_SHOW_STALE_MS = 5 * 60_000;

// Stands in for the answer while none arrived; receivedAt is then the first try.
export const NO_ANSWER = {
    state: 'blind', sign: false, not_your_radio: false, storm: { active: false },
    paths: { status: 'blind', reason: 'stale', usual: 0, looks_normal: false, missing: [] },
};

const REGIONS_DE = {
    EU: 'Europa', NA: 'Nordamerika', SA: 'Südamerika', AF: 'Afrika', AS: 'Asien',
    JA: 'Japan', OC: 'Ozeanien', VK: 'Australien', KH6: 'Hawaii', CAR: 'Karibik', AN: 'Antarktis',
};

const TEXT = {
    en: {
        locale: 'en-GB',
        region: (code) => WSPR_REGION_NAMES[code] || code,
        titles: {
            no_show: 'It is probably not your radio',
            storm: 'Magnetic storm. Do not blame your radio yet',
            recovery: 'The storm is over. The bands can still feel it',
            uncertain: 'Something is missing',
            held: 'The bands are not back yet',
            blind: 'I cannot see right now',
            too_little: 'I cannot judge your paths',
        },
        storm: (s, when) => `Magnetic storm: ${s.index} ${s.value}, ${when}.`,
        stormWarns: 'Long paths on the lower bands can fail in the next hours, and they can fail fast.',
        stormContext: 'The storm can be the reason. I cannot prove it.',
        recovery: (r, ended) => `A magnetic storm ended on ${ended}. It reached Kp ${r.value}.`,
        recoveryWarns: (r, until) => `40m and 80m to ${r} can still be weak until ${until}.`,
        looksNormal: 'So far the usual paths from your area look normal.',
        severalMissing: 'Paths that are here almost every day are missing on several bands.',
        held: (at) => `Until ${at}, paths that are here almost every day were missing on several bands for at least 90 minutes. One better moment proves nothing, so I still warn you.`,
        notCertain: 'Not certain yet. A gap like this can be chance.',
        areaQuiet: 'Nearly everything from your area is gone, short paths too. That can be the bands. It can also be one busy station that stopped. Make sure that it is not yours.',
        less: (r, live, usual) => `${r}: ${live} ${live === 1 ? 'report' : 'reports'}, usually ${usual}`,
        closed: (r, usual) => `${r}: no reports, usually ${usual}. The beacons fail too`,
        to: (code) => (['CAR'].includes(code) ? `the ${WSPR_REGION_NAMES[code]}` : TEXT.en.region(code)),
        works: (band, r, live) => `${band} to ${r} works now (${live} reports). Go there.`,
        next: (band, r, at, storm) => `${band} to ${r} usually opens at about ${at}${storm ? ', if the storm lets it' : ''}.`,
        judged: { likely: 'It will probably open today.', doubtful: 'Today I doubt it.' },
        noAlmanac: 'I know no path that works now, and I cannot look up the next opening.',
        nothing: 'I know no path that works now and no opening in the next hours. Go to bed.',
        blind: {
            history: 'I cannot read my records, so I do not know which paths are missing.',
            stale: 'I get no fresh answer from the server, so I do not know which paths are missing.',
            feed: 'The report feed is late or broken, so I do not know which paths are missing.',
        },
        tooLittle: 'There are too few reports from your area at this hour to judge single paths. So I do not say that they are fine.',
        noSquare: 'I do not know exactly where you are. Enter a locator, then I can look at your paths.',
        shortHistory: 'I have less than ten days of records. That is too short to judge single paths.',
        source: 'Magnetic index:',
        sign: { storm: 'Horst-Kevin warns: magnetic storm. Open his panel', recovery: 'Horst-Kevin warns: the magnetic storm is over, but the bands can still feel it. Open his panel', no_show: 'Horst-Kevin says: it is probably not your radio. Open his panel', held: 'Horst-Kevin says: the bands are not back yet. Open his panel' },
    },
    de: {
        locale: 'de-DE',
        region: (code) => REGIONS_DE[code] || code,
        titles: {
            no_show: 'Es liegt wohl nicht an deinem Funkgerät',
            storm: 'Magnetsturm. Schimpf noch nicht auf dein Funkgerät',
            recovery: 'Der Sturm ist vorbei. Die Bänder merken ihn vielleicht noch',
            uncertain: 'Da fehlt etwas',
            held: 'Die Bänder sind noch nicht wieder da',
            blind: 'Ich sehe gerade nichts',
            too_little: 'Über deine Wege kann ich nichts sagen',
        },
        storm: (s, when) => `Magnetsturm: ${s.index} ${String(s.value).replace('.', ',')}, ${when}.`,
        stormWarns: 'Weite Wege auf den unteren Bändern können in den nächsten Stunden ausfallen, und zwar schnell.',
        stormContext: 'Der Sturm kann der Grund sein. Beweisen kann ich es nicht.',
        recovery: (r, ended) => `Am ${ended} ging ein Magnetsturm zu Ende. Er kam auf Kp ${String(r.value).replace('.', ',')}.`,
        recoveryWarns: (r, until) => `40m und 80m ${r} können noch bis ${until} schwach sein.`,
        looksNormal: 'Bisher sehen die üblichen Wege aus deiner Gegend normal aus.',
        severalMissing: 'Wege, die sonst fast jeden Tag da sind, fehlen auf mehreren Bändern.',
        held: (at) => `Bis ${at} fehlten mindestens 90 Minuten lang auf mehreren Bändern Wege, die sonst fast jeden Tag da sind. Ein besserer Moment beweist nichts, also warne ich noch.`,
        notCertain: 'Noch nicht sicher. So eine Lücke kann Zufall sein.',
        areaQuiet: 'Aus deiner Gegend fehlt fast alles, auch die kurzen Wege. Das können die Bänder sein. Es kann aber auch eine fleißige Station sein, die gerade aus ist. Schau nach, ob es deine ist.',
        less: (r, live, usual) => `${r}: ${live} ${live === 1 ? 'Meldung' : 'Meldungen'}, sonst ${usual}`,
        closed: (r, usual) => `${r}: keine Meldungen, sonst ${usual}. Baken fehlen auch`,
        to: (code) => (['CAR', 'AN'].includes(code) ? `in die ${REGIONS_DE[code]}` : `nach ${TEXT.de.region(code)}`),
        works: (band, r, live) => `${band} ${r} geht jetzt (${live} Meldungen). Ab dahin.`,
        next: (band, r, at, storm) => `${band} ${r} öffnet meist gegen ${at}${storm ? ', falls der Sturm es zulässt' : ''}.`,
        judged: { likely: 'Heute klappt das wahrscheinlich.', doubtful: 'Heute habe ich da Zweifel.' },
        noAlmanac: 'Ich kenne keinen Weg, der jetzt geht. Die nächste Öffnung kann ich gerade nicht nachsehen.',
        nothing: 'Ich kenne keinen Weg, der jetzt geht, und keine Öffnung in den nächsten Stunden. Geh ins Bett.',
        blind: {
            history: 'Ich komme nicht an meine Aufzeichnungen. Welche Wege fehlen, weiß ich nicht.',
            stale: 'Der Server antwortet mir nicht. Welche Wege fehlen, weiß ich nicht.',
            feed: 'Die Meldungen kommen zu spät oder gar nicht. Welche Wege fehlen, weiß ich nicht.',
        },
        tooLittle: 'Aus deiner Gegend kommen um diese Zeit zu wenige Meldungen, um einzelne Wege zu beurteilen. Also sage ich auch nicht, dass sie gut sind.',
        noSquare: 'Ich weiß nicht genau, wo du bist. Gib einen Locator ein, dann sehe ich mir deine Wege an.',
        shortHistory: 'Ich habe erst Aufzeichnungen von weniger als zehn Tagen. Das ist zu kurz, um einzelne Wege zu beurteilen.',
        source: 'Magnetindex:',
        sign: { storm: 'Horst-Kevin warnt: Magnetsturm. Öffne sein Fenster', recovery: 'Horst-Kevin warnt: Der Magnetsturm ist vorbei, aber die Bänder merken ihn vielleicht noch. Öffne sein Fenster', no_show: 'Horst-Kevin sagt: Es liegt wohl nicht an deinem Funkgerät. Öffne sein Fenster', held: 'Horst-Kevin sagt: Die Bänder sind noch nicht wieder da. Öffne sein Fenster' },
    },
};

/**
 * The answer as it still holds at `now`. A storm and the days after it stay a
 * fact until their end time; statements about paths expire with the answer.
 * Null without an answer.
 * @param {any} data /api/no_show response
 * @param {number} receivedAt ms
 * @param {number} now ms
 */
export function currentNoShow(data, receivedAt, now) {
    if (!data) return null;
    // This server has never answered, or not for this place.
    if (data === NO_ANSWER) return now - receivedAt > NO_SHOW_STALE_MS ? NO_ANSWER : null;
    if (now - receivedAt <= NO_SHOW_STALE_MS) return data;
    const active = Boolean(data.storm?.active) && now < (data.storm.until || 0) * 1000;
    const recovery = data.recovery && now < data.recovery.until * 1000 ? data.recovery : null;
    return {
        ...data,
        state: active ? 'storm' : recovery ? 'recovery' : 'blind',
        sign: active || now < (recovery?.sign_until || 0) * 1000,
        not_your_radio: false,
        gap_until: 0,
        storm: active ? data.storm : { ...data.storm, active: false },
        recovery,
        paths: { status: 'blind', reason: 'stale', usual: 0, looks_normal: false, missing: [] },
        works_now: null,
        next_opening: null,
    };
}

// gap_until: the gap of the last 90 minutes keeps the sign on, although a path
// is back for the moment. A storm or its
// recovery stays the headline; else the hold has its own texts.
const textKey = (data) => (data.gap_until && data.state !== 'recovery' ? 'held' : data.state);

/**
 * The panel section for one answer, or null when there is nothing to explain.
 * `bandNamed`: the line below names a band with activity, so "I know no path
 * that works" is left out.
 * @returns {null | {title: string, lines: string[], missing: {band: string, regions: string[]}[], outro: string[], source: string, sourceName: string}}
 */
export function noShowSection(data, lang, bandNamed = false) {
    if (!data || !data.paths) return null;
    const t = TEXT[lang] || TEXT.en;
    const title = t.titles[textKey(data)];
    if (!title) return null; // clear
    const { storm, recovery, paths } = data;
    const date = (sec) => new Date(sec * 1000).toLocaleDateString(t.locale, { day: 'numeric', month: 'short' });
    const active = Boolean(storm?.active);
    const lines = [];
    const outro = [];

    if (data.state === 'no_show') lines.push(t.severalMissing);
    if (data.gap_until) lines.push(t.held(clock(data.gap_until, t)));
    if (active) {
        lines.push(t.storm(storm, `${date(storm.from)} ${clock(storm.from, t)}–${clock(storm.to, t)}`));
        lines.push(data.state === 'no_show' ? t.stormContext : t.stormWarns);
    }
    if (recovery) {
        lines.push(t.recovery(recovery, date(recovery.ended)), t.recoveryWarns(t.to(recovery.region), date(recovery.until - 1)));
        if (data.state === 'no_show') lines.push(t.stormContext);
    }
    if (paths.status === 'blind') lines.push(t.blind[paths.reason] || t.blind.feed);
    if (paths.status === 'too_little') lines.push({ no_square: t.noSquare, short_history: t.shortHistory }[paths.reason] || t.tooLittle);
    if (paths.looks_normal) lines.push(t.looksNormal);

    const missing = (paths.missing || []).map((b) => ({
        band: b.band,
        regions: b.regions.map((r) => {
            const usual = Math.round(r.usual);
            return r.closed ? t.closed(t.region(r.region), usual) : t.less(t.region(r.region), r.live, usual);
        }),
    }));
    if (missing.length) {
        if (data.state !== 'no_show' && !data.gap_until) outro.push(paths.area_quiet ? t.areaQuiet : t.notCertain);
        const w = data.works_now;
        const n = data.next_opening;
        if (w) outro.push(t.works(w.band, t.to(w.region), w.live));
        else if (n) {
            outro.push(t.next(n.band, t.to(n.region), clock(data.generated_at + n.starts_in_min * 60, t), active));
            if (t.judged[n.judgment]) outro.push(t.judged[n.judgment]);
        }
        else if (!bandNamed) outro.push(data.openings_unknown ? t.noAlmanac : t.nothing);
    }
    return { title, lines, missing, outro, source: active || recovery ? t.source : '', sourceName: (active ? storm.source : recovery?.source) || '' };
}

/** Title and screen-reader label of the sign, '' without a sign. */
export function noShowSignLabel(data, lang) {
    if (!data?.sign) return '';
    return (TEXT[lang] || TEXT.en).sign[textKey(data)] || '';
}

/** Region names as they follow "reaches" (English) or "geht es" (German). */
export function regionPhrases(codes, lang) {
    const t = TEXT[lang] || TEXT.en;
    return codes.map((code) => t.to(code));
}

function clock(sec, t) {
    return new Date(sec * 1000).toLocaleTimeString(t.locale, { hour: '2-digit', minute: '2-digit' });
}
