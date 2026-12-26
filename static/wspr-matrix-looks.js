import { escapeHtml } from './ui-helpers.js';

// wspr-matrix-looks.js — the looks of the Propagation matrix
// (docs/ideation/2026-10-05-now-matrix-ten-more-ways.html, proposals 3, 6 and
// 7; they replaced the viridis / inferno heatmaps). Each one shows a cell
// against its normal for this hour instead of its raw count, in one ink
// (currentColor), no hue:
//
//   - dots:  "vs Normal" dot strip. One axis per band row from ×¼ to ×4; every
//            region is a labelled dot placed where it stands against its normal.
//   - day:   day strip. Each cell draws its path's usual day (the area normal
//            per 30-minute slot), a cursor at now and a dot for now.
//   - trend: sparkline. The last hour in five-minute bins against the normal.
//
// The comparison is PSKReporter reports from the operator's
// area against their own normal (backend expected / expected_spots /
// normal_day / trend, prop_intel_fromhere*.go); the dot size and the stroke
// weight carry all selected reports. wspr-matrix.js owns the table, the grid
// keyboard model and the tooltips; this module only draws.

export const LOOKS = [
    { key: 'dots', label: 'vs Normal', title: 'vs Normal: each region placed by its reports now against the normal for this hour' },
    { key: 'day', label: 'Day', title: 'Day strip: each path\'s usual day with a dot for now' },
    { key: 'trend', label: 'Trend', title: 'Sparkline: the last hour in 5-minute steps against the normal' },
];

// --- Heat overlay (Heat chip) ----------------------------------------------------
// Optional colour on top of every look: reports now (absolute, all selected
// sources) on a rainbow scale, so the busiest paths stand out at a glance
// while the marks keep showing each path against its normal. CET-R2
// (colorcet rainbow_bgyr_35-85_c72), 17 of its 256 samples: blue few, red many.
export const CET_R2 = [
    '#0034f5', '#0059c9', '#00739d', '#318476', '#3f944e', '#42a51b', '#6aaf12', '#91b919', '#b5c120',
    '#d5c927', '#f5cd2c', '#fdbb26', '#ffa51d', '#ff8e14', '#ff740a', '#ff5802', '#fd3000',
];
const CET_R2_RGB = CET_R2.map((h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16)));

// Colour at t in 0..1 (linear between the samples).
export function heatRgb(t) {
    const x = Math.max(0, Math.min(1, Number(t) || 0)) * (CET_R2_RGB.length - 1);
    const i = Math.min(CET_R2_RGB.length - 2, Math.floor(x));
    const f = x - i;
    return CET_R2_RGB[i].map((v, k) => Math.round(v + (CET_R2_RGB[i + 1][k] - v) * f));
}

// Position on the scale: log of the reports now against the busiest cell on
// screen, so one report is the blue end and the busiest path is red whatever
// the hour. 0 reports has no colour (-1).
export function heatT(n, max) {
    const v = Number(n) || 0;
    const m = Number(max) || 0;
    if (v <= 0 || m <= 0) return -1;
    if (m <= 1) return 1;
    return Math.max(0, Math.min(1, Math.log10(v) / Math.log10(m)));
}

// CSS colour for a cell's reports now, '' without reports or without heat.
export function heatCss(n, max) {
    const t = heatT(n, max);
    return t < 0 ? '' : `rgb(${heatRgb(t).join(', ')})`;
}

function fmtCount(n) {
    const v = Math.round(Number(n) || 0);
    if (v < 1000) return String(v);
    if (v < 10000) return `${(v / 1000).toFixed(1)}k`;
    return `${Math.round(v / 1000)}k`;
}

// Legend line for the overlay: the scale from one report to the busiest cell.
export function heatLegendHtml(max) {
    if (!(max > 0)) return '';
    return `<span class="wspr-heat-key"><span class="wspr-heat-bar" style="background: linear-gradient(90deg, ${CET_R2.join(', ')})" aria-hidden="true"></span>` +
        ` colour = reports now, 1 to ${fmtCount(max)} (log scale)</span>`;
}


