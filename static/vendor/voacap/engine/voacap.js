// VOACAP point-to-point driver: PROGRAM VOACAPW + SUBROUTINE HFMUFS.
//
//   import { runDeck } from './voacap.js'
//   const { out } = runDeck(deckText, { data })      // out = voacapx.out text
//
// `data` = { coeffs, antennas } (data/coeffs.json, data/antennas.json).
import { newState, DUMP_ORDER } from './state.js';
import { blockData, mainInit, setvars } from './blkdat.js';
import { fmt, nint, FortranStop, FortranRuntimeError, fmax, fmin } from './fortran.js';
import { unit, listin, decred } from './input.js';
import { antcalc } from './antenna.js';
import * as I from './ionos.js';
import * as MU from './muf.js';
import * as LF from './luffy.js';
import * as OUT from './output.js';
import * as OUT2 from './output2.js';
import * as A from './area.js';
import { areamap, MAX_AREA_MONTHS } from './area.js';
import { hfmufs2, dstBytes } from './plots.js';
import { batchDecks, specialBatchDecks } from './batch.js';

export class NotPorted extends Error {}
class StopRun extends Error {}

export const VERSN = '16.1207W';

// One Fortran process: BLOCK DATA + PROGRAM preamble once; COMMON blocks and
// SAVEd locals then persist across every input file the process runs.
export function newSession(opts) {
  const S = newState();
  blockData(S);
  mainInit(S);
  const C = {
    S,
    data: opts.data,
    // --absorption-mode=W|I|A|a replaces the 8th character of the version
    versn: opts.versn || (opts.absorptionMode ? VERSN.slice(0, 7) + opts.absorptionMode : VERSN),
    listing: ' ',
    formfeed: ' ',
    model: '  VOACAP',
    runFiles: {},
    units: {},
    dumpLines: opts.dump ? [] : null,
    dumpPrev: opts.dump ? new Float64Array(DUMP_ORDER.reduce((a, r) => a + fmax(1, r[2]), 0)) : null,
    stopAfter: opts.stopAfter || null,
    // Fortran SAVE / static storage, per process (zero-initialised like .bss)
    ionX: 0,                                   // IONGAIN2 X
    alosfvA: new Float64Array([0, 0.2, 0.1, 0.1]),   // ALOSFV DATA A/0.2,0.1,0.1/
    versyG: new Float64Array(77),              // VERSY G(76) (not SAVEd; stack reuse)
    antinitOnce: false,                        // ANTINIT2 ionce
  };
  C.lui = () => C.units[S.FILES.LUI];
  C.write = (spec, ...items) => {
    const u = C.units[S.FILES.LUO];
    try {
      u.lines.push(...fmt(spec, ...items));
    } catch (e) {
      if (e.records) u.lines.push(...e.records);
      throw e;
    }
  };
  C.dumpck = (name, m, h, f) => dumpck(C, name, m, h, f);
  // unit 99 (INFORM debug output -> fort.99); an aborted WRITE leaves no record
  C.w99 = (spec, ...items) => {
    const u = C.units[99] || (C.units[99] = unit([]));
    try {
      u.lines.push(...fmt(spec, ...items));
    } catch (e) {
      if (e.records) u.lines.push(...e.records);
      throw e;
    }
  };
  C.onHour = opts.onHour || null;
  // reasons this run read memory the Fortran never initialised (undefined
  // behaviour: the Fortran result is stack/register garbage, not modelled)
  C.ub = new Set();
  // ZONES card: carry on past the PAUSE for the missing database/cirafp.max
  C.cirafGo = !!opts.cirafGo;
  C.poleLat = opts.poleLat ?? 78.5;
  C.poleLon = opts.poleLon ?? -69.0;
  S.CQUIET.IQUIET = 1;
  S.CMODEL.MODEL = C.model;
  return C;
}

