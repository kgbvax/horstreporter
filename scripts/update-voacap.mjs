// Copy the VOACAP engine into static/vendor/voacap/.
//
//   node scripts/update-voacap.mjs <checkout of https://github.com/WU6P/VOA>
//
// The engine files stay unchanged. The data is cut to what the forecast uses:
// one file per month with the CCIR maps, and the isotropic antenna. The stored
// Fortran results for that antenna become the fixture of test/voacap-engine.test.js.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { gunzipSync } from 'node:zlib';

const ANTENNA = 'default/isotrope';
// Reference decks above this size test options that the forecast does not use.
const MAX_CASES = 12;

const source = process.argv[2];
if (!source) {
    console.error('usage: node scripts/update-voacap.mjs <checkout of WU6P/VOA>');
    process.exit(2);
}
const root = path.join(path.dirname(fileURLToPath(import.meta.url)), '..');
const target = path.join(root, 'static/vendor/voacap');
const read = (name) => fs.readFileSync(path.join(source, name));
const write = (name, text) => {
    const file = path.join(target, name);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, text);
};

for (const name of fs.readdirSync(path.join(source, 'engine'))) {
    if (name.endsWith('.js') && name !== 'data_node.js') write(`engine/${name}`, read(`engine/${name}`));
}
write('LICENSE', read('LICENSE'));

const coeffs = JSON.parse(read('data/coeffs.json').toString('utf8'));
const antennas = JSON.parse(read('data/antennas.json').toString('utf8'));
for (let month = 1; month <= 12; month += 1) {
    write(`data/month-${String(month).padStart(2, '0')}.json`, JSON.stringify({
        month,
        maps: coeffs.months[month - 1],
        fof2: coeffs.fof2.CCIR[month - 1],
        antennas: { [ANTENNA]: antennas[ANTENNA] },
    }));
}

const commit = execFileSync('git', ['-C', source, 'rev-parse', 'HEAD']).toString().trim();
write('SOURCE.md', `# VOACAP engine

Source: https://github.com/WU6P/VOA, commit \`${commit}\`, MIT license (see \`LICENSE\`).

\`scripts/update-voacap.mjs\` writes this directory. Do not edit the files by hand.
The engine files are unchanged. The data is cut to one file per month (CCIR maps)
and to the isotropic antenna.
`);

const golden = JSON.parse(gunzipSync(read('tests/golden/golden.json.gz')).toString('utf8'));
const cases = golden.cases.filter((c) => c.kind === 'deck' && !c.antennas && !c.mode && !/URSI|ZONES/.test(c.deck)
    && (c.deck.match(/\[[^\]]*\]/g) || []).every((a) => a.slice(1, -1).trim() === ANTENNA));
fs.writeFileSync(path.join(root, 'test/fixtures/voacap-golden.json'),
    JSON.stringify(cases.slice(0, MAX_CASES).map((c) => ({ id: c.id, deck: c.deck, out: c.expect.out }))));
console.log(`engine ${commit.slice(0, 7)}, ${cases.length} matching reference cases, ${Math.min(MAX_CASES, cases.length)} kept`);