// The log2 factor is clamped to two doublings either way (×¼ to ×4).
export const LF_MAX = 2;

// LF_PRIOR is the pseudo-count added to both sides of the ratio. A path that is
// normally near empty needs about three times the prior to look doubled, so a
// stray report or two on a quiet band stays near ×1: one report ≈ ×1.3, three
// ≈ ×2, nine ≈ ×4. Busy paths (tens of reports) are barely affected.
export const LF_PRIOR = 3;
const SLOT_SEC = 1800;

const clamp = (v, lo, hi) => Math.max(lo, Math.min(hi, v));

// Five volume steps over five decades of reports: 1–9, 10s, 100s, 1,000s,
// 10,000s (0 for none).
export function volumeStep(n) {
    const v = Number(n) || 0;
    if (v <= 0) return 0;
    if (v < 10) return 1;
    if (v < 100) return 2;
    if (v < 1000) return 3;
    if (v < 10000) return 4;
    return 5;
}

// cellModel: what every look needs from a v2 cell. lf is log2 of reports now
// against the normal, smoothed by LF_PRIOR reports on both sides so a path that
// is normally near empty does not swing to the edge on a few stray reports; null
// without a normal (PSKReporter not selected, or the area normal not loaded yet).
export function cellModel(cell) {
    const n = Number(cell?.spot_count) || 0;
    const hasNormal = cell?.expected != null && cell?.expected_spots != null &&
        Number.isFinite(Number(cell.expected)) && Number.isFinite(Number(cell.expected_spots));
    const e = hasNormal ? Number(cell.expected) : null;
    const es = hasNormal ? Number(cell.expected_spots) : null;
    const lf = hasNormal ? clamp(Math.log2((es + LF_PRIOR) / (e + LF_PRIOR)), -LF_MAX, LF_MAX) : null;
    const surge = cell?.atypical ? (((Number(cell.atypical.z_score) || 0) >= 4 || (cell.atypical_agreement ?? 0) >= 0.5) ? 2 : 1) : 0;
    return {
        n,
        e,
        es,
        lf,
        hasNormal,
        silent: Boolean(cell?.silent) || (n === 0 && hasNormal && e >= 1),
        cwOnly: Boolean(cell?.cw_open) && !cell?.ssb_open,
        surge,
        step: volumeStep(n),
    };
}

// Payload-level availability of the data each look needs.
export function payloadHas(data) {
    const cells = Array.isArray(data?.cells) ? data.cells : [];
    return {
        normal: cells.some((c) => c.expected != null),
        day: cells.some((c) => Array.isArray(c.normal_day) && c.normal_day.length === 48),
        trend: cells.some((c) => Array.isArray(c.trend) && c.trend.length > 0),
    };
}

// --- Dot strip ---------------------------------------------------------------------

// Horizontal position (percent of the strip) of a log2 factor.
export function stripX(lf) {
    return 3 + 94 * (clamp(lf, -LF_MAX, LF_MAX) + LF_MAX) / (2 * LF_MAX);
}

const STRIP_TICKS = [[-2, '×¼'], [-1, '×½'], [0, '×1'], [1, '×2'], [2, '×4']];

// Column header: the factor axis.
export function stripAxisHtml() {
    const ticks = STRIP_TICKS.map(([lf, t]) =>
        `<span class="wspr-strip-tick${lf === 0 ? ' is-centre' : ''}" style="left:${stripX(lf).toFixed(1)}%">${t}</span>`).join('');
    return `<div class="wspr-strip-ticks" aria-hidden="true">${ticks}</div>`;
}

// Dot diameter in px for a volume step.
export function stripDotSize(step) {
    return 6 + 1.6 * Math.max(1, step);
}