// voacapw.for label 50 onwards for one input file; returns the LU6 text
function runFile(C, deckText) {
  const S = C.S;
  const deckLines = deckText.replace(/\r/g, '').split('\n');
  if (deckLines.length && deckLines[deckLines.length - 1] === '') deckLines.pop();
  antcalc(C, deckLines);
  // units: LU5 deck, LU6 output, LU15 aux in, LU16 aux out, LU35 procedures
  C.units[S.FILES.LU5] = unit(deckLines);
  C.units[S.FILES.LU6] = unit([]);
  C.units[S.FILES.LU15] = unit([]);
  if (!C.units[S.FILES.LU16]) C.units[S.FILES.LU16] = unit([]);
  C.units[S.FILES.LU35] = unit([]);
  // geomagnetic north pole: voacapl's lookup of database/north_pole.txt is
  // broken (missing path separator) so it always uses the built-in default.
  S.CNORTH_POLE.G_MAGNETIC_LAT = C.poleLat;
  S.CNORTH_POLE.G_MAGNETIC_LON = C.poleLon;
  try {
    if (C.plot) hfmufs2(C, R, decred, listin, setvars, end);
    else hfmufs(C);
  } catch (e) {
    if (e instanceof FortranRuntimeError) C.crashed = e.message;   // process aborts (exit 2)
    else if (e instanceof FortranStop) C.stopped = e.message;      // STOP: output so far is kept
    else if (!(e instanceof StopRun)) throw e;
  }
  const L6 = C.units[S.FILES.LU6].lines;
  return L6.length ? L6.join('\n') + '\n' : '';     // no records: an empty file
}

const fort99 = (C) => (C.units[99] ? C.units[99].lines.join('\n') + '\n' : '');
// LU16 is never OPENed by voacapl, so gfortran writes it to fort.16
const fort16 = (C) => {
  const u = C.units[C.S.FILES.LU16];
  return u && u.lines.length ? u.lines.join('\n') + '\n' : '';
};

// unit 18: the S/I file (METHOD > 200), null when never opened
const si = (C) => (C.units[18] ? C.units[18].lines.join('\n') + (C.units[18].lines.length ? '\n' : '') : null);

export function runDeck(deckText, opts) {
  const C = newSession(opts);
  // opts.plot: 'distance' (output file voacapd.out) or 'time' (voacapt.out)
  if (opts.plot) C.plot = { ndistance: opts.plot === 'distance' ? 51 : 1, ntime: opts.plot === 'time' ? 1 : 0,
    idistance: 0, ihr: 0, nfreqs: 0, idx: [], dst: [] };
  let out = null, stopped = null;
  try {
    out = runFile(C, deckText);
    stopped = C.stopped || null;
  } catch (e) {
    if (!(e instanceof FortranStop)) throw e;
    stopped = e.message;                  // STOP inside ANTCALC: voacapx.out never opened
  }
  const plot = C.plot ? { idx: C.plot.idx.join('\n') + '\n', dst: dstBytes(C.plot, C.plot.ndistance !== 1 ? 212 : 188) } : null;
  return { out, plot, stopped, crashed: C.crashed || null, fort99: fort99(C), fort16: fort16(C), si: si(C), ub: [...C.ub],
    dump: C.dumpLines ? C.dumpLines.join('\n') + '\n' : null, state: C.S };
}

/**
 * Area coverage, as `voacapl ... area calc <filename>`: AREAMAP writes one
 * deck per plot (voaareax.daN); each runs in the same process and writes
 * <name>.vgN.  opts.inverse = `inv calc` (transmitter swept over the grid).
 * opts.meth: first letter of the method argument ('calc' -> 'c', 'map' -> 'm').
 * opts.areafreq: text of the run directory's areafreq.dat (frequency <= 0.5).
 * opts.onVg(n, name, text): called as each .vgN is finished.
 * Returns { decks, vg: [{ name, text }], dump }.
 */
