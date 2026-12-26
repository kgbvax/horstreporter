import { test, expect } from '@playwright/test';

// The address of a view in a real browser: the load order of the modules,
// history.state over a reload and the Back button, and the storage of two tabs.
// There is no backend: the page works without reports, and the square of a
// callsign comes from the route below.

const LINK = '/index.html?v=1&qth=JO32&bands=80m.40m&age=30&snr=cw-20&adj=0&panel=now&range=60&src=pskr.rbn&include_rbn=true&include_wspr=false';
const OWN = { qth: 'JN58', infoShown: 'true' };

async function prepare(context) {
    await context.route('**/api/call_square*', (route) => {
        const call = new URL(route.request().url()).searchParams.get('call');
        return route.fulfill({ json: { call, square: call === 'XX1AAA' ? 'JO32' : '' } });
    });
    // No map tiles from outside.
    await context.route(/cartocdn/, (route) => route.abort());
}

// Save settings before the page starts for the first time.
async function save(page, settings) {
    await page.goto('/style.css');
    await page.evaluate((entries) => { for (const [k, v] of entries) localStorage.setItem(k, v); }, Object.entries(settings));
}

const saved = (page) => page.evaluate(() => ({ ...localStorage }));
const line = (page) => page.locator('#visit-line');
const bands = (page) => page.locator('.band-enable:checked').evaluateAll((all) => all.map((cb) => cb.value));
const part = (page, name) => new URL(page.url()).searchParams.get(name);
const started = (page) => expect(page.locator('#btn-submit')).toHaveAttribute('data-mode', /stop|go/)
    .then(() => expect.poll(() => part(page, 'v')).toBe('1'));

test.beforeEach(({ context }) => prepare(context));

test('F1: a friend sees the same controls, and goes back to the own view', async ({ page, browser }) => {
    await save(page, { ...OWN, qth: 'XX1AAA' });
    await page.goto('/index.html');
    await started(page);
    await page.locator('.band-enable[value="20m"]').click();
    await page.locator('#cond-open').click();
    await page.locator('#band-lab-time-range').selectOption('30');
    await expect.poll(() => part(page, 'range')).toBe('30');
    const address = page.url();
    expect(address).not.toContain('XX1AAA');

    const context = await browser.newContext();
    await prepare(context);
    const friend = await context.newPage();
    await save(friend, OWN);
    await friend.goto(address);
    await started(friend);
    await expect(line(friend)).toBeVisible();
    expect(await bands(friend)).toEqual(await bands(page));
    await expect(friend.locator('#qth')).toHaveValue('JO32');
    await expect(friend.locator('#cond-now')).toBeVisible();
    await expect(friend.locator('#band-lab-time-range')).toHaveValue('30');
    expect(friend.url()).toBe(address);

    await friend.locator('#visit-back').click();
    await expect(line(friend)).toBeHidden();
    await expect(friend.locator('#qth')).toHaveValue('JN58');
    await expect(friend.locator('#cond-dock')).toBeHidden();
    await expect.poll(() => part(friend, 'qth')).toBe('JN58');
    await context.close();
});

test('F2: a new browser keeps the view and starts with it later', async ({ page }) => {
    await page.goto(LINK);
    await started(page);
    await expect(page.locator('#info-overlay')).toBeHidden();
    await expect(page.locator('#visit-back')).toBeHidden();
    await page.locator('#visit-keep').click();
    await expect(line(page)).toBeHidden();
    await page.goto('/index.html');
    await started(page);
    await expect(line(page)).toBeHidden();
    expect(await bands(page)).toEqual(['80m', '40m']);
    await expect(page.locator('#qth')).toHaveValue('JO32');
    await expect(page.locator('#cw-min-db')).toHaveValue('-20');
    await expect(page.locator('#show-wspr-spots')).not.toBeChecked();
});

test('F3: a bookmark with low bands leaves the saved settings unchanged', async ({ page }) => {
    await save(page, OWN);
    await page.goto('/index.html');
    await started(page);
    const all = await bands(page);
    const before = await saved(page);
    // The browser opens a bookmark as a new entry, also in the same tab.
    await page.goto(LINK);
    await started(page);
    await expect(line(page)).toBeVisible();
    expect(await bands(page)).toEqual(['80m', '40m']);
    await page.locator('.band-enable[value="160m"]').click();
    await expect.poll(() => part(page, 'bands')).toBe('160m.80m.40m');
    expect(await saved(page)).toEqual(before);

    // The Back button returns to the own view of this tab.
    await page.goBack();
    await expect(line(page)).toBeHidden();
    await expect(page.locator('#qth')).toHaveValue('JN58');
    expect(await bands(page)).toEqual(all);
});