// --- Trails (experiment) -------------------------------------------------------
// Each dot gets a line back to where it stood TRAIL_MINUTES ago, so the change
// of the last minutes shows next to the level. The earlier position comes from
// the cell's trend (5-minute bins of the same reports expected_spots counts):
// the factor of the window then against the factor of the window now, both
// from the trend, moved onto the dot's own position. Using the trend for both
// ends keeps a mismatch between the trend and the window (the trend ends at
// the wall clock, the window at the feed head) from showing as a move.
export const TRAIL_MINUTES = 10;
// Moves under this many percent of the strip are not drawn (noise).
const TRAIL_MIN_DX = 1.5;

// The trail's start for a cell: the log2 factor TRAIL_MINUTES ago, on the
// dot's own scale, or null (no normal, silent, no or too short a trend).
// lagSec: payload feed_lag_seconds, so the bins the late feed has not filled
// yet are not read as a drop.
export function trailFactor(cell, m, { windowMinutes = 15, binMinutes = 5, lagSec = 0 } = {}) {
    if (!m?.hasNormal || m.silent || m.lf == null) return null;
    const trend = Array.isArray(cell?.trend) ? cell.trend.map((v) => Math.max(0, Number(v) || 0)) : null;
    const bm = Number(binMinutes) || 5;
    const w = Math.max(1, Math.round(windowMinutes / bm));
    const shift = Math.round(TRAIL_MINUTES / bm);
    const lagBins = Math.max(0, Math.round((Number(lagSec) || 0) / (bm * 60)));
    if (!trend) return null;
    const end = trend.length - lagBins;
    if (end - w - shift < 0) return null;
    const sum = (a, b) => trend.slice(a, b).reduce((s, v) => s + v, 0);
    const e = m.e * (w * bm) / windowMinutes;
    const lfOf = (n) => Math.log2((n + LF_PRIOR) / (e + LF_PRIOR));
    const delta = lfOf(sum(end - w, end)) - lfOf(sum(end - w - shift, end - shift));
    return clamp(m.lf - delta, -LF_MAX, LF_MAX);
}

// One band row of the strip. dots: [{ region, cell, attrs }] where attrs is the
// gridcell attribute string wspr-matrix.js builds (role, label, title,
// aria-selected, tabindex, data-band/region). Dots come out in x order so the
// arrow keys walk left to right. trail: options for trailFactor, or null for
// no trails.
export function stripRowHtml(dots, heatMax = 0, trail = null) {
    const placed = dots.map((d) => {
        const m = cellModel(d.cell);
        // Silent: far left. No normal: the centre, drawn as unknown.
        const lf = m.silent ? -LF_MAX : (m.lf ?? 0);
        const past = trail ? trailFactor(d.cell, m, trail) : null;
        return { ...d, m, x: stripX(lf), px: past == null ? null : stripX(past) };
    }).sort((a, b) => a.x - b.x || a.region.localeCompare(b.region));
    // One trail per dot, in dot order (layoutStripLabels gives each its dot's lane).
    const trails = trail ? placed.map(({ x, px }) => {
        if (px == null || Math.abs(x - px) < TRAIL_MIN_DX) return '<span class="wspr-strip-trail is-none"></span>';
        const dir = x > px ? 'is-up' : 'is-down';
        return `<span class="wspr-strip-trail ${dir}" style="left:${Math.min(x, px).toFixed(1)}%;width:${Math.abs(x - px).toFixed(1)}%" aria-hidden="true"></span>`;
    }).join('') : '';
    const grid = STRIP_TICKS.map(([lf]) =>
        `<span class="wspr-strip-line${lf === 0 ? ' is-centre' : ''}" style="left:${stripX(lf).toFixed(1)}%"></span>`).join('');
    const marks = placed.map(({ region, m, x, attrs }) => {
        const cls = ['wspr-matrix-cell', 'wspr-strip-dot'];
        if (m.silent) cls.push('is-silent');
        else if (!m.hasNormal) cls.push('is-unknown');
        else if (m.lf <= -0.5) cls.push('is-below');
        if (!m.silent && m.cwOnly) cls.push('is-cw');
        if (m.surge) cls.push(m.surge === 2 ? 'is-surge is-strong' : 'is-surge');
        const heat = m.silent ? '' : heatCss(m.n, heatMax);
        if (heat) cls.push('has-heat');
        const size = m.silent ? 7 : stripDotSize(m.step);
        return `<span class="${cls.join(' ')}" style="left:${x.toFixed(1)}%;--d:${size.toFixed(1)}px${heat ? `;--heat:${heat}` : ''}" data-col="${Math.round(x * 10)}" ${attrs}>` +
            `<span class="wspr-strip-label" aria-hidden="true">${escapeHtml(region)}</span></span>`;
    }).join('');
    return `<div class="wspr-strip">${grid}${trails}${marks}</div>`;
}