export function runArea(voaText, filename, opts) {
  const C = areaSession(opts);
  const r = areaFile(C, voaText, filename, { ctr: 1 }, opts);
  return { decks: r.decks, vg: r.vg, stopped: C.stopped || null, crashed: C.crashed || null, fort99: fort99(C),
    ub: [...C.ub], dump: C.dumpLines ? C.dumpLines.join('\n') + '\n' : null, state: C.S };
}

/**
 * Batch area coverage (`voacapl ... area calc voaareaw.cir`): every .voa
 * named in voaareaw.cir runs in one process, given here as
 * files = { name: text }.  voacapl never resets its .daN counter between
 * files, so after the first file each one runs only its .da1 (and from
 * then on whichever later .daN the counter happens to name).
 */
export function runAreaBatch(cirText, files, opts) {
  const C = areaSession(opts);
  const names = cirText.replace(/\r/g, '').split('\n');
  if (names.length && names[names.length - 1] === '') names.pop();
  const st = { ctr: 1 }, runs = [];
  names.forEach((line, k) => {
    if (C.stopped || C.crashed) return;
    C.S.CPROGRESS.IAREA_BATCH = k + 1;
    const name = line.padEnd(64).slice(0, 64).replace(/ +$/, '');
    if (!(name in files)) throw new Error('voaareaw.cir names ' + JSON.stringify(name) + ', not given in files');
    runs.push({ name, ...areaFile(C, files[name], name, st, opts) });
  });
  return { runs, stopped: C.stopped || null, crashed: C.crashed || null, fort99: fort99(C), ub: [...C.ub] };
}

function areaSession(opts) {
  const C = newSession(opts);
  const areach = opts.inverse ? 'I' : 'A';       // 'inv' = inverse area coverage
  C.listing = areach;
  C.S.CAREACH.AREACH = areach;
  return C;
}

// one area file: AREAMAP, then voaareax.da1 and the .daN that the
// process-wide counter st.ctr names next, until that file does not exist
function areaFile(C, voaText, filename, st, opts) {
  let decks;
  try {
    decks = areamap(voaText, filename, { voacapDef: opts.voacapDef, meth: opts.meth, areafreq: opts.areafreq });
  } catch (e) {
    if (!(e instanceof FortranRuntimeError)) throw e;
    C.crashed = e.message;                     // the whole process ends here
    return { decks: e.decks || [], vg: [] };
  }
  const base = filename.replace(/\s+$/, '');
  const vg = [];
  let n = 1;
  while (n <= decks.length) {
    const name = base.slice(0, base.length - 2) + 'g' + String(n);   // name.voa -> name.vg1
    try {
      vg.push({ name, text: runFile(C, decks[n - 1]) });
      if (opts.onVg) opts.onVg(n, name, vg[vg.length - 1].text);   // progress (the web page's animation)
    } catch (e) {
      if (!(e instanceof FortranStop)) throw e;
      C.stopped = e.message;                   // STOP inside ANTCALC: this .vgN is never opened
      vg.push({ name, text: null });
    }
    if (C.crashed || C.stopped) break;
    st.ctr += 1;
    if (st.ctr === MAX_AREA_MONTHS + 1) break;
    n = st.ctr;
  }
  return { decks, vg };
}

// ------------------------------------------------------------------ dump
function dumpck(C, name, m, h, f) {
  const tag = `${name} m=${m} h=${h} f=${f}`;
  if (C.dumpLines) {
    const L = C.dumpLines, prev = C.dumpPrev, S = C.S;
    L.push('# ' + tag);
    let k = 0;
    for (const [blk, nm, n, isInt] of DUMP_ORDER) {
      const B = S[blk];
      if (n === 0) {
        const v = B[nm];
        if (v !== prev[k]) { L.push(`${blk} ${nm} 1 ${isInt ? v : num(v)}`); prev[k] = v; }
        k++;
      } else {
        const A = B[nm];
        for (let i = 1; i <= n; i++, k++) {
          const v = A[i];
          if (v !== prev[k]) { L.push(`${blk} ${nm} ${i} ${isInt ? v : num(v)}`); prev[k] = v; }
        }
      }
    }
  }
  if (C.stopAfter && C.stopAfter(tag)) throw new StopRun(tag);
}
const num = (v) => (Number.isFinite(v) ? v.toExponential(17) : String(v));

