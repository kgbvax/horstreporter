// Horst-Kevin's sign: what /api/no_show means, in his words.
//
// The server decides (cmd/horstreporter/no_show.go); this module only turns its
// answer into text. Pure, no DOM. A storm is always a fact with a time, never
// the proven cause, and "closed" is said only for paths the server calls closed.

import { WSPR_REGION_NAMES } from './utils.js';

// An answer older than this no longer says anything about paths.
export const NO_SHOW_STALE_MS = 5 * 60_000;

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
            uncertain: 'Something is missing',
            blind: 'I cannot see right now',
            too_little: 'Too quiet around you to judge',
        },
        storm: (s, when) => `Magnetic storm: ${s.index} ${s.value}, ${when}.`,
        stormWarns: 'Long paths on the lower bands can fail, and they can fail fast.',
        stormContext: 'The storm can be the reason. I cannot prove it.',
        looksNormal: 'So far the usual paths from your area look normal.',
        severalMissing: 'Paths that are here almost every day are missing on several bands.',
        notCertain: 'Not certain yet. A gap like this can be chance.',
        less: (r, live, usual) => `${r}: far less than usual (${live} reports, usually ${usual})`,
        closed: (r, usual) => `${r}: closed. The beacons do not get through either (usually ${usual} reports)`,
        works: (band, r, live) => `${band} to ${r} works now (${live} reports). Go there.`,
        next: (band, r, at, storm) => `${band} to ${r} usually opens at about ${at}${storm ? ', if the storm lets it' : ''}.`,
        nothing: 'I know no path that works now and no opening in the next hours. Go to bed.',
        blind: {
            history: 'I cannot read my records, so I do not know which paths are missing.',
            stale: 'I get no fresh answer from the server, so I do not know which paths are missing.',
            feed: 'The report feed is late or broken, so I do not know which paths are missing.',
        },
        tooLittle: 'There are too few reports from your area at this hour. I do not know what is normal here, so I do not say that the bands are fine.',
        source: 'Magnetic index:',
        sign: { storm: 'Horst-Kevin warns: magnetic storm. Open his panel', no_show: 'Horst-Kevin says: it is probably not your radio. Open his panel' },
    },
    de: {
        locale: 'de-DE',
        region: (code) => REGIONS_DE[code] || code,
        titles: {
            no_show: 'Es liegt wohl nicht an deinem Funkgerät',
            storm: 'Magnetsturm. Schimpf noch nicht auf dein Funkgerät',
            uncertain: 'Da fehlt etwas',
            blind: 'Ich sehe gerade nichts',
            too_little: 'Zu ruhig bei dir für ein Urteil',
        },
        storm: (s, when) => `Magnetsturm: ${s.index} ${String(s.value).replace('.', ',')}, ${when}.`,
        stormWarns: 'Weite Wege auf den unteren Bändern können ausfallen, und zwar schnell.',
        stormContext: 'Der Sturm kann der Grund sein. Beweisen kann ich es nicht.',
        looksNormal: 'Bisher sehen die üblichen Wege aus deiner Gegend normal aus.',
        severalMissing: 'Wege, die sonst fast jeden Tag da sind, fehlen auf mehreren Bändern.',
        notCertain: 'Noch nicht sicher. So eine Lücke kann Zufall sein.',
        less: (r, live, usual) => `${r}: viel weniger als sonst (${live} Meldungen, sonst ${usual})`,
        closed: (r, usual) => `${r}: Band ist zu. Auch die Baken kommen nicht durch (sonst ${usual} Meldungen)`,
        works: (band, r, live) => `${band} nach ${r} geht jetzt (${live} Meldungen). Ab dahin.`,
        next: (band, r, at, storm) => `${band} nach ${r} öffnet meist gegen ${at}${storm ? ', falls der Sturm es zulässt' : ''}.`,
        nothing: 'Ich kenne keinen Weg, der jetzt geht, und keine Öffnung in den nächsten Stunden. Geh ins Bett.',
        blind: {
            history: 'Ich komme nicht an meine Aufzeichnungen. Welche Wege fehlen, weiß ich nicht.',
            stale: 'Der Server antwortet mir nicht. Welche Wege fehlen, weiß ich nicht.',
            feed: 'Die Meldungen kommen zu spät oder gar nicht. Welche Wege fehlen, weiß ich nicht.',
        },
        tooLittle: 'Aus deiner Gegend kommen um diese Zeit zu wenige Meldungen. Was hier normal ist, weiß ich nicht. Also sage ich auch nicht, dass alles gut ist.',
        source: 'Magnetindex:',
        sign: { storm: 'Horst-Kevin warnt: Magnetsturm. Öffne sein Fenster', no_show: 'Horst-Kevin sagt: Es liegt wohl nicht an deinem Funkgerät. Öffne sein Fenster' },
    },
};