// Strip placement, from measured geometry (px, relative to the strip; items
// in x order: centre cx, radius r, label width w and height h, and for a dot
// with a trail the trail's ends tl and tr). Each dot with its trail takes a
// stretch of a lane; dots whose stretches would overlap (a dot on a dot, a
// trail through a dot or along another trail) step into a lane above or below
// the axis (a small beeswarm; the outer pair only when the inner three are
// taken). Each label takes the first free slot of: above its dot, below, to
// its right, to its left, further above, further below, avoiding every other
// label, dot and trail (its own trail too, so a side label goes to the side
// away from the trail) and the strip's ends, or is left out (slot -1; the
// region stays in the dot's name and tooltip). Returns per item the lane
// offset dy, the label's top relative to the dot's top edge and dx, the
// label's centre relative to the dot's centre.
export const STRIP_LANES = [0, -11, 11, -22, 22];

function overlaps(a, b, pad) {
    return a.l < b.r + pad && b.l < a.r + pad && a.t < b.b + pad && b.t < a.b + pad;
}

const hasTrail = (it) => Number.isFinite(it.tl) && Number.isFinite(it.tr) && it.tr > it.tl;

// The horizontal stretch a dot and its trail take in their lane.
function laneSpan(it) {
    const l = it.cx - it.r;
    const r = it.cx + it.r;
    return hasTrail(it) ? { l: Math.min(l, it.tl), r: Math.max(r, it.tr) } : { l, r };
}

// Overlap in px (with a 1px gap) between two stretches, 0 when apart.
function spanOverlap(a, b) {
    return Math.max(0, Math.min(a.r, b.r) - Math.max(a.l, b.l) + 1);
}

// Cost of putting it into lane k: the overlap of the stretches in that lane,
// plus any dot it would touch, in that lane or in a neighbouring one (lanes
// are closer than two big dots are wide). A dot on a dot is far worse than a
// trail under a dot or along a trail.
function laneCost(placed, k, it, span) {
    const dot = { l: it.cx - it.r, r: it.cx + it.r };
    return placed.reduce((s, o) => {
        if (o.lane === k) s += spanOverlap(o.span, span);
        if (Math.abs(STRIP_LANES[o.lane] - STRIP_LANES[k]) < o.r + it.r + 1) s += 100 * spanOverlap(o.dot, dot);
        return s;
    }, 0);
}

