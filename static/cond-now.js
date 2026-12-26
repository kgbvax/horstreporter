import { setRowExtras, refreshMatrix } from './wspr-matrix.js';
import { getBandRow, getBandNormalRate, subscribeBandRows, drawBandMiniPlot, getLiveArea, getFeedLag, hasStationBands } from './band-lab.js';
import { feedLagSummary } from './feed-lag.js';
import { areaSummary } from './live-area.js';
import { bandDetail, bandHeaderTexts } from './band-word.js';
import { escapeHtml } from './ui-helpers.js';

// cond-now.js — the "Now" view of the Conditions dock. One table row per
// enabled band: the band with its verdict and reports count · factor stacked in the
// row header, the mini distance-vs-SNR plot and the Propagation matrix cells.
// The matrix table is owned by wspr-matrix.js; this module adds the header
// lines, the row details and the plot column through its row-extras hook and
// takes the numbers from band-lab.js (dx_conditions + live spots) and the
// texts from band-word.js.

// Bands the rail can show; matches the band rail in index.html.
const RAIL_BANDS = ['160m', '80m', '60m', '40m', '30m', '20m', '17m', '15m', '12m', '10m', '6m', '4m', '2m'];

const COLUMNS = [
    { label: 'Distance / SNR', className: 'cond-col-plot' },
];

function drawPlots(body = document.getElementById('wspr-matrix-body')) {
    if (!body) return;
    for (const canvas of body.querySelectorAll('canvas.cond-mini')) {
        drawBandMiniPlot(canvas, canvas.getAttribute('data-band'));
    }
}

const extras = {
    columns: COLUMNS,
    // Antarctica and Hawaii add mostly empty columns; the Now table leaves
    // them out.
    hiddenRegions: ['AN', 'KH6'],
    // Band \n verdict \n crowd note \n count · factor (or the factor alone),
    // stacked in the row header so the table stays narrow. Empty lines are left
    // out; the exact numbers are in the tooltip and in the row details.
    rowHeader(band) {
        const { verdict, note, pair, title } = bandHeaderTexts(getBandRow(band));
        return (verdict ? `<span class="cond-band-verdict">${escapeHtml(verdict)}</span>` : '') +
            (note ? `<span class="cond-band-note">${escapeHtml(note)}</span>` : '') +
            (pair ? `<span class="cond-band-pair" title="${escapeHtml(title)}">${escapeHtml(pair)}</span>` : '');
    },
    // What the band button opens below the table.
    detail(band) {
        return bandDetail(getBandRow(band), band);
    },
    cells(band) {
        return `<td class="cond-cell-plot"><canvas class="cond-mini" data-band="${band}" width="96" height="44" aria-hidden="true"></canvas></td>`;
    },
    // Changes when the text cells would; the plots redraw without a rebuild.
    key(bands) {
        return bands.map((b) => {
            const { verdict, note, pair, title } = bandHeaderTexts(getBandRow(b));
            return `${b}:${verdict}:${pair}:${title}${note ? `:${note}` : ''}`;
        }).join('|');
    },
    after: drawPlots,
};

let unsubscribe = null;

// The one-line note above the table when the area was widened around a sparse
// home square. Hidden otherwise.
function renderAreaLine() {
    const el = document.getElementById('cond-area');
    if (!el) return;
    const text = areaSummary(getLiveArea());
    el.textContent = text;
    el.hidden = !text;
}

// The note above the table while the PSKReporter feed runs late. Hidden
// otherwise.
function renderFeedLagLine() {
    const el = document.getElementById('cond-feed-lag');
    if (!el) return;
    const lag = getFeedLag();
    const text = feedLagSummary(lag, lag?.minutes);
    el.textContent = text;
    el.hidden = !text;
}

// The legend explains the word from the reports per station only while the
// server sends it.
function renderStationLegend() {
    const el = document.getElementById('cond-station-legend');
    if (el) el.hidden = !hasStationBands();
    const range = document.getElementById('band-lab-time-range');
    if (range) range.title = hasStationBands() ? 'Time range for the plot and for labels that compare all reports' : 'Time range for activity, verdict and plot';
}

// onRailChange: called when a band's normal rate (the rail sparkline's dashed
// line) changed, so the rail can redraw.
export function initCondNow({ onRailChange } = {}) {
    setRowExtras(extras);
    unsubscribe?.();
    const railKeyNow = () => RAIL_BANDS.map((b) => getBandNormalRate(b) ?? '').join('|');
    let railKey = railKeyNow();
    renderAreaLine();
    renderFeedLagLine();
    renderStationLegend();
    unsubscribe = subscribeBandRows(() => {
        renderAreaLine();
        renderFeedLagLine();
        renderStationLegend();
        // A rebuilt table has already drawn its plots (extras.after).
        if (!refreshMatrix()) drawPlots();
        const key = railKeyNow();
        if (key !== railKey) {
            railKey = key;
            onRailChange?.();
        }
    });
}

export const __test = { extras, COLUMNS };
