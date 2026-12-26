#!/usr/bin/env node
// Builds cities.tsv, the city list behind /api/places, from GeoNames.
//
// Source: https://download.geonames.org/export/dump/cities5000.zip (places
// above about 5000 people), license CC BY 4.0: the app must name GeoNames.
// Unpack the zip file first, then run this script.
//
// One row per place, largest population first:
//   name  country code  latitude  longitude  key|key|...
// The keys are the other spellings in Latin script, lower case and without
// accents (the fold rules of foldPlaceName in cmd/horstreporter/places.go). The
// folded name itself is not in the list, because the server derives it.
//
// Usage: node scripts/build-cities.mjs <cities5000.txt> [out]
import fs from 'node:fs';

const [IN, OUT = 'cities.tsv'] = process.argv.slice(2);
if (!IN) {
    console.error('Usage: node scripts/build-cities.mjs <cities5000.txt> [out]');
    process.exit(2);
}

const LETTERS = { ß: 'ss', æ: 'ae', œ: 'oe', ø: 'o', đ: 'd', ð: 'd', ł: 'l', þ: 'th', ı: 'i' };
const fold = (s) => s.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '')
    .replace(/[ßæœøđðłþı]/g, (c) => LETTERS[c])
    .replace(/[^\p{L}\p{N}]+/gu, ' ').trim();
// In other spellings an apostrophe is mostly a transliteration sign ("Kel'n").
const APOSTROPHES = /['’‘`´′\u02b0-\u02ff]/g;
// The search takes text without digits only. Short codes such as "PMI" are
// airport codes or abbreviations, not names.
const usable = (raw, key) => key.length >= 3 && /^[a-z ]+$/.test(key) && !/^[A-Z]{2,4}$/.test(raw);

// PPLX is a part of a city, PPLH, PPLQ and PPLW are abandoned places. GeoNames
// gives PPLX to these cities too, although they are cities of their own.
const CITIES_MARKED_AS_PART = new Set(['6619347' /* Navi Mumbai */, '11837657' /* Ichikawa */, '8504423' /* Subang Jaya */, '11785389' /* Wah Cantt */, '957654' /* Sandton */]);

const rows = fs.readFileSync(IN, 'utf8').split('\n').filter(Boolean).map((line) => {
    const f = line.split('\t');
    const [name, ascii, alternates, lat, lng, code, country, population] =
        [f[1], f[2], f[3], f[4], f[5], f[7], f[8], Number(f[14])];
    const own = fold(name);
    const keys = new Set([ascii, ...alternates.split(',')].map((raw) => [raw, fold(raw.replace(APOSTROPHES, ''))])
        .filter(([raw, key]) => usable(raw, key)).map(([, key]) => key));
    keys.delete(own);
    return { name, country, id: f[0], lat, lng, code, population, keys: [...keys] };
    // The coordinates stay as they are: rounding moves cities near a border into
    // the wrong grid square.
}).filter((p) => CITIES_MARKED_AS_PART.has(p.id) || !['PPLX', 'PPLH', 'PPLQ', 'PPLW'].includes(p.code));

rows.sort((a, b) => b.population - a.population || (a.name < b.name ? -1 : 1));
fs.writeFileSync(OUT, rows.map((p) => [p.name, p.country, p.lat, p.lng, p.keys.join('|')].join('\t')).join('\n') + '\n');
console.log(`${rows.length} places, ${fs.statSync(OUT).size} bytes`);