test('AE7: a reload of an own tab takes the settings of another tab', async ({ page, context }) => {
    await save(page, OWN);
    await page.goto('/index.html');
    await started(page);
    const other = await context.newPage();
    await other.goto('/index.html');
    await started(other);
    await other.locator('.band-enable[value="20m"]').click();
    await expect.poll(() => part(other, 'bands')).not.toContain('20m');
    expect(part(page, 'bands')).toContain('20m');
    await page.reload();
    await started(page);
    await expect(line(page)).toBeHidden();
    expect(await bands(page)).toEqual(await bands(other));
    await expect.poll(() => part(page, 'bands')).not.toContain('20m');
});

test('ten changes of the view add no step for the Back button', async ({ page }) => {
    await save(page, OWN); // the page before
    const before = page.url();
    await page.goto('/index.html');
    await started(page);
    for (let i = 0; i < 10; i += 1) {
        const bandsBefore = part(page, 'bands');
        await page.locator('.band-enable[value="20m"]').click();
        await expect.poll(() => part(page, 'bands')).not.toBe(bandsBefore);
    }
    await page.goBack();
    expect(page.url()).toBe(before);
});

test('AE11: an unknown callsign gives an address without a view, and a note', async ({ page }) => {
    await save(page, { ...OWN, qth: 'XX9ZZZ' });
    await page.goto('/index.html');
    await expect(page.locator('#qth-note')).toContainText('not known');
    expect(page.url()).not.toMatch(/XX9ZZZ|qth=|bands=/);
});

test('AE5: a link that is not readable shows a note that can be closed', async ({ page }) => {
    await save(page, OWN);
    await page.goto('/index.html?qth=ZZ99&bands=80m');
    await expect(line(page)).toContainText('not readable');
    const top = (await page.locator('#map').boundingBox()).y;
    expect(top).toBeGreaterThan(0);
    await page.locator('#visit-close').click();
    await expect(line(page)).toBeHidden();
    expect((await page.locator('#map').boundingBox()).y).toBe(0);
    await started(page);
    expect(part(page, 'qth')).toBe('JN58');
});

test('AE8: the map starts at the linked square, also with an open dock and a low zoom', async ({ page }) => {
    const center = () => page.evaluate(async () => {
        const { map } = await import('/map.js');
        return [Math.round(map.getCenter().lng), map.getZoom()];
    });
    await save(page, OWN);
    await page.goto(LINK);
    await started(page);
    expect(await center()).toEqual([7, 2]);

    await save(page, { ...OWN, mapCenter: '[45,-100]', mapZoom: '5' });
    await page.goto(LINK);
    await started(page);
    expect(await center()).toEqual([7, 5]);
    await page.evaluate(async () => { (await import('/map.js')).map.panBy([300, 0], { animate: false }); });
    await page.locator('#visit-back').click();
    await expect(line(page)).toBeHidden();
    await started(page);
    expect(await center()).toEqual([-100, 5]);
});

for (const [name, viewport] of Object.entries({ phone: { width: 360, height: 640 }, desktop: { width: 1280, height: 800 } })) {
    test(`the visit line covers nothing and stays visible: ${name}`, async ({ page }) => {
        await page.setViewportSize(viewport);
        await save(page, OWN);
        for (const address of [LINK, LINK.replace('panel=now', 'panel=closed')]) {
            await page.goto(address);
            await started(page);
            const box = await line(page).boundingBox();
            expect([box.x, box.y, box.width]).toEqual([0, 0, viewport.width]);
            const layout = await page.locator('#app-layout').boundingBox();
            expect(layout.y).toBe(box.height);
            expect(layout.y + layout.height).toBe(viewport.height);
            for (const id of ['#visit-text', '#visit-keep', '#visit-back']) {
                const onTop = await page.locator(id).evaluate((node) => {
                    const r = node.getBoundingClientRect();
                    return node.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2));
                });
                expect(onTop, id).toBe(true);
            }
        }
        await page.goto(LINK);
        const dock = await page.locator('#cond-dock').boundingBox();
        expect(dock.y).toBe((await line(page).boundingBox()).height);
    });
}