export function placeStrip(items, height, width = Infinity) {
    const placed = [];
    const out = items.map((it) => {
        const span = laneSpan(it);
        const cost = STRIP_LANES.map((_, k) => laneCost(placed, k, it, span));
        let li = cost.findIndex((c) => c === 0);
        // No free lane: the one with the least overlap.
        if (li < 0) li = cost.indexOf(Math.min(...cost));
        placed.push({ lane: li, span, r: it.r, dot: { l: it.cx - it.r, r: it.cx + it.r } });
        return { dy: STRIP_LANES[li], slot: -1, top: 0, dx: 0 };
    });
    const dots = items.map((it, i) => {
        const cy = height / 2 + out[i].dy;
        return { l: it.cx - it.r, r: it.cx + it.r, t: cy - it.r, b: cy + it.r };
    });
    // Trails as obstacles for the labels: the line (1px, padded to 4px).
    const trails = items.flatMap((it, i) => {
        if (!hasTrail(it)) return [];
        const cy = height / 2 + out[i].dy;
        return [{ l: it.tl, r: it.tr, t: cy - 2, b: cy + 2 }];
    });
    const labels = [];
    items.forEach((it, i) => {
        const d = dots[i];
        const cy = (d.t + d.b) / 2;
        const side = it.r + 3 + it.w / 2;
        const slots = [
            { t: d.t - 1 - it.h, dx: 0 },
            { t: d.b + 1, dx: 0 },
            { t: cy - it.h / 2, dx: side },
            { t: cy - it.h / 2, dx: -side },
            { t: d.t - 2 - 2 * it.h, dx: 0 },
            { t: d.b + 2 + it.h, dx: 0 },
        ];
        for (let k = 0; k < slots.length; k++) {
            const c = it.cx + slots[k].dx;
            const rect = { l: c - it.w / 2, r: c + it.w / 2, t: slots[k].t, b: slots[k].t + it.h };
            if (rect.t < -8 || rect.b > height + 8) continue;
            if (rect.l < -2 || rect.r > width + 2) continue;
            if (labels.some((b) => overlaps(b, rect, 1))) continue;
            if (dots.some((o, j) => j !== i && overlaps(o, rect, 1))) continue;
            if (trails.some((o) => overlaps(o, rect, 0))) continue;
            labels.push(rect);
            out[i].slot = k;
            out[i].top = rect.t - d.t;
            out[i].dx = slots[k].dx;
            break;
        }
    });
    return out;
}

// Measure the live strips and apply placeStrip (reads first, then writes).
export function layoutStripLabels(root) {
    for (const strip of root.querySelectorAll('.wspr-strip')) {
        const dotEls = Array.from(strip.querySelectorAll('.wspr-strip-dot'));
        const trailEls = strip.querySelectorAll('.wspr-strip-trail');
        for (const el of [...dotEls, ...trailEls]) el.style.setProperty('--dy', '0px');
        // A label hidden by the last layout measures 0x0 and would fit anywhere:
        // show them all again before measuring.
        for (const el of strip.querySelectorAll('.wspr-strip-label.is-hidden')) el.classList.remove('is-hidden');
        const box = strip.getBoundingClientRect();
        if (box.width === 0) continue;
        const items = dotEls.map((el, i) => {
            const r = el.getBoundingClientRect();
            const label = el.querySelector('.wspr-strip-label');
            const it = { cx: r.left - box.left + r.width / 2, r: r.width / 2, w: label ? label.getBoundingClientRect().width || label.offsetWidth : 0, h: label?.offsetHeight || 0 };
            const t = trailEls[i]?.getBoundingClientRect();
            if (t && t.width > 0) {
                it.tl = t.left - box.left;
                it.tr = t.right - box.left;
            }
            return it;
        });
        const placed = placeStrip(items, box.height, box.width);
        dotEls.forEach((el, i) => {
            el.style.setProperty('--dy', `${placed[i].dy}px`);
            trailEls[i]?.style.setProperty('--dy', `${placed[i].dy}px`);
            const label = el.querySelector('.wspr-strip-label');
            if (!label) return;
            label.classList.toggle('is-hidden', placed[i].slot < 0);
            label.style.top = `${placed[i].top.toFixed(1)}px`;
            label.style.bottom = 'auto';
            label.style.left = placed[i].dx ? `calc(50% + ${placed[i].dx.toFixed(1)}px)` : '';
        });
    }
}

// --- Day strip ----------------------------------------------------------------------

