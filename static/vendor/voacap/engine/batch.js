// Batch point-to-point runs (voacapl ... batch):
//   'B' classic: run directory has voacapw.asc (the GUI's saved settings,
//       READ_ASC) and voacap.cir (circuits + antennas, BATCH/CIRCANT); each
//       circuit becomes a deck written by VOACAP(igraph=0) (voacap.for).
//   'S' special: an ordinary input deck whose EXECUTE blocks are run one
//       circuit at a time, later blocks replacing earlier cards (BATCH_S).
// All circuits run in one process (COMMON persists) and the output file is
// opened for APPEND each time.
import { fmt, readFmt, ftrunc } from './fortran.js';
import { chardeg } from './area.js';

const lcount = (s, max) => {
  for (let i = Math.min(max, s.length); i >= 1; i--) if (s[i - 1] !== ' ') return i;
  return 0;
};
const lines0 = (t) => {
  const L = t.replace(/\r/g, '').split('\n');
  if (L.length && L[L.length - 1] === '') L.pop();
  return L;
};
const rblankc = (s) => s.replace(/ /g, '').padEnd(s.length);

// READ_ASC: <run_dir>/voacapw.asc -> COMMON /FIELDS/, /FIELDSa/, /cbotlines/, /ctoplines/
export function readAsc(text) {
  const L = lines0(text);
  let i = 0;
  const rd = (spec, n) => readFmt((L[i++] ?? '').padEnd(200), spec, n);
  const f = {};
  [f.method, f.methodname] = rd('(i2,1x,a)', 2);
  [f.icoeffs, f.year] = rd('(11i6)', 2);
  f.montha = rd('(10f7.2)', 10);
  f.ssna = rd('(10i7)', 10);
  f.qindexa = rd('(10f7.2)', 10);
  [f.ihr1, f.ihr2, f.ihrinc, f.itimecode] = rd('(11i6)', 4);
  const t = (L[i++] ?? '').padEnd(40);
  f.tlatdeg = t.slice(0, 10); f.tlondeg = t.slice(10, 20); f.tname = t.slice(20, 40);
  const r = (L[i++] ?? '').padEnd(40);
  f.rlatdeg = r.slice(0, 10); f.rlondeg = r.slice(10, 20); f.rname = r.slice(20, 40);
  [f.ipath, f.gcdkm, f.gcdnmi, f.gcdmi, f.TazR] = rd('(i5,3f10.2,f10.4)', 5);
  f.freq = rd('(11i6)', 11);
  [f.noise, f.amind, f.xlufp, f.rsn, f.pmp, f.dmpx, ...f.fprob] = rd('(i5,f10.6,2i5,2f10.4,4f10.5)', 10);
  [f.rec_dir, f.rec_file, f.rec_bear, f.rec_gain] = rd('(a8,1x,a12,2f10.5)', 4);
  [f.numants, f.Index_ant] = rd('(11i6)', 2);
  f.ant = [];
  for (let k = 0; k < f.numants; k++) {
    const a = rd('(2i5,f10.5,1x,a8,1x,a12,1x,a10,f10.5,f20.10)', 8);
    f.ant.push({ minfreq: a[0], maxfreq: a[1], design_freq: a[2], dir: a[3], file: a[4], model: a[5], beam_main: a[6], TxPower: a[7] });
  }
  const bl = rd('(20i4)', 15);
  f.nbotlines = bl[0]; f.linesbot = bl.slice(1);
  const tl = rd('(20i4)', 8);
  f.ntoplines = tl[0]; f.linestop = tl.slice(1);
  i += 2 + 1 + 3;                                   // flat, flon, utime, fof2, ssn_eff (unused here)
  // (the remaining records - ssn_ave, kmeth, the 999 sentinel - are only checked by the GUI)
  return f;
}

// ANTFILE(dir, file): "dir/file" squeezed into 21 characters
function antfile(dir, file) {
  let out = '';
  for (const ch of dir.padEnd(8).slice(0, 8)) { if (ch === ' ') break; out += ch; }
  out += '/';
  for (const ch of file.padEnd(12).slice(0, 12)) { if (ch === ' ') break; out += ch; }
  return out.padEnd(21).slice(0, 21);
}

const RLATB = [0, 50.50, 55.15, 59.83, 66.01, 63.10, 55.16, 44.78, 4.99, 42.83, 44.30, 45.17, 43.44,
  38.82, 32.11, 24.01, -7.11, 33.67, 32.09, 29.81, 22.26, 15.37, 7.85, .04, -24.30, -35.59, 37.72, 41.94];