/**
 * The answer as it still holds at `now`. A storm stays a fact until its end
 * time; statements about paths expire with the answer. Null without an answer.
 * @param {any} data /api/no_show response
 * @param {number} receivedAt ms
 * @param {number} now ms
 */
export function currentNoShow(data, receivedAt, now) {
    if (!data) return null;
    if (now - receivedAt <= NO_SHOW_STALE_MS) return data;
    const active = Boolean(data.storm?.active) && now < (data.storm.until || 0) * 1000;
    return {
        ...data,
        state: active ? 'storm' : 'blind',
        sign: active,
        not_your_radio: false,
        storm: active ? data.storm : { ...data.storm, active: false },
        paths: { status: 'blind', reason: 'stale', usual: 0, looks_normal: false, missing: [] },
        works_now: null,
        next_opening: null,
    };
}

/**
 * The panel section for one answer, or null when there is nothing to explain.
 * @returns {null | {title: string, lines: string[], missing: {band: string, regions: string[]}[], outro: string[], source: string, sourceName: string}}
 */
export function noShowSection(data, lang) {
    if (!data || data.state === 'clear' || !data.paths) return null;
    const t = TEXT[lang] || TEXT.en;
    if (!t.titles[data.state]) return null;
    const { storm, paths } = data;
    const active = Boolean(storm?.active);
    const lines = [];
    const outro = [];

    if (data.state === 'no_show') lines.push(t.severalMissing);
    if (active) {
        const day = new Date(storm.from * 1000).toLocaleDateString(t.locale, { day: 'numeric', month: 'short' });
        lines.push(t.storm(storm, `${day} ${clock(storm.from, t)}–${clock(storm.to, t)}`));
        lines.push(data.state === 'no_show' ? t.stormContext : t.stormWarns);
    }
    if (paths.status === 'blind') lines.push(t.blind[paths.reason] || t.blind.feed);
    if (paths.status === 'too_little') lines.push(t.tooLittle);
    if (paths.looks_normal) lines.push(t.looksNormal);

    const missing = (paths.missing || []).map((b) => ({
        band: b.band,
        regions: b.regions.map((r) => {
            const usual = Math.round(r.usual);
            return r.closed ? t.closed(t.region(r.region), usual) : t.less(t.region(r.region), r.live, usual);
        }),
    }));
    if (missing.length) {
        if (data.state !== 'no_show') outro.push(t.notCertain);
        const w = data.works_now;
        const n = data.next_opening;
        if (w) outro.push(t.works(w.band, t.region(w.region), w.live));
        else if (n) outro.push(t.next(n.band, t.region(n.region), clock(data.generated_at + n.starts_in_min * 60, t), active));
        else outro.push(t.nothing);
    }
    return { title: t.titles[data.state], lines, missing, outro, source: active ? t.source : '', sourceName: active ? storm.source || '' : '' };
}

/** Title and screen-reader label of the sign, '' without a sign. */
export function noShowSignLabel(data, lang) {
    if (!data?.sign) return '';
    return (TEXT[lang] || TEXT.en).sign[data.state] || '';
}

function clock(sec, t) {
    return new Date(sec * 1000).toLocaleTimeString(t.locale, { hour: '2-digit', minute: '2-digit' });
}