const SVG_W = 40;
const SVG_H = 34;

// The SVG sits absolutely in a fixed-height box, so it never widens its
// column: it scales into whatever width the table gives the cell.
function svgOpen(label) {
    return `<span class="wspr-look-box"><svg class="wspr-look-svg" viewBox="0 0 ${SVG_W} ${SVG_H}" role="img" aria-label="${escapeHtml(label)}">`;
}

const SVG_CLOSE = '</svg></span>';

function dotMark(x, y, m, r = 2.6) {
    let s = m.cwOnly
        ? `<circle cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r="${r}" fill="none" stroke="currentColor" stroke-width="1.3"/>`
        : `<circle cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r="${r}" fill="currentColor"/>`;
    if (m.surge) {
        s += `<circle cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r="${(r + 2.4).toFixed(1)}" fill="none" stroke="currentColor" stroke-width="${m.surge === 2 ? 1.6 : 1}"/>`;
    }
    return s;
}

// Seconds since 00:00 UTC.
function secondsOfDay(unixSec) {
    return ((Math.floor(unixSec) % 86400) + 86400) % 86400;
}

// Day strip cell: the usual day (normal_day scaled to the request window) as
// a silhouette on a square-root scale, a dashed cursor at now, a dot for the
// reports now. Silent: a dashed ring on the baseline under the cursor.
export function dayStripSvg(cell, nowSec, minutes, label) {
    const m = cellModel(cell);
    const top = 3;
    const base = SVG_H - 3;
    const curve = Array.isArray(cell?.normal_day) && cell.normal_day.length === 48
        ? cell.normal_day.map((v) => Math.max(0, Number(v) || 0) * (minutes / 30))
        : null;
    const now = m.es ?? 0;
    const max = Math.max(1, now, ...(curve || [0]));
    const yOf = (v) => base - (base - top) * Math.sqrt(Math.max(0, v) / max);
    const xOf = (frac) => 1 + (SVG_W - 2) * frac;
    let s = svgOpen(label);
    if (curve) {
        const pts = curve.map((v, i) => `${xOf((i + 0.5) / 48).toFixed(1)} ${yOf(v).toFixed(1)}`);
        s += `<path d="M${xOf(0).toFixed(1)} ${base} L${pts.join(' L')} L${xOf(1).toFixed(1)} ${base}Z" fill="currentColor" fill-opacity="0.16"/>`;
        s += `<path d="M${pts.join(' L')}" fill="none" stroke="currentColor" stroke-opacity="0.5" stroke-width="0.8"/>`;
    }
    s += `<line x1="1" x2="${SVG_W - 1}" y1="${base}" y2="${base}" stroke="currentColor" stroke-opacity="0.3" stroke-width="0.8"/>`;
    const xn = xOf(secondsOfDay(nowSec) / 86400);
    s += `<line x1="${xn.toFixed(1)}" x2="${xn.toFixed(1)}" y1="1" y2="${base + 1}" stroke="currentColor" stroke-opacity="0.55" stroke-width="0.8" stroke-dasharray="1.5 1.5"/>`;
    if (m.silent) {
        s += `<circle cx="${xn.toFixed(1)}" cy="${(base - 2.6).toFixed(1)}" r="2.4" fill="none" stroke="currentColor" stroke-opacity="0.7" stroke-dasharray="1.4 1.2"/>`;
    } else if (m.hasNormal) {
        s += dotMark(xn, yOf(now), m);
    }
    return `${s}${SVG_CLOSE}`;
}

// --- Sparkline ------------------------------------------------------------------------