const RLONB = [0, 8.13, 15.18, 25.38, 63.27, 94.28, 115.79, 129.31, 153.26, 15.47, 23.92, 33.98, 59.11,
  75.98, 90.38, 102.63, 135.91, 15.86, 23.12, 31.08, 49.29, 61.55, 73.00, 84.03, 123.09, 173.09, -1.04, 11.90];
// BENCHFIX: receivers named "#nn" snap to the benchmark site table
function benchfix(rname, rlat, rlon) {
  if (rname[0] !== '#') return [rlat, rlon];
  if (!(rname[1] >= '0' && rname[1] <= '9') || !(rname[2] >= '0' && rname[2] <= '9')) return [rlat, rlon];
  const idx = parseInt(rname.slice(1, 3), 10);
  if (idx < 1 || idx > 27) return [rlat, rlon];
  if (Math.abs(rlat - RLATB[idx]) > .02 || Math.abs(rlon - RLONB[idx]) > .02) return [rlat, rlon];
  return [RLATB[idx], RLONB[idx]];
}
// DEG2CHR(.., 2|3): ' xx.xxN' / 'xxx.xxE'
function deg2chr(degs, latlon) {
  let deg = degs;
  if (deg > 180.) deg = deg - 360.;
  const modd = latlon % 2;
  const nsew = modd === 0 ? (deg >= 0. ? 'N' : 'S') : (deg >= 0. ? 'E' : 'W');
  return fmt('(f6.2,a1)', Math.abs(deg), nsew)[0].padEnd(10);
}

// VOACAP(igraph=0): the deck for the current /FIELDS/
function voacapDeck(f, voacapDef) {
  const L = [];
  const W = (spec, ...items) => L.push(...fmt(spec, ...items));
  if (voacapDef != null) for (const d of lines0(voacapDef)) { const a = d.padEnd(80).slice(0, 80); L.push(a.slice(0, lcount(a, 80))); }
  W('(10HCOEFFS    ,a4)', ['CCIR', 'URSI'][f.icoeffs - 1] ?? '\0\0\0\0');
  if (f.method === 11 || f.method === 28) W("('TIME      ',4i5)", 1, 24, 1, 1);
  else W("('TIME      ',4i5)", f.ihr1, f.ihr2, f.ihrinc, f.itimecode === 1 ? 1 : -1);
  let n;
  for (n = 1; n <= 10; n++) if (f.montha[n - 1] === 0.) break;
  n = n - 1;
  W("('MONTH     ',i5,10f5.2)", f.year, ...f.montha.slice(0, n));
  W("('SUNSPOT   ',12f5.0)", ...f.ssna.slice(0, n));
  const deg = (s, ll) => chardeg(rblankc(s), ll).deg;
  const tlat = deg(f.tlatdeg, 0), tlon = deg(f.tlondeg, 1);
  let rlat = deg(f.rlatdeg, 0), rlon = deg(f.rlondeg, 1);
  [rlat, rlon] = benchfix(f.rname, rlat, rlon);
  W("('LABEL     ',2a20)", f.tname, f.rname);
  let tlond = tlon; if (tlond > 180.) tlond -= 360.;
  let rlond = rlon; if (rlond > 180.) rlond -= 360.;
  W("('CIRCUIT   ',f5.2,a1,3(f9.2,a1),2x,a1,1x,i5)", Math.abs(tlat), tlat < 0. ? 'S' : 'N', Math.abs(tlond), tlond < 0. ? 'W' : 'E',
    Math.abs(rlat), rlat < 0. ? 'S' : 'N', Math.abs(rlond), rlond < 0. ? 'W' : 'E', ['S', 'L'][f.ipath - 1], f.ipath - 1);
  let xnoise = f.noise;
  if (f.noise >= 1 && f.noise <= 4) xnoise = -f.noise;
  W("('SYSTEM    ',f5.0,f5.0,f5.2,f5.0,3f5.2)", 1.0, xnoise, f.amind, f.xlufp, f.rsn, f.pmp, f.dmpx);
  W("('FPROB     ',4f5.2)", ...f.fprob);
  for (let i = 1; i <= f.numants; i++) {
    const a = f.ant[i - 1];
    W("('ANTENNA   ',4i5,f10.3,1h[,a21,1h],f5.1,f10.4)", 1, i, a.minfreq, a.maxfreq, a.design_freq, antfile(a.dir, a.file), a.beam_main, a.TxPower);
  }
  W("('ANTENNA   ',4i5,f10.3,1h[,a21,1h],f5.1,f10.4)", 2, f.numants + 1, 2, 30, 0., antfile(f.rec_dir, f.rec_file), f.rec_bear, f.rec_gain);
  W("('FREQUENCY ',11f5.2)", ...f.freq.map((x) => x / 1000.));
  W("('METHOD    ',2i5)", f.method, 0);
  if (f.method === 23) {
    if (f.nbotlines === 0) { f.nbotlines = 7; [1, 2, 19, 7, 10, 21, 12].forEach((v, k) => { f.linesbot[k] = v; }); }
    W("('BOTLINES  ',14i5)", ...f.linesbot.slice(0, f.nbotlines));
    if (f.ntoplines === 0) { f.ntoplines = 7; for (let k = 0; k < 7; k++) f.linestop[k] = k + 1; }
    W("('TOPLINES  ',7i5)", ...f.linestop.slice(0, f.ntoplines));
  }
  L.push('EXECUTE');
  L.push('QUIT');
  return L.join('\n') + '\n';
}

