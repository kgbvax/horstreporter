// The line at the top of Horst-Kevin's panel: the most notable fact on the
// bands now, and why he did not say it aloud.
//
// pickBandLine chooses, bandLineText puts it into his words. Pure, no DOM.
// "Usual" is always the Almanac's word, a level always the server's: a band
// without live reports is missing from the answer and gets no statement.

import { regionPhrases } from './no-show.js';

// Same limit as noShowMaxLagSec on the server.
const MAX_FEED_LAG_S = 600;
// The station_ levels compare the reports per station. They are not a statement
// about how busy a band is, so they have their own words.
const STATION_LEVELS = { above: 'station_above', normal: 'station_normal', below: 'station_below', weak: 'weak' };
const STATION_BAD = ['weak', 'station_below'];
const COMPARED = ['above', 'normal', 'below', ...Object.values(STATION_LEVELS)];
// What hides an opening he follows, the most telling reason first.
const FOLLOWED = ['cap', 'cooldown', 'min_gap', 'confirming', 'said', 'answered'];
const MAX_REGIONS = 3;
// Facts that name a band on which something is going on.
export const GOOD_NEWS = ['opening', 'open', 'rising', 'dx_surge', 'above', 'station_above'];

const TEXT = {
    en: {
        locale: 'en-GB',
        list: (a) => (a.length > 1 ? `${a.slice(0, -1).join(', ')} and ${a[a.length - 1]}` : a[0]),
        reaches: (list) => `At this hour it usually reaches ${list}. `,
        fact: {
            no_qth: 'I do not know where you are.',
            looking: 'I am looking.',
            no_answer: 'I cannot see the bands right now.',
            feed: 'I cannot see the bands right now.',
            bands_off: 'You switched off all my bands.',
            opening: (b) => `${b} is opening.`,
            open: (b) => `${b} is open.`,
            rising: (b) => `${b} is picking up.`,
            dx_surge: (b) => `${b} reaches further than usual.`,
            above: (b) => `${b} is busier than usual.`,
            below: (b) => `${b} is quieter than usual.`,
            normal: (b) => `${b} is as usual.`,
            station_above: (b) => `Stations on ${b} get out better than usual.`,
            station_below: (b) => `Stations on ${b} get out worse than usual.`,
            station_normal: (b) => `Stations on ${b} get out as usual.`,
            weak: (b) => `${b} is weak. Hardly anybody around you is heard there.`,
            closed_hour: 'Usually none of your bands is open at this hour.',
            nothing: 'Nothing worth shouting about on your bands.',
            too_few: 'Too few reports around you to compare.',
        },
        reason: {
            no_qth: 'Enter a locator or a callsign.',
            looking: 'Give me a moment.',
            no_answer: 'The server does not answer me.',
            feed: 'The report feed is late or broken.',
            bands_off: 'So I keep my mouth shut.',
            bad_news: 'Bad news stays in here. I do not shout it.',
            answered: 'You already went there, so I say no more.',
            said: 'I said that already.',
            confirming: 'I want to see it again before I shout.',
            cooldown: (at) => `I called it a short time ago. I stay quiet about it until ${at}.`,
            cap: 'I used up my calls for today.',
            min_gap: (at) => `I only just spoke. The next one can come at ${at}.`,
            usual: 'That is not news, that is Tuesday.',
            no_opening: 'I do not see a clear opening yet.',
            quieter: 'Fewer reports can also mean fewer operators. I do not shout a guess.',
            nothing_new: 'Nothing new, so I keep quiet.',
            quiet: 'So I keep quiet.',
            no_guess: 'I do not guess.',
        },
    },
    de: {
        locale: 'de-DE',
        list: (a) => (a.length > 1 ? `${a.slice(0, -1).join(', ')} und ${a[a.length - 1]}` : a[0]),
        reaches: (list) => `Um diese Zeit geht es da meist ${list}. `,
        fact: {
            no_qth: 'Ich weiß nicht, wo du bist.',
            looking: 'Ich schau gerade nach.',
            no_answer: 'Ich sehe die Bänder gerade nicht.',
            feed: 'Ich sehe die Bänder gerade nicht.',
            bands_off: 'Du hast alle meine Bänder ausgeschaltet.',
            opening: (b) => `${b} geht gerade auf.`,
            open: (b) => `${b} ist offen.`,
            rising: (b) => `Auf ${b} wird es lebhafter.`,
            dx_surge: (b) => `${b} reicht weiter als sonst.`,
            above: (b) => `Auf ${b} ist mehr los als sonst.`,
            below: (b) => `Auf ${b} ist weniger los als sonst.`,
            normal: (b) => `Auf ${b} ist alles wie immer.`,
            station_above: (b) => `Auf ${b} kommen die Stationen besser raus als sonst.`,
            station_below: (b) => `Auf ${b} kommen die Stationen schlechter raus als sonst.`,
            station_normal: (b) => `Auf ${b} kommen die Stationen raus wie immer.`,
            weak: (b) => `${b} ist schwach. Aus deiner Gegend wird dort kaum jemand gehört.`,
            closed_hour: 'Um diese Zeit ist meist keins deiner Bänder offen.',
            nothing: 'Auf deinen Bändern ist nichts, wofür ich brüllen würde.',
            too_few: 'Aus deiner Gegend kommen zu wenige Meldungen für einen Vergleich.',
        },
        reason: {
            no_qth: 'Gib einen Locator oder ein Rufzeichen ein.',
            looking: 'Moment noch.',
            no_answer: 'Der Server antwortet mir nicht.',
            feed: 'Die Meldungen kommen zu spät oder gar nicht.',
            bands_off: 'Also halte ich die Klappe.',
            bad_news: 'Schlechte Nachrichten bleiben hier drin. Die brülle ich nicht heraus.',
            answered: 'Da warst du schon, also sage ich nichts mehr.',
            said: 'Das habe ich schon gesagt.',
            confirming: 'Ich will es noch mal sehen, bevor ich brülle.',
            cooldown: (at) => `Das habe ich vor Kurzem angesagt. Bis ${at} sage ich dazu nichts mehr.`,
            cap: 'Meine Ansagen für heute sind aufgebraucht.',
            min_gap: (at) => `Ich habe gerade erst geredet. Um ${at} darf ich wieder.`,
            usual: 'Das ist keine Nachricht, das ist Dienstag.',
            no_opening: 'Eine klare Öffnung sehe ich noch nicht.',
            quieter: 'Weniger Meldungen können auch weniger Funker heißen. Ich brülle keine Vermutung heraus.',
            nothing_new: 'Nichts Neues, also bin ich still.',
            quiet: 'Also bin ich still.',
            no_guess: 'Ich rate nicht.',
        },
    },
};