// Normal per trend bin: the day curve's slot at each bin's middle (scaled to
// the bin width), else the window normal spread evenly; null without either.
export function trendNormals(cell, nowSec, binMinutes, bins, minutes) {
    const binSec = binMinutes * 60;
    if (Array.isArray(cell?.normal_day) && cell.normal_day.length === 48) {
        const out = [];
        for (let i = 0; i < bins; i++) {
            const mid = nowSec - (bins - i - 0.5) * binSec;
            const slot = Math.floor(secondsOfDay(mid) / SLOT_SEC) % 48;
            out.push((Number(cell.normal_day[slot]) || 0) * (binMinutes / 30));
        }
        return out;
    }
    if (cell?.expected != null && Number.isFinite(Number(cell.expected)) && minutes > 0) {
        return new Array(bins).fill(Number(cell.expected) * (binMinutes / minutes));
    }
    return null;
}

// Sparkline cell: reports per bin over the last hour (stroke weight follows
// the volume), the normal as a dashed line, an end dot. Dotted line: CW only.
export function sparklineSvg(cell, nowSec, minutes, binMinutes, label) {
    const m = cellModel(cell);
    const series = Array.isArray(cell?.trend) ? cell.trend.map((v) => Math.max(0, Number(v) || 0)) : null;
    const bins = series?.length || 12;
    const normals = trendNormals(cell, nowSec, binMinutes || 5, bins, minutes);
    const top = 4;
    const base = SVG_H - 4;
    const max = Math.max(1, ...(series || [0]), ...(normals || [0])) * 1.1;
    const yOf = (v) => base - (base - top) * (v / max);
    const xOf = (i) => 2 + (SVG_W - 4) * (bins === 1 ? 1 : i / (bins - 1));
    let s = svgOpen(label);
    s += `<line x1="1" x2="${SVG_W - 1}" y1="${base}" y2="${base}" stroke="currentColor" stroke-opacity="0.18" stroke-width="0.8"/>`;
    if (normals) {
        s += `<path d="M${normals.map((v, i) => `${xOf(i).toFixed(1)} ${yOf(v).toFixed(1)}`).join(' L')}" fill="none" stroke="currentColor" stroke-opacity="0.55" stroke-width="0.9" stroke-dasharray="2 1.6"/>`;
    }
    if (series) {
        const w = (0.9 + 0.3 * Math.max(1, m.step)).toFixed(1);
        s += `<path d="M${series.map((v, i) => `${xOf(i).toFixed(1)} ${yOf(v).toFixed(1)}`).join(' L')}" fill="none" stroke="currentColor" stroke-width="${w}" stroke-linejoin="round" stroke-linecap="round"${m.cwOnly ? ' stroke-dasharray="2.2 1.6"' : ''}/>`;
        s += dotMark(xOf(bins - 1), yOf(series[bins - 1]), { ...m, cwOnly: false }, 1.9);
    }
    return `${s}${SVG_CLOSE}`;
}

// --- Reasons of empty cells ------------------------------------------------------------
// Why a cell has no reports (backend cell_reasons.go). Quieter than the marks:
// in the Day and Trend looks a small glyph, in the dot strip a text line.

export const REASON_WORDS = { closed: 'closed', nobody: 'nobody there' };

const REASON_GLYPHS = {
    closed: '<path d="M3 3 L11 11 M11 3 L3 11"/>',
    nobody: '<path d="M2 7 L12 7"/>',
};

function reasonGlyph(reason, className = '') {
    return `<svg class="${className}" width="14" height="14" viewBox="0 0 14 14" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">${REASON_GLYPHS[reason]}</svg>`;
}

// Day / Trend cell content. The glyph has one size, also in a wide column.
export function reasonSvg(reason) {
    return `<span class="wspr-reason-box">${reasonGlyph(reason)}</span>`;
}

// Text line under a band's strip: "closed: JA OC  nobody there: CAR".
// reasons: [{ region, reason, attrs }] in column order, attrs as in stripRowHtml.
// The codes continue the row to the right of the dots for the arrow keys.
const REASON_COL = 10_000;