// BATCH: one deck per circuit of voacap.cir
export function batchDecks(ascText, cirText, voacapDef = null) {
  const f = readAsc(ascText);
  const L = lines0(cirText);
  let i = 1;                                        // first record is a title
  const decks = [];
  while (i < L.length) {
    const c = L[i++].padEnd(100);
    const v = readFmt(c, '(1x,a20,1x,i2,a1,i2,1x,i3,a1,i2,2x,a20,1x,i2,a1,i2,1x,i3,a1,i2,a1)', 15);
    const [tname, itlatdeg, tlatns, itlatmin, itlondeg, tlonew, itlonmin, rname, irlatdeg, rlatns, irlatmin, irlondeg, rlonew, irlonmin, p1] = v;
    f.tname = tname; f.rname = rname;
    let tlat = itlatdeg + itlatmin / 60., tlon = itlondeg + itlonmin / 60.;
    if (tlatns === 'S') tlat = -tlat;
    if (tlonew === 'W') tlon = -tlon;
    let rlat = irlatdeg + irlatmin / 60., rlon = irlondeg + irlonmin / 60.;
    if (rlatns === 'S') rlat = -rlat;
    if (rlonew === 'W') rlon = -rlon;
    [rlat, rlon] = benchfix(rname, rlat, rlon);
    f.tlatdeg = deg2chr(tlat, 2); f.tlondeg = deg2chr(tlon, 3);
    f.rlatdeg = deg2chr(rlat, 2); f.rlondeg = deg2chr(rlon, 3);
    // CIRCANT: antenna lines up to the one with maxfreq = 30 (at most 5)
    const ants = [];
    for (;;) {
      if (ants.length >= 5) throw new Error('More than 5 antennas defined for 1 circuit (STOP)');
      const a = (L[i++] ?? '').padEnd(63).slice(0, 63);
      ants.push(a);
      if (readFmt(a, '(5x,i5)', 1)[0] === 30) break;
    }
    f.numants = ants.length;
    f.ant = ants.map((a) => {
      const w = readFmt(a, '(2i5,2x,a8,1x,a12,3f10.3)', 7);
      return { minfreq: w[0], maxfreq: w[1], dir: w[2], file: w[3], design_freq: w[4], beam_main: w[5] < 0. ? 0. : w[5], TxPower: w[6] };
    });
    f.ipath = p1 === 'L' ? 2 : 1;
    decks.push(voacapDeck(f, voacapDef));
  }
  return decks;
}

// BATCH_S: split an ordinary deck at its EXECUTE cards
export function specialBatchDecks(deckText) {
  const L = lines0(deckText).map((l) => l.padEnd(80).slice(0, 80));
  let i = 0;
  const cards = [], decks = [];
  let ants = [];
  const emit = () => decks.push([...cards, ...ants].map((c) => c.replace(/ +$/, '')).join('\n') + '\nEXECUTE\nQUIT\n');
  // first circuit: everything up to the first EXECUTE
  for (;;) {
    if (i >= L.length) return decks;
    const a = L[i++];
    if (a[0] === ' ') continue;
    if (a.slice(0, 10) === 'ANTENNA   ') { ants.push(a); continue; }
    if (a.slice(0, 10) === 'EXECUTE   ') break;       // alf(1:10).eq.'EXECUTE' (blank-padded)
    cards.push(a);
    if (cards.length >= 49) throw new Error('Batch input deck contains too many cards');
  }
  emit();
  for (;;) {
    let fresh = false;
    for (;;) {
      if (i >= L.length) return decks;
      const a = L[i++];
      if (a.slice(0, 10) === 'EXECUTE   ') break;
      if (a.slice(0, 10) === 'QUIT      ') return decks;
      if (a[0] === ' ') continue;
      if (a.slice(0, 10) === 'ANTENNA   ') {
        if (!fresh) { ants = []; fresh = true; }
        ants.push(a);
        continue;
      }
      const k = cards.findIndex((c) => c.slice(0, 10) === a.slice(0, 10));
      if (k >= 0) cards[k] = a;
    }
    emit();
  }
}