const notPorted = (name) => () => { throw new NotPorted(name + ' not ported yet'); };
const R = {
  curmuf: (C) => MU.curmuf(C),
  frqcom: (C, arr, ifreq) => LF.frqcom(C, arr, ifreq),
  luffy: (C, ipfg) => LF.luffy(C, ipfg),
  setluf: (C) => LF.setluf(C),
  outlin: (C) => OUT.outlin(C),
  outtab: (C) => OUT2.outtab(C),
  outlay: (C) => OUT2.outlay(C),
  outpar: (C) => OUT2.outpar(C),
  oution: (C) => OUT2.oution(C),
  nommuf: (C) => OUT2.nommuf(C),
  outmuf: (C) => OUT2.outmuf(C),
  outgph: (C) => OUT2.outgph(C),
  outant: (C) => OUT2.outant(C),
  // RUNFREQS (FREL(1) < 0): three passes over 2-10, 11-20, 21-30 MHz
  runfreqs: (C, ifr) => {
    const F = C.S.FRQ.FREL, if1 = [0, 2, 11, 21], if2 = [0, 10, 20, 30];
    for (let i = 1; i <= 11; i++) F[i] = 0.;
    let i = 0;
    for (let f = if1[ifr]; f <= if2[ifr]; f++) F[++i] = f;
  },
  redaily: (C, ssn, month, iday) => I.redaily(C, ssn, month, iday),
};
export function register(routines) { Object.assign(R, routines); }