/**
 * The level of each band in a /api/hot_bands answer, in the meaning that the
 * server gives it. A band with the meaning per_station has the word of its
 * station_bands entry, any other band its activity_level.
 *
 * @param {any} data
 * @returns {Record<string, string>}
 */
export function bandLevels(data) {
    const name = (b) => String(b || '').trim().toLowerCase();
    const list = (v) => (Array.isArray(v) ? v : []);
    const levels = Object.fromEntries(list(data?.holding).map((h) => [name(h?.band), h?.activity_level || '']));
    for (const s of list(data?.station_bands)) {
        if (s?.meaning !== 'per_station') continue;
        const band = name(s.band);
        // Without a live report there is nothing to say, except that it is weak.
        if (band in levels || s.level === 'weak') levels[band] = STATION_LEVELS[s.level] || '';
    }
    return levels;
}

/**
 * Which fact wins, and why he keeps it to himself.
 *
 * @param {{
 *   status?: ''|'no_qth'|'looking'|'no_answer',
 *   bands: string[],                      bands he comments on that are switched on
 *   levels?: Record<string, string>,      from bandLevels; absent = no live reports
 *   usual?: Record<string, string[]|null>, usual regions now; null = the Almanac does not know
 *   why?: Record<string, {code: string, until?: number, kind?: string}>,
 *   said?: string[],                      bands he called in the last minutes that did not fade since
 *   noShow?: any,                         the /api/no_show answer that holds now
 *   prevBand?: string,                    band of the last line, kept while it still wins
 * }} input
 * @returns {{fact: string, reason: string, band: string, regions: string[], until: number}}
 */