export function reasonLineHtml(reasons) {
    const groups = Object.entries(REASON_WORDS).map(([reason, word]) => {
        const codes = reasons.filter((r) => r.reason === reason);
        if (!codes.length) return '';
        return `<span class="wspr-reason-group"><span aria-hidden="true">${word}:</span> ${codes.map((r) =>
            `<span class="wspr-reason-cell" data-col="${REASON_COL + reasons.indexOf(r)}" ${r.attrs}>${escapeHtml(r.region)}</span>`).join(' ')}</span>`;
    }).filter(Boolean);
    return groups.length ? `<div class="wspr-reason-line">${groups.join(' ')}</div>` : '';
}

// --- Legend -----------------------------------------------------------------------------

function keySvg(w, h, body) {
    return `<svg class="wspr-look-key" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}" aria-hidden="true">${body}</svg>`;
}

function reasonLegendHtml(style) {
    const key = (reason) => (style === 'dots' ? '' : `${reasonGlyph(reason, 'wspr-look-key')} `);
    return `<div class="wspr-reason-legend">${key('closed')}closed = stations are active at both ends, but no digital or CW report connects them. This says nothing about SSB. ` +
        `${key('nobody')}nobody there = no stations heard there now.</div>`;
}

// Legend line for a look, with a note when its data is missing and the
// overlay's scale when the Heat chip is on (heatMax > 0).
export function lookLegendHtml(style, has, pskrSelected, heatMax = 0) {
    let note = '';
    if (!pskrSelected) note = 'Select PSKR to compare with the normal.';
    else if (!has.normal) note = 'The normal for your area is loading.';
    else if (style === 'day' && !has.day) note = 'The usual day for your area is loading.';
    let text = '';
    if (style === 'dots') {
        const key = keySvg(70, 14, '<line x1="35" x2="35" y1="0" y2="14" stroke="currentColor" stroke-opacity=".5"/>' +
            '<circle cx="12" cy="7" r="3" fill="currentColor" fill-opacity=".5"/><circle cx="35" cy="7" r="3.5" fill="currentColor"/><circle cx="58" cy="7" r="5" fill="currentColor"/>');
        text = `${key} position = PSKReporter reports now against the normal for this hour (×½ halves, ×2 doubles), size = all reports, ` +
            'hollow = CW only, ring = surge, dashed = usually open, silent now; ' +
            `line = where the dot was ${TRAIL_MINUTES} minutes ago (tick at that end)`;
    } else if (style === 'day') {
        const key = keySvg(44, 16, '<path d="M1 15 L8 14 L15 9 L22 3 L29 4 L36 10 L43 14 L43 15Z" fill="currentColor" fill-opacity=".16"/>' +
            '<line x1="31" x2="31" y1="0" y2="16" stroke="currentColor" stroke-opacity=".55" stroke-dasharray="1.5 1.5"/><circle cx="31" cy="3" r="2.4" fill="currentColor"/>');
        text = `${key} shaded = this path's usual day, 00 to 24 UTC; dashed = now; dot = PSKReporter reports now, above the curve is busier than usual; ` +
            'hollow = CW only, ring = surge, dashed ring = usually open, silent now';
    } else if (style === 'trend') {
        const key = keySvg(44, 16, '<path d="M2 9 L42 9" stroke="currentColor" stroke-opacity=".55" stroke-dasharray="2 1.6"/>' +
            '<path d="M2 14 L12 13 L22 11 L32 7 L42 3" fill="none" stroke="currentColor" stroke-width="1.5"/><circle cx="42" cy="3" r="1.9" fill="currentColor"/>');
        text = `${key} line = PSKReporter reports per 5 minutes over the last hour; dashed = normal; heavier line = more reports; dotted = CW only, ring = surge`;
    }
    const heat = heatLegendHtml(heatMax);
    return `<div class="wspr-matrix-legend wspr-look-legend small text-muted">${note ? `<span class="wspr-look-note">${escapeHtml(note)}</span> ` : ''}${text}${heat ? `; ${heat}` : ''}${reasonLegendHtml(style)}</div>`;
}