// ------------------------------------------------------------------ HFMUFS
function hfmufs(C) {
  const S = C.S, K = S.CONTRL, M = S.METSET, F = S.FRQ, ION = S.ION, D = S.DON;
  S.FILES.LUI = S.FILES.LU5;
  S.FILES.LUO = S.FILES.LU6;
  S.CAREA.IAREA = 0;
  setvars(S);
  listin(C);
  if (M.ITRUN <= 0) return end(C);
  let ionce = false;
  for (let i = 1; i <= 12; i++) S.CDAILY.IDAILY[i] = 0;
  deck: for (;;) {
    // label 100
    decred(C);
    if (M.ITRUN <= 0) return end(C);
    if (S.CAREA.IAREA !== 0) {
      if (S.CCIRAF_TP.NTP === 0) A.hfarea(C);
      else A.hfciraf(C);                       // CIRAF test points (ZONES card)
      return;
    }
    // S/I: unit 18 = the output file name with '.si' for its last 4 characters
    if (S.C_S_TO_I.I_S_TO_I !== 0 && !ionce) { C.units[18] = unit([]); ionce = true; }
    const igraph = F.FREL[1] < 0 ? 1 : 0;
    let more = true;
    for (let imonth = 1; imonth <= 12 && more; imonth++) {
      S.SSP.MONTH = K.MONTHS[imonth];
      if (S.SSP.MONTH === 0) { more = false; break; }
      D.SSN = K.SUNSP[imonth];
      I.redmap(C, D.SSN, S.SSP.MONTH);
      dumpck(C, 'REDMAP', S.SSP.MONTH, 0, 0);
      S.CDAY.IDAY = S.CDAILY.IDAILY[imonth];
      if (S.CDAY.IDAY !== 0) R.redaily(C, D.SSN, S.SSP.MONTH, S.CDAY.IDAY);
      I.geom(C);
      dumpck(C, 'GEOM', S.SSP.MONTH, 0, 0);
      let nfr = igraph * 2 + 1;
      if (igraph === 1 && ION.METHOD === 26) nfr = 1;
      for (let ifr = 1; ifr <= nfr; ifr++) {
        if (igraph === 1) R.runfreqs(C, ifr);
        // DO 10 NF=1,11 ... NF is COMMON /TON/ NF, read later by LUFFY & co.
        let nf;
        for (nf = 1; nf <= 11; nf++) if (F.FREL[nf] === 0.) break;
        S.TON.NF = nf - 1;
        let meth = ION.METHOD;
        if (K.MSPEC === 121) meth = 30;
        if (S.C_S_TO_I.I_S_TO_I !== 0) {
          C.units[18].lines.push(...fmt("('Method    ',4i5,11f7.3)", meth, S.SSP.MONTH, nint(D.SSN), S.TON.NF,
            ...Array.from({ length: S.TON.NF }, (_, k) => F.FREL[k + 1])));
        }
        I.sang(C);
        dumpck(C, 'SANG', S.SSP.MONTH, 0, 0);
        if (M.ITRUN === 6) { R.outant(C); continue deck; }   // GO TO 100
        I.setout(C);
        dumpck(C, 'SETOUT', S.SSP.MONTH, 0, 0);
        const IFREQ = F.FREL[14];
        for (let ihr = 1; ihr <= S.CHOURS.NHOURS; ihr++) {
          const JT = S.CHOURS.IHOURS[ihr];
          S.TIME.JTX = ihr;
          I.geotim(C, JT);
          dumpck(C, 'GEOTIM', S.SSP.MONTH, JT, 0);
          if (K.KRUN <= 2) {
            I.virtim(C);
            dumpck(C, 'VIRTIM', S.SSP.MONTH, JT, 0);
            if (M.ITRUN <= 0) return end(C);
            if (K.KRUN <= 1) {
              I.timvar(C);
              dumpck(C, 'TIMVAR', S.SSP.MONTH, JT, 0);
              I.f2var(C);
              dumpck(C, 'F2VAR', S.SSP.MONTH, JT, 0);
            }
            if (K.KRUN < 1 || K.KRUN > 1) {
              // label 135 is reached when KRUN > 1 (from VIRTIM branch) or
              // KRUN < 1 (fall through after F2VAR)
              I.esind(C);
              dumpck(C, 'ESIND', S.SSP.MONTH, JT, 0);
            }
          }
          // label 140
          const ITRUN = M.ITRUN;
          if (ITRUN < 2) { R.outpar(C); }
          else if (ITRUN === 2) { I.ionset(C); R.oution(C); }
          else {
            I.ionset(C);
            dumpck(C, 'IONSET', S.SSP.MONTH, JT, 0);
            if (ITRUN === 3) R.nommuf(C);
            else {
              R.curmuf(C);
              dumpck(C, 'CURMUF', S.SSP.MONTH, JT, 0);
              if (ITRUN === 5) break;         // GO TO 410
              if (ITRUN === 7) {
                if (IFREQ <= 0) R.frqcom(C, F.FREL, IFREQ);
                else F.FREL[12] = S.MUFS.ALLMUF[S.TIME.IT];
                let IPFG;
                if (ION.METHOD === 22 || ION.METHOD === 25 || K.MSPEC === 125) IPFG = 100;
                else if (ION.METHOD === 21) IPFG = K.MSPEC === 121 ? 100 : 200;
                else {
                  IPFG = 100;
                  if (K.MSPEC !== 121 && D.GCDKM >= S.LPATH.GCDLNG) IPFG = 200;
                  if (meth === 30 && D.GCDKM >= S.LPATH.GCDLNG) IPFG = 200;
                }
                R.luffy(C, IPFG);
                dumpck(C, 'LUFFY', S.SSP.MONTH, JT, 0);
                R.setluf(C);
                dumpck(C, 'SETLUF', S.SSP.MONTH, JT, 0);
              } else if (ITRUN === 8) {
                let IPFG = 300;
                if (D.GCDKM >= S.LPATH.GCDLNG) IPFG = 400;
                R.luffy(C, IPFG);
                dumpck(C, 'LUFFY', S.SSP.MONTH, JT, 0);
              }
            }
          }
          // label 300  (read-only observer hook for the web UI; not in Fortran)
          if (C.onHour) C.onHour(S, JT);
          if (K.MSPEC === 125) continue;
          if (M.ITOUT === 7) R.outlin(C);
          else if (M.ITOUT === 8) R.outtab(C);
          else if (M.ITOUT === 10) R.outlay(C);
        }
        // label 410
        if (M.ITOUT === 3) R.outmuf(C);
        else if (M.ITOUT === 4) R.outgph(C);
        // label 450: extra diurnal graphs requested on an OUTGRAPH card
        if (K.ISOUT > 0 && M.ITRUN > 2 && !(M.ITRUN > 4 && M.ITRUN <= 6) && !(M.ITRUN > 8)) outgraph(C);
      }
    }
  }
}