export function pickBandLine({ status = '', bands, levels = {}, usual = {}, why = {}, said = [], noShow = null, prevBand = '' }) {
    const line = (fact, reason, band = '', extra = {}) => ({ fact, reason, band, regions: [], until: 0, ...extra });
    const paths = noShow?.paths;
    if (status) return line(status, status);
    const fresh = Boolean(paths) && paths.reason !== 'stale';
    // For a callsign without a square the server names that reason first, so the lag counts too.
    if (['feed_late', 'feed_low'].includes(paths?.reason) || (fresh && noShow.feed_lag_seconds > MAX_FEED_LAG_S)) return line('feed', 'feed');

    const badNews = line('', 'bad_news');
    const signState = ['storm', 'no_show'].includes(noShow?.state) || (noShow?.state === 'recovery' && noShow.sign) || Boolean(noShow?.gap_until);
    if (!bands.length) return signState ? badNews : line('bands_off', 'bands_off');

    const regionsOf = (b) => usual[b] || [];
    const best = (list) => (list.includes(prevBand) ? prevBand : [...list].sort((a, b) => regionsOf(b).length - regionsOf(a).length || parseFloat(a) - parseFloat(b))[0]);

    // The missing-paths section already speaks about these bands.
    const listed = new Set((paths?.missing || []).map((m) => m.band));
    const free = bands.filter((b) => !listed.has(b));

    // Under a storm or no-show section an opening is the way out, so it may name any band.
    const followable = signState ? bands : free;
    const codeOf = (b) => (said.includes(b) && FOLLOWED.includes(why[b]?.code) && why[b].code !== 'answered' ? 'said' : why[b]?.code);
    for (const code of FOLLOWED) {
        const b = best(followable.filter((x) => codeOf(x) === code));
        if (b) return line(code === 'said' || code === 'answered' ? 'open' : 'opening', code, b, { until: (code !== 'said' && why[b].until) || 0 });
    }
    if (signState) return badNews;

    // What he called was an opening, so only good news can be "said already".
    const about = (list, fact, reason) => {
        const b = best(list);
        return b ? line(fact(b), said.includes(b) && GOOD_NEWS.includes(fact(b)) ? 'said' : reason(b), b, { regions: regionsOf(b).slice(0, MAX_REGIONS) }) : null;
    };
    const isUsual = (b) => regionsOf(b).length > 0;
    const at = (level) => free.filter((b) => levels[b] === level);

    // A band can have more reports while its stations get out worse.
    const news = about(free.filter((b) => why[b]?.code === 'usual' && !STATION_BAD.includes(levels[b])), (b) => (why[b].kind === 'dx_surge' ? 'dx_surge' : 'rising'), () => 'usual')
        || about([...at('above'), ...at('station_above')], (b) => levels[b], (b) => (isUsual(b) ? 'usual' : 'no_opening'))
        // The server gives these only while the feed is complete.
        || about(at('weak'), () => 'weak', () => 'bad_news')
        || about(at('station_below'), () => 'station_below', () => 'bad_news')
        // Quiet is a statement only when the server judged the feed as good.
        || (fresh && paths.reason !== 'no_square' ? about(at('below').filter(isUsual), () => 'below', () => 'quieter') : null);
    if (news) return news;
    // Something is missing or can be weak after a storm, so "nothing new" would contradict the section.
    if (listed.size || noShow?.state === 'recovery') return badNews;
    const normal = about([...at('normal'), ...at('station_normal')].filter(isUsual), (b) => levels[b], () => 'nothing_new');
    if (normal) return normal;
    if (bands.some((b) => COMPARED.includes(levels[b]))) return line('nothing', 'quiet');
    if (bands.every((b) => Array.isArray(usual[b]) && !usual[b].length)) return line('closed_hour', 'quiet');
    return line('too_few', 'no_guess');
}

/** The line in his words. `fact` is '' when the section above it is the fact. */
export function bandLineText(line, lang) {
    const t = TEXT[lang] || TEXT.en;
    const say = (entry, arg) => (typeof entry === 'function' ? entry(arg) : entry || '');
    const clock = new Date(line.until).toLocaleTimeString(t.locale, { hour: '2-digit', minute: '2-digit' });
    const reaches = line.regions.length ? t.reaches(t.list(regionPhrases(line.regions, lang))) : '';
    return { fact: say(t.fact[line.fact], line.band), reason: reaches + say(t.reason[line.reason], clock) };
}
