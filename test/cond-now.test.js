import { describe, expect, it, vi } from 'vitest';

// cond-now.js wires wspr-matrix.js and band-lab.js; only the extras
// contract is exercised here. The texts have their tests in band-word.test.js.
vi.mock('../static/wspr-matrix.js', () => ({ setRowExtras: vi.fn(), refreshMatrix: vi.fn() }));
vi.mock('../static/band-lab.js', () => ({
    getBandRow: vi.fn(() => null),
    getBandNormalRate: vi.fn(() => null),
    subscribeBandRows: vi.fn(() => () => {}),
    drawBandMiniPlot: vi.fn(),
    getLiveArea: vi.fn(() => null),
    hasStationBands: vi.fn(() => false),
}));

import { initCondNow, __test } from '../static/cond-now.js';
import { setRowExtras, refreshMatrix } from '../static/wspr-matrix.js';
import { getBandRow, getBandNormalRate, subscribeBandRows, drawBandMiniPlot, getLiveArea, hasStationBands } from '../static/band-lab.js';
import { parseAreaPayload } from '../static/live-area.js';

const row = (metrics, dxReady = true) => ({ band: '20m', metrics, dxReady, reports: 5, minutes: 60 });

describe('row extras', () => {
    it('stacks verdict and pair under the band name, and adds the plot cell', () => {
        getBandRow.mockReturnValueOnce(row({ activity_level: 'below', regional_spots: 3, regional_expected: 9, activity_ratio: 0.33 }));
        const header = __test.extras.rowHeader('20m');
        expect(header).toBe('<span class="cond-band-verdict">quiet</span><span class="cond-band-pair" title="3 station reports in your region · normal 9 · ×0.33">3 · ×0.3</span>');
        expect(__test.extras.cells('20m')).toContain('<canvas class="cond-mini" data-band="20m"');
        expect(__test.extras.columns).toHaveLength(1);
    });

    it('leaves out empty header lines', () => {
        getBandRow.mockReturnValueOnce(row({ activity_level: 'normal' }));
        expect(__test.extras.rowHeader('20m')).toBe('');
    });

    it('keys on the text cells only, so dots redraw without a rebuild', () => {
        getBandRow.mockReturnValue(row({ activity_level: 'above' }));
        const a = __test.extras.key(['20m', '40m']);
        expect(a).toBe('20m:lively::|40m:lively::');
        getBandRow.mockReturnValue(row({ activity_level: 'below' }));
        expect(__test.extras.key(['20m', '40m'])).not.toBe(a);
        getBandRow.mockReturnValue(null);
    });

    it('shows the crowd note between the word and the number, and rebuilds when it changes', () => {
        const station = { meaning: 'per_station', level: 'below', ratio: 0.68, note: 'more', reports_per_station: 68, usual_reports_per_station: 100 };
        getBandRow.mockReturnValue({ ...row({ activity_level: 'normal' }), station });
        document.body.innerHTML = `<table><tr><th>${__test.extras.rowHeader('20m')}</th></tr></table>`;
        expect(Array.from(document.querySelectorAll('th span')).map((el) => [el.className, el.textContent])).toEqual([
            ['cond-band-verdict', 'quiet'], ['cond-band-note', 'more stations heard'], ['cond-band-pair', '×0.68']]);
        const before = __test.extras.key(['20m']);
        getBandRow.mockReturnValue({ ...row({ activity_level: 'normal' }), station: { ...station, note: '' } });
        expect(__test.extras.key(['20m'])).not.toBe(before);
        getBandRow.mockReturnValue(null);
    });

    it('explains the reports per station in the legend and the time range only while the server sends them', () => {
        document.body.innerHTML = '<div id="cond-station-legend" hidden></div><select id="band-lab-time-range"></select>';
        const range = document.getElementById('band-lab-time-range');
        const legend = document.getElementById('cond-station-legend');
        initCondNow();
        expect(legend.hidden).toBe(true);
        expect(range.title).toBe('Time range for activity, verdict and plot');
        hasStationBands.mockReturnValue(true);
        subscribeBandRows.mock.calls.at(-1)[0]();
        expect(legend.hidden).toBe(false);
        expect(range.title).toBe('Time range for the plot and for labels that compare all reports');
        hasStationBands.mockReturnValue(false);
    });

    it('registers with the matrix and repaints on every row update', () => {
        document.body.innerHTML = '<div id="wspr-matrix-body"><canvas class="cond-mini" data-band="17m"></canvas></div>';
        initCondNow();
        expect(setRowExtras).toHaveBeenCalledWith(__test.extras);
        const onRows = subscribeBandRows.mock.calls.at(-1)[0];
        onRows();
        expect(refreshMatrix).toHaveBeenCalled();
        expect(drawBandMiniPlot).toHaveBeenCalledWith(expect.any(HTMLCanvasElement), '17m');
    });

    it('does not draw the plots again when the table was just rebuilt', () => {
        document.body.innerHTML = '<div id="wspr-matrix-body"><canvas class="cond-mini" data-band="17m"></canvas></div>';
        initCondNow();
        refreshMatrix.mockReturnValueOnce(true);
        drawBandMiniPlot.mockClear();
        subscribeBandRows.mock.calls.at(-1)[0]();
        expect(drawBandMiniPlot).not.toHaveBeenCalled();
    });

    it('shows the widened area above the table and hides it otherwise', () => {
        document.body.innerHTML = '<div id="cond-area" hidden></div><div id="wspr-matrix-body"></div>';
        const line = document.getElementById('cond-area');

        getLiveArea.mockReturnValue(parseAreaPayload({ centre: 'FN76', base_radius: 0, radius: 2, widened: true }));
        initCondNow();
        expect(line.hidden).toBe(false);
        expect(line.textContent).toBe('Area: 5×5 squares around FN76, widened because your square has few reports.');

        // A dense area: nothing to say, so the line goes away on the next update.
        getLiveArea.mockReturnValue(parseAreaPayload({ centre: 'JO32', base_radius: 0, radius: 0, widened: false }));
        subscribeBandRows.mock.calls.at(-1)[0]();
        expect(line.hidden).toBe(true);
        expect(line.textContent).toBe('');

        getLiveArea.mockReturnValue(null);
        subscribeBandRows.mock.calls.at(-1)[0]();
        expect(line.hidden).toBe(true);
    });

    it('tells the rail only when a normal rate changed', () => {
        const onRailChange = vi.fn();
        initCondNow({ onRailChange });
        const onRows = subscribeBandRows.mock.calls.at(-1)[0];
        onRows();
        expect(onRailChange).toHaveBeenCalledTimes(0); // nothing known yet, nothing changed
        getBandNormalRate.mockImplementation((b) => (b === '20m' ? 2.5 : null));
        onRows();
        onRows();
        expect(onRailChange).toHaveBeenCalledTimes(1);
        getBandNormalRate.mockReturnValue(null);
    });
});

describe('cond-now hidden regions', () => {
    it('leaves Antarctica and Hawaii out of the Now table', async () => {
        const { __test } = await import('../static/cond-now.js');
        expect(__test.extras.hiddenRegions).toEqual(['AN', 'KH6']);
    });
});