function outgraph(C) {
  const S = C.S, K = S.CONTRL, M = S.METSET, ION = S.ION;
  const ITEMP = ION.METHOD, JTEMP = M.ITRUN, KTEMP = M.ITOUT;
  for (let i = 1; i <= 12; i++) {
    ION.METHOD = K.KTOUT[i];
    if (ION.METHOD === ITEMP || ION.METHOD === 0) continue;
    // a negative method sends this graph to the other output unit (LU6 <-> LU16)
    let METNEG = 0;
    const swap = () => { S.FILES.LUO = S.FILES.LUO === S.FILES.LU6 ? S.FILES.LU16 : S.FILES.LU6; };
    if (ION.METHOD < 0) { METNEG = 1; ION.METHOD = -ION.METHOD; swap(); }
    if (ION.METHOD >= 30) { if (METNEG > 0) swap(); continue; }
    M.ITOUT = M.JTOUT[ION.METHOD];
    M.ITRUN = M.JTRUN[ION.METHOD];
    // LUF-based graphs only if this run computed LUFs (ITRUN 7 or 8)
    const lufOK = M.ITRUN !== 8 || JTEMP === 7 || JTEMP === 8;
    if (M.ITOUT === 3) { if (lufOK) R.outmuf(C); }
    else if (M.ITOUT === 4) { if (lufOK) R.outgph(C); }
    if (METNEG > 0) swap();                          // label 490: restore the unit
  }
  ION.METHOD = ITEMP;
  M.ITRUN = JTEMP;
  M.ITOUT = KTEMP;
}

function end(C) {
  C.write("(1H ,'*****END OF RUN*****',5X,'VOACAP ',a8)", C.versn);
}

/**
 * Batch runs (voacapl ... batch): mode 'B' takes { asc, cir } (voacapw.asc +
 * voacap.cir), mode 'S' takes { deck } (an ordinary deck, one circuit per
 * EXECUTE).  Every circuit runs in the same process and the output file is
 * opened for APPEND, so the result is the concatenation.  voacapl builds the
 * VOACAP.DEF path from the run directory minus 3 characters, which only works
 * for its default itshfbc/run layout; opts.voacapDef = null mirrors --run-dir.
 */
export function runBatch(input, opts) {
  const decks = input.mode === 'B' ? batchDecks(input.asc, input.cir, opts.voacapDef ?? null)
    : specialBatchDecks(input.deck);
  const C = newSession(opts);
  C.listing = input.mode;
  // formfeed='\n\f' under -fno-backslash, into a CHARACTER*1: a backslash
  C.formfeed = '\\';
  let out = '';
  for (const deck of decks) {
    out += runFile(C, deck);
    if (C.crashed || C.stopped) break;
  }
  return { decks, out, stopped: C.stopped || null, crashed: C.crashed || null };
}

