// Area coverage: AREAMAP (.voa area file -> one input deck per plot),
// HFAREA (grid loop), OUTAREA (.vgN grid file), GRIDXY/DAZEL1 (grid point
// position), PWRCUT, TXPWR, SQUEEZ, XLIMIT6, CHARDEG.
import { fmt, readFmt, nint, ftrunc, sign, fmax, fmin, FortranRuntimeError } from './fortran.js';
import * as I from './ionos.js';
import * as MU from './muf.js';
import * as LF from './luffy.js';
import { dazel0 } from './antenna.js';
import * as libm from './libm.js';

const lcount = (s, max) => {
  for (let i = fmin(max, s.length); i >= 1; i--) if (s[i - 1] !== ' ') return i;
  return 0;
};
const w1 = (spec, ...items) => fmt(spec, ...items)[0];   // internal WRITE to a string

// ================================================================== AREAMAP
export const MAX_AREA_MONTHS = 25;            // voacapl_defs (non-Windows)

// rblankc: remove all blanks (result blank-padded to the same length)
function rblankc(s) {
  const t = s.replace(/ /g, '');
  return t.padEnd(s.length);
}

// CHARDEG(CARD,LATLON,DEG,IERR): lat/lon string -> degrees (W/S negative)
export function chardeg(card, latlon) {
  const DMAX = [90., 360.];
  let IERR = 0, DEG = 0, MIN = 0, ISEC = 0, ISIGN = 1, IDEC = 0, IDEL = 0, ionce = 0, ii = 0;
  let I;
  for (I = 1; I <= 20; I++) {
    let ICH = card[I - 1] ?? ' ';
    if (ionce === 0 && ICH === ' ') continue;
    ionce = 1;
    if (ICH === ' ' || ICH === ',') break;
    if (IDEL === 3) IERR = -2;
    else if (ICH === '-') { if (ii !== 0) IERR = -3; ISIGN = -1; }
    else if (ICH === '.') { if (IDEC !== 0) IERR = -4; if (IDEL !== 0) IERR = -5; IDEC = 1; }
    else if (ICH >= '0' && ICH <= '9') {
      const N = ICH.charCodeAt(0) - 48;
      if (IDEL < 1) {
        if (IDEC !== 0) { DEG = DEG + N / libm.pow(10., IDEC); IDEC = IDEC + 1; }
        else DEG = DEG * 10. + N;
      } else if (IDEL === 1) { MIN = MIN * 10 + N; if (MIN >= 60) IERR = -6; }
      else { ISEC = ISEC * 10 + N; if (ISEC >= 60) IERR = -7; }
    } else {
      IDEL = IDEL + 1;
      if (IDEL === 1) {
        if (latlon === 0) {
          if (ICH === 'n') ICH = 'N';
          if (ICH === 's') ICH = 'S';
          if (ICH !== 'N' && ICH !== 'S') IERR = -10;
          if (ICH === 'S') ISIGN = -ISIGN;
        } else {
          if (ICH === 'e') ICH = 'E';
          if (ICH === 'w') ICH = 'W';
          if (ICH !== 'E' && ICH !== 'W') IERR = -11;
          if (ICH === 'W') ISIGN = -ISIGN;
        }
      }
    }
    if (IERR < 0) return { deg: DEG, ierr: IERR };
    ii = ii + 1;
  }
  if (I > 20) return { deg: DEG, ierr: -8 };
  DEG = DEG + MIN / 60. + ISEC / 3600.;
  if (DEG > DMAX[latlon]) IERR = -9;
  if (latlon === 1 && DEG > 180.) DEG = DEG - 360.;
  DEG = DEG * ISIGN;
  return { deg: DEG, ierr: IERR };
}

const CITIES = ['BLACK ', 'black ', 'RED   ', 'red   ', 'BLUE  ', 'blue  '];
const SHADS = ['Black with shading  ', 'Red   with shading  ', 'Black  NO  shading  ',
  'Red    NO  shading  ', 'Shading, no contours', 'Bin color shading   ', 'Bin  B/W  shading   '];
function colortab(idx, color) {
  const colors = ['0=Blck', '1=Red ', '2=Grn ', '3=Yell', '4=Blue', '5=Magn', '6=Cyan', '7=Grey',
    '8=DGry', '9=Orng', 'A=Lgrn', 'B=Brwn', 'C=Lblu', 'D=Pink', 'E=LLbl', 'F=Whit'];
  const contours = ['0=BLCK', '1=RED ', '2=blck', '3=red ', '4=Shad', '5=Bin ', '6=bin '];
  const cities = ['0=BLCK', '1=blck', '2=RED ', '3=red ', '4=BLUE', '5=blue'];
  const tab = idx === 4 ? cities : idx === 6 ? contours : colors;
  for (const c of tab) if (color[0] === c[0]) return c;
  return 'Ignore';
}
// col_FMT: /DOS_col/ is never loaded (DOScolr/WINcolr are commented out
// in voacapl), so icolDOS() is always -1 and col_DOS() always 'Ignore'.
function colFmt(card, nextLine) {
  const color = Array(6).fill('\0'.repeat(6));
  let cityname = '\0'.repeat(12);
  let consumed = false;
  if (card[9] === ':') {
    const v = readFmt(card, '(5(a6,4x),a20)', 6);
    const colorNew = v.slice(0, 5), shading = v[5];
    color[0] = 'Ignore'; color[1] = 'Ignore'; color[2] = 'Ignore'; color[4] = 'Ignore';
    color[3] = 'Ignore';
    for (let i = 0; i < 6; i++) if (colorNew[3] === CITIES[i]) color[3] = String(i).padEnd(6);
    color[3] = colortab(4, color[3]);
    color[5] = 'Ignore';
    for (let i = 0; i < 7; i++) if (shading === SHADS[i]) color[5] = String(i).padEnd(6);
    color[5] = colortab(6, color[5]);
    const c2 = (nextLine ?? '').padEnd(80).slice(0, 80);
    consumed = true;
    const nchc = lcount(c2, 80);
    for (let i = nchc; i >= 1; i--) {
      const ich = c2[i - 1];
      if (ich === '/' || ich === '\\' || ich === ':') { cityname = c2.slice(i, nchc).padEnd(12).slice(0, 12); break; }
    }
  } else {
    const v = readFmt(card, '(6(a6,3x),a)', 7);
    for (let i = 0; i < 6; i++) color[i] = v[i];
    cityname = v[6].padEnd(12).slice(0, 12);
  }
  if (cityname[0] === ' ') cityname = 'receive.cty '.slice(0, 12);
  return { color, cityname, consumed };
}

// antfile_name(file,'UNIX'): squeeze blanks, first '\' -> '/'
function antfileName(file) {
  const f = rblankc(file);
  const i = f.indexOf('\\');
  return i >= 0 ? f.slice(0, i) + '/' + f.slice(i + 1) : f;
}

/**
 * AREAMAP(area='A', filename, 'voaareax', meth='c'): returns the deck texts
 * voaareax.da1..daN exactly as the Fortran writes them.
 */
export function areamap(voaText, filename, opts = {}) {
  const meth = opts.meth || 'c';
  const voacapDef = opts.voacapDef ?? 'COMMENT    Any VOACAP default cards may be placed in the file: VOACAP.DEF\nLINEMAX      55       number of lines-per-page\n';
  const CARDLEN = fmax(12 + MAX_AREA_MONTHS * 7, 90);
  const lines = voaText.replace(/\r/g, '').split('\n');
  if (lines.length && lines[lines.length - 1] === '') lines.pop();
  // COMMON /zantenna/ (static, zero bytes until read)
  const z = {
    color: Array(6).fill('\0'.repeat(6)), cityname: '\0'.repeat(12),
    nparms: 0, parms: Array(6).fill('\0'.repeat(6)), nlevels: new Array(6).fill(0),
    conlevels: [], ishades: [],
    tlatdeg: '\0'.repeat(10), tlondeg: '\0'.repeat(10), tname: '\0'.repeat(20),
    platdeg: '\0'.repeat(10), plondeg: '\0'.repeat(10), pname: '\0'.repeat(20),
    xmin: 0, xmax: 0, ymin: 0, ymax: 0, ngrid: 0, gridtype: 0, method: 0,
    montha: new Array(MAX_AREA_MONTHS + 1).fill(0), ssna: new Array(MAX_AREA_MONTHS + 1).fill(0),
    qindexa: new Array(MAX_AREA_MONTHS + 1).fill(0),
    ihour: new Array(MAX_AREA_MONTHS + 1).fill(0), Freq: new Array(MAX_AREA_MONTHS + 1).fill(0),
    noise: 0, amind: 0, xlufp: 0, rsn: 0, pmp: 0, dmpx: 0, fprob: [0, 0, 0, 0],
    design_freq: 0, beam_main: 0, TxPower: 0, rec_gain: 0, rec_bear: 0,
  };
  for (let i = 0; i <= 10; i++) { z.conlevels[i] = new Array(6).fill(0); z.ishades[i] = new Array(6).fill(0); }
  let model = '\0'.repeat(6), path = '\0'.repeat(5), npsl = 0, coeffs = '\0'.repeat(4);
  let cirafz = '      '.padEnd(30);
  let bandw = 0;                                // areamap local (static: zero)
  let recfile = '\0'.repeat(21), xmtrfile = '\0'.repeat(21);
  let li = 0;
  const next = () => (li < lines.length ? lines[li++] : null);
  for (;;) {
    const raw = next();
    if (raw === null) break;
    const card = raw.padEnd(CARDLEN).slice(0, CARDLEN);
    const key = card.slice(0, 10);
    if (key === 'Model    :') model = card.slice(10, 16);
    else if (key === 'Colors   :') {
      const alf = card.slice(10, 90);
      const r = colFmt(alf, lines[li]);
      if (r.consumed) li++;
      z.color = r.color; z.cityname = r.cityname;
    } else if (key === 'Nparms   :') {
      z.nparms = readFmt(card.slice(10, 15), '(i5)', 1)[0];
      for (let i = 1; i <= 5; i++) {
        z.parms[i] = '      '; z.nlevels[i] = 0;
        for (let j = 1; j <= 10; j++) { z.conlevels[j][i] = -1; z.ishades[j][i] = -1; }
      }
      for (let i = 1; i <= z.nparms; i++) {
        const l = (next() ?? '').padEnd(CARDLEN);
        // format(10x,a,i4,10(i3,1x,f7.2)): reads nlevels first, then pairs
        const head = readFmt(l, '(10x,a6,i4)', 2);
        z.parms[i] = head[0]; z.nlevels[i] = head[1];
        if (z.nlevels[i] > 0) {
          const v = readFmt(l, '(10x,a6,i4,10(i3,1x,f7.2))', 2 + 2 * z.nlevels[i]);
          for (let j = 1; j <= z.nlevels[i]; j++) { z.ishades[j][i] = v[2 * j]; z.conlevels[j][i] = v[2 * j + 1]; }
        }
      }
    } else if (key === 'Transmit :' || key === 'Receive  :') {
      z.tlatdeg = card.slice(10, 20); z.tlondeg = card.slice(20, 30); z.tname = card.slice(30, 50);
      path = card.slice(51, 56);
      if (path[0] === 'L') { path = 'Long '; npsl = 1; } else { path = 'Short'; npsl = 0; }
    } else if (key === 'Pcenter  :') {
      z.platdeg = card.slice(10, 20); z.plondeg = card.slice(20, 30); z.pname = card.slice(30, 50);
    } else if (key === 'Area     :') {
      [z.xmin, z.xmax, z.ymin, z.ymax] = readFmt(card.slice(10, 50), '(4f10.1)', 4);
    } else if (key === 'Gridsize :') {
      [z.ngrid, z.gridtype] = readFmt(card.slice(10, 20), '(2i5)', 2);
    } else if (key === 'Method   :') {
      z.method = readFmt(card.slice(10, 15), '(i5)', 1)[0];
    } else if (key === 'Coeffs   :') {
      coeffs = card.slice(10, 14);
    } else if (key === 'Months   :') {
      const v = readFmt(card, `(10x,${MAX_AREA_MONTHS}f7.2)`, MAX_AREA_MONTHS);
      for (let i = 1; i <= MAX_AREA_MONTHS; i++) {
        z.montha[i] = v[i - 1];
        if (z.montha[i] > 0. && z.montha[i] < 1.) z.montha[i] = z.montha[i] * 100.;
      }
    } else if (key === 'Ssns     :') {
      readFmt(card, `(10x,${MAX_AREA_MONTHS}I7)`, MAX_AREA_MONTHS).forEach((v, k) => { z.ssna[k + 1] = v; });
    } else if (key === 'Qindexs  :') {
      // qindexa is REAL (ficearea.hdr) but read with I7: libgfortran aborts the run
      throw new FortranRuntimeError('Expected INTEGER for item 1 in formatted transfer, got REAL');
    } else if (key === 'Hours    :') {
      readFmt(card, `(10x,${MAX_AREA_MONTHS}I7)`, MAX_AREA_MONTHS).forEach((v, k) => { z.ihour[k + 1] = v; });
    } else if (key === 'Freqs    :') {
      readFmt(card, `(10x,${MAX_AREA_MONTHS}f7.3)`, MAX_AREA_MONTHS).forEach((v, k) => { z.Freq[k + 1] = v; });
    } else if (key === 'System   :') {
      if (model === 'ICEPAC' || model === 'VOACAP') {
        [z.noise, z.amind, z.xlufp, z.rsn, z.pmp, z.dmpx] = readFmt(card, '(10x,i5,f10.3,2i5,2f10.3)', 6);
      } else if (model === 'REC533') {
        [z.noise, z.amind, z.xlufp, z.rsn, bandw] = readFmt(card, '(10x,i5,f10.3,2i5,i10)', 5);
      }
    } else if (key === 'Fprob    :') {
      z.fprob = readFmt(card, '(10x,4f5.2)', 4);
    } else if (key === 'Rec Ants :') {
      [recfile, z.rec_gain, z.rec_bear] = readFmt(card, '(10x,1x,a21,1x,7x,2f6.1)', 3);
    } else if (key === 'Tx Ants  :') {
      [xmtrfile, z.design_freq, z.beam_main, z.TxPower] = readFmt(card, '(10x,1x,a21,1x,f7.3,f6.1,1x,f10.4)', 4);
    } else if (key === 'Zones    :') {
      cirafz = card.slice(10, 40);              // CIRAF zones: the receiver becomes the transmitter
      z.platdeg = z.tlatdeg; z.plondeg = z.tlondeg; z.pname = z.tname;
    }
  }
  const layers = [];
  for (let i = 0; i < 6; i++) {
    const ich = z.color[i][0];
    layers.push(ich >= '0' && ich <= '9' ? ich.charCodeAt(0) - 48 : -1);
  }
  const deg = (s, ll) => chardeg(rblankc(s), ll).deg;
  const tlat = deg(z.tlatdeg, 0), tlon = deg(z.tlondeg, 1), plat = deg(z.platdeg, 0), plon = deg(z.plondeg, 1);
  let nmonths;
  for (nmonths = 1; nmonths <= MAX_AREA_MONTHS; nmonths++) if (z.montha[nmonths] === 0) break;
  nmonths = nmonths - 1;
  if (meth === 'm') {
    nmonths = 1;                                // only 1 plot for map only
    model = '      ';                           // map only, no calculation model
  }
  const VI = model === 'VOACAP' || model === 'ICEPAC';
  const fname64 = filename.padEnd(64);
  const defLines = voacapDef.replace(/\r/g, '').split('\n');
  if (defLines.length && defLines[defLines.length - 1] === '') defLines.pop();
  const decks = [];
  let L = [];
  try {
    for (let ii = 1; ii <= nmonths; ii++) {
      L = [];
      areamapDeck(ii);
    }
  } catch (e) {
    // a run-time error aborts voacapl here; the .daN files written so far stay
    if (e instanceof FortranRuntimeError) e.decks = [...decks, ...(L.length ? [L.join('\n') + '\n'] : [])];
    throw e;
  }
  return decks;

  function areamapDeck(ii) {
    const W = (spec, ...items) => L.push(...fmt(spec, ...items));
    W("('COMMENT   ',a6,4x,a)", model, fname64);
    if (cirafz.slice(0, 10) === ' '.repeat(10)) {               // normal area
      W("('COMMENT   ',6i5,1x,a,/,'COMMENT   ',2f10.4,1x,a20,1x,f6.1,1x,a,/'AREA      ',2f10.4,4f10.2,3i5)",
        ...layers, z.cityname, tlat, tlon, z.tname, z.beam_main, path, plat, plon,
        z.xmin, z.xmax, z.ymin, z.ymax, z.ngrid, z.ngrid, z.gridtype);
      if (meth === 'm') { decks.push(L.join('\n') + '\n'); return; }   // don't output model info
      W("('COMMENT   Parameters:',i5)", z.nparms);
      for (let i = 1; i <= z.nparms; i++) {
        const pairs = [];
        for (let j = 1; j <= z.nlevels[i]; j++) pairs.push(z.ishades[j][i], z.conlevels[j][i]);
        W("('COMMENT   ',a,i4,10(i2,1h=,f7.2))", z.parms[i], z.nlevels[i], ...pairs);
      }
    } else {
      W("('COMMENT   ',2f10.4,1x,a20,1x,f6.1,1x,a,/'ZONES     ',a)", tlat, tlon, z.tname, z.beam_main, path, cirafz);
    }
    if (VI) {                                   // copy defaults from VOACAP.DEF
      for (const d of defLines) {
        const alf = d.padEnd(80).slice(0, 80);
        L.push(alf.slice(0, lcount(alf, 80)));
      }
    }
    W('(10hCOEFFS    ,a)', coeffs);
    W("('TIME      ',4i5)", z.ihour[ii], z.ihour[ii], 1, 1);
    if (VI) W("('MONTH     ',i5,f5.2)", 1993, z.montha[ii]);
    else W("('MONTH     ',2i5)", 1993, ftrunc(z.montha[ii]));
    if (model === 'VOACAP' || model === 'REC533') W("('SUNSPOT   ',f5.0,f5.2)", z.ssna[ii]);
    else if (model === 'ICEPAC') W("('SUNSPOT   ',f5.0,f5.2)", z.ssna[ii], z.qindexa[ii]);
    const areafreqs = getfreqs(z.Freq[ii], opts.areafreq);
    if (model === 'VOACAP') W('(11hFREQUENCY $,11f6.3)', ...areafreqs);
    else if (model === 'ICEPAC') W('(10hFREQUENCY ,11f5.2)', ...areafreqs);
    else W('(10hFREQ      ,10f7.3)', ...areafreqs);
    const tlatd = tlat, tns = tlatd < 0. ? 'S' : 'N';
    let tlond = tlon;
    if (tlond > 180.) tlond = tlond - 360.;
    const tew = tlond < 0. ? 'W' : 'E';
    const platd = plat, pns = platd < 0. ? 'S' : 'N';
    let plond = plon;
    if (plond > 180.) plond = plond - 360.;
    const pew = plond < 0. ? 'W' : 'E';
    if (VI) {
      W("('LABEL     ',2a20)", z.tname, z.pname);
      W("('CIRCUIT   ',f5.2,a1,3(f9.2,a1),2x,a1,1x,i5)", Math.abs(tlatd), tns, Math.abs(tlond), tew,
        Math.abs(platd), pns, Math.abs(plond), pew, path[0], npsl);
    } else if (model === 'REC533') {
      const f107 = '(a10,a20,f7.2,a1,f10.2,a1,2x,a1,5x,1hD)';
      W(f107, 'TRANS     ', z.tname, Math.abs(tlatd), tns, Math.abs(tlond), tew, path[0]);
      W(f107, 'RECVR     ', z.pname, Math.abs(platd), pns, Math.abs(plond), pew, path[0]);
    }
    let xnoise = z.noise;
    if (z.noise >= 1 && z.noise <= 6) xnoise = -z.noise;
    if (model === 'REC533') W("('SYSTEM    ',f10.4,f5.2,i5,f5.1)", 1., z.amind, 0, 0.);
    else W("('SYSTEM    ',2f5.0,f5.2,f5.0,f5.1,2f5.2)", 1., xnoise, z.amind, z.xlufp, z.rsn, z.pmp, z.dmpx);
    if (model === 'REC533') {
      let nnoise = z.noise;
      if (nnoise >= 1 && nnoise <= 6) nnoise = -nnoise;      // noise category
      W("('NOIS      ',4i5)", -nnoise, bandw, z.rsn, z.xlufp);
    }
    if (VI) W("('FPROB     ',4f5.2)", ...z.fprob);
    xmtrfile = antfileName(xmtrfile);
    let beamAlf = w1('(f5.1)', z.beam_main);
    if (beamAlf === '*****') beamAlf = w1('(f5.0)', z.beam_main);
    W("('ANTENNA   ',4i5,f10.3,1h[,a21,1h],a5,f10.4)", 1, 1, 2, 30, z.design_freq, xmtrfile, beamAlf, z.TxPower);
    recfile = antfileName(recfile);
    W("('ANTENNA   ',4i5,f10.3,1h[,a21,1h],f5.1,f10.4)", 2, 2, 2, 30, 0., recfile, z.rec_bear, z.rec_gain);
    W("('METHOD    ',2i5)", 100 + z.method, 0);
    L.push('EXECUTE');
    L.push('QUIT');
    decks.push(L.join('\n') + '\n');
  }
}

// GETFREQS: a frequency <= 0.5 MHz asks for the list in areafreq.dat
// (list-directed, 11 values).  voacapl looks in the run directory, then at
// root_directory//'database/...' which lacks a separator and never exists;
// opts.areafreq is the run directory's file, if any.
function getfreqs(Freq, areafreq) {
  if (Freq > .5 || areafreq == null) return [Freq];
  const toks = areafreq.replace(/\r/g, '').split(/[\s,]+/).filter((t) => t !== '');
  if (toks.some((t) => !/^[+-]?(\d+\.?\d*|\.\d+)([eEdD][+-]?\d+)?$/.test(t))) {
    throw new Error('areafreq.dat: only plain numbers are supported (list-directed read)');
  }
  if (toks.length < 11) throw new FortranRuntimeError('End of file');
  const v = toks.slice(0, 11).map((t) => parseFloat(t.replace(/[dD]/, 'e')));
  let nfreqs = 1;
  for (let i = 1; i <= 11; i++) if (v[i - 1] > 0.) nfreqs = i;
  return v.slice(0, nfreqs);
}

// ================================================================== HFAREA
export function hfarea(C) {
  const S = C.S, K = S.CONTRL, D = S.DON, T = S.TIME, F = S.FRQ, ION = S.ION, MUF = S.MUFS;
  const G = S.RGRID, AN = S.CANTENNA;
  const D2R = .01745329;                      // local DATA, not /CON/ D2R
  const areach = S.CAREACH.AREACH;
  S.FILES.LUI = S.FILES.LU5;
  S.FILES.LUO = S.FILES.LU6;
  S.SSP.MONTH = K.MONTHS[1];
  D.SSN = K.SUNSP[1];
  I.redmap(C, D.SSN, S.SSP.MONTH);
  C.dumpck('REDMAP', S.SSP.MONTH, 0, 0);
  S.CDAY.IDAY = S.CDAILY.IDAILY[1];
  if (S.CDAY.IDAY !== 0) I.redaily(C, D.SSN, S.SSP.MONTH, S.CDAY.IDAY);
  let nf;
  for (nf = 1; nf <= 11; nf++) if (F.FREL[nf] === 0.) break;
  S.TON.NF = nf - 1;
  outarea(C, -G.NX, -G.NY);
  D.TLAT = D.TLATD * D2R;
  D.TLONG = D.TLONGD * D2R;
  D.RLAT = D.RLATD * D2R;
  D.RLONG = D.RLONGD * D2R;
  if (areach === 'I') {
    D.RLAT = D.TLAT; D.RLONG = D.TLONG; D.RLATD = D.TLATD; D.RLONGD = D.TLONGD;
  }
  const M = S.SSP.MONTH;
  for (let IY = 1; IY <= G.NY; IY++) {
    for (let IX = 1; IX <= G.NX; IX++) {
      if (areach !== 'I') {
        [D.RLONGD, D.RLATD] = gridxy(C, IX, IY);
        if (Math.abs(D.RLATD - D.TLATD) < .05 && Math.abs(D.RLONGD - D.TLONGD) <= .05) {
          D.RLONGD = D.TLONGD + .05;
          if (D.RLONGD >= 360.) D.RLONGD = D.RLONGD - 360.;
        }
        if (Math.abs(D.RLATD) > 89.9) D.RLONGD = 0.;
        D.RLONG = D.RLONGD * D2R;
        D.RLAT = D.RLATD * D2R;
      } else {
        [D.TLONGD, D.TLATD] = gridxy(C, IX, IY);
        if (Math.abs(D.TLATD - D.RLAT / D2R) < .05 && Math.abs(D.TLONGD - D.RLONG / D2R) <= .05) {
          D.TLONGD = D.RLONG / D2R + .05;
          if (D.TLONGD >= 360.) D.TLONGD = D.TLONGD - 360.;
        }
        if (Math.abs(D.TLATD) > 89.9) D.TLONGD = 0.;
        D.TLONG = D.TLONGD * D2R;
        D.TLAT = D.TLATD * D2R;
        AN.BEAMMAIN[1] = dazel0(D.TLATD, D.TLONGD, D.RLATD, D.RLONGD).az;
      }
      for (let i = 1; i <= 24; i++) MUF.ALLMUF[i] = -1.;
      I.geom(C); C.dumpck('GEOM', M, IX, IY);
      I.sang(C); C.dumpck('SANG', M, IX, IY);
      I.setout(C); C.dumpck('SETOUT', M, IX, IY);
      const JT = ION.IHRO;
      T.JTX = JT;
      I.geotim(C, JT); C.dumpck('GEOTIM', M, IX, IY);
      I.virtim(C); C.dumpck('VIRTIM', M, IX, IY);
      I.timvar(C); C.dumpck('TIMVAR', M, IX, IY);
      I.f2var(C); C.dumpck('F2VAR', M, IX, IY);
      I.esind(C); C.dumpck('ESIND', M, IX, IY);
      I.ionset(C); C.dumpck('IONSET', M, IX, IY);
      MU.curmuf(C); C.dumpck('CURMUF', M, IX, IY);
      F.FREL[12] = MUF.ALLMUF[T.IT];
      let IPFG;
      if (ION.METHOD === 22 || ION.METHOD === 25 || K.MSPEC === 125) IPFG = 100;
      else if (ION.METHOD === 21) IPFG = K.MSPEC === 121 ? 100 : 200;
      else {
        IPFG = 100;
        if (K.MSPEC !== 121 && D.GCDKM > S.LPATH.GCDLNG) IPFG = 200;
        if (D.GCDKM > S.LPATH.GCDLNG) IPFG = 200;
      }
      LF.luffy(C, IPFG); C.dumpck('LUFFY', M, IX, IY);
      LF.setluf(C); C.dumpck('SETLUF', M, IX, IY);
      outarea(C, IX, IY); C.dumpck('OUTAREA', M, IX, IY);
    }
  }
}

// ================================================================== HFCIRAF
// The ZONES card's area run: one path per CIRAF test point (hfciraf.for).
// Unlike HFAREA it keeps the CIRCUIT transmitter and the point's longitude
// as given (no +360), and decides long path on GCDKM .GE. GCDLNG.
export function hfciraf(C) {
  const S = C.S, K = S.CONTRL, D = S.DON, T = S.TIME, F = S.FRQ, ION = S.ION, MUF = S.MUFS;
  const CI = S.CCIRAF, TP = S.CCIRAF_TP;
  S.FILES.LUI = S.FILES.LU5;
  S.FILES.LUO = S.FILES.LU6;
  S.SSP.MONTH = K.MONTHS[1];
  D.SSN = K.SUNSP[1];
  I.redmap(C, D.SSN, S.SSP.MONTH);
  S.CDAY.IDAY = S.CDAILY.IDAILY[1];
  if (S.CDAY.IDAY !== 0) I.redaily(C, D.SSN, S.SSP.MONTH, S.CDAY.IDAY);
  let nf;
  for (nf = 1; nf <= 11; nf++) if (F.FREL[nf] === 0.) break;
  S.TON.NF = nf - 1;
  outarea(C, -TP.NTP, 0, true);
  for (let itp = 1; itp <= TP.NTP; itp++) {
    const jtp = itp <= 911 ? TP.IDX_TP[itp] : C.cirafIdx[itp - 1];
    D.RLONGD = CI.CIRAF_LON[jtp];
    D.RLATD = CI.CIRAF_LAT[jtp];
    if (Math.abs(D.RLATD - D.TLATD) < .05 && Math.abs(D.RLONGD - D.TLONGD) <= .05) D.RLONGD = D.TLONGD + .05;
    for (let i = 1; i <= 24; i++) MUF.ALLMUF[i] = -1.;
    I.geom(C);
    I.sang(C);
    I.setout(C);
    const JT = ION.IHRO;
    T.JTX = JT;
    I.geotim(C, JT);
    I.virtim(C);
    I.timvar(C);
    I.f2var(C);
    I.esind(C);
    I.ionset(C);
    MU.curmuf(C);
    F.FREL[12] = MUF.ALLMUF[T.IT];
    let IPFG;
    if (ION.METHOD === 22 || ION.METHOD === 25 || K.MSPEC === 125) IPFG = 100;
    else if (ION.METHOD === 21) IPFG = K.MSPEC === 121 ? 100 : 200;
    else {
      IPFG = 100;
      if (K.MSPEC !== 121 && D.GCDKM >= S.LPATH.GCDLNG) IPFG = 200;
    }
    LF.luffy(C, IPFG);
    LF.setluf(C);
    outarea(C, itp, jtp, true);
  }
}

// ================================================================== GRIDXY / DAZEL1
function gridxy(C, IX, IY) {
  const G = C.S.RGRID, Z = C.S.AZEL;
  const X = G.XMIN + (IX - 1) * (G.XMAX - G.XMIN) / (G.NX - 1);
  const Y = G.YYMIN + (IY - 1) * (G.YMAX - G.YYMIN) / (G.NY - 1);
  let RLONG, RLAT;
  if (G.IPROJ !== 7) { RLONG = X; RLAT = Y; }
  else {
    Z.ZTLAT = G.PLAT;
    Z.ZTLON = G.PLON;
    if (X !== 0. || Y !== 0.) {
      Z.ZTAZ = 90. - libm.atan2(Y, X) / .0174533;
      if (Z.ZTAZ < 0.) Z.ZTAZ = Z.ZTAZ + 360.;
      Z.ZDGC = Math.sqrt(X * X + Y * Y);
      Z.ZTHT = 0.;
      Z.ZRHT = 0.;
      dazel1(C);
      RLONG = Z.ZRLON;
      RLAT = Z.ZRLAT;
    } else { RLAT = G.PLAT; RLONG = G.PLON; }
  }
  if (RLONG < 0.) RLONG = RLONG + 360.;
  return [RLONG, RLAT];
}

function dazel1(C) {
  const Z = C.S.AZEL;
  const PI = 3.141592653589793238462643, RERTH = 6370.0, DTOR = 0.01745329252, RTOD = 57.29577951;
  const TLATR = Z.ZTLAT * DTOR;
  const TAZR = Z.ZTAZ * DTOR;
  let GC = Z.ZDGC / RERTH;
  const COLAT = PI / 2.0 - TLATR;
  const COSCO = libm.cos(COLAT), SINCO = libm.sin(COLAT);
  const COSGC = libm.cos(GC), SINGC = libm.sin(GC);
  const COSB = COSCO * COSGC + SINCO * SINGC * libm.cos(TAZR);
  let ARG = fmax(0.0, (1.0 - COSB * COSB));
  const B = libm.atan2(Math.sqrt(ARG), COSB);
  const ARC = (COSGC - COSCO * COSB) / (SINCO * libm.sin(B));
  ARG = fmax(0.0, (1.0 - ARC * ARC));
  const RDLON = libm.atan2(Math.sqrt(ARG), ARC);
  Z.ZRLAT = (PI / 2.0 - Math.abs(B)) * RTOD;
  const DRLAT = Z.ZRLAT;
  Z.ZRLAT = sign(DRLAT, COSB);
  Z.ZRLON = Z.ZTLON + (Math.abs(RDLON) * RTOD);
  if (Z.ZTAZ > 180) Z.ZRLON = Z.ZTLON - (Math.abs(RDLON) * RTOD);
  const THTS = Z.ZTHT * 1.0E-3, RHTS = Z.ZRHT * 1.0E-3;
  const DELHT = RHTS - THTS;
  let SGC = libm.sin(0.5 * GC);
  const D = Math.sqrt(DELHT * DELHT + 4.0 * (RERTH + THTS) * (RERTH + RHTS) * SGC * SGC);
  let AHT, BHT;
  if (DELHT >= 0) { AHT = RHTS; BHT = THTS; } else { AHT = THTS; BHT = RHTS; }
  let SAELV = 0.5 * (D * D + Math.abs(DELHT) * (RERTH + AHT + RERTH + BHT)) / (D * (RERTH + AHT));
  ARG = fmax(0.0001, (1.0 - SAELV * SAELV));
  let AELV = libm.atan2(SAELV, Math.sqrt(ARG));
  const BELV = (AELV - GC) * RTOD;
  AELV = -AELV * RTOD;
  const R4THD = RERTH * 4.0 / 3.0;
  GC = 0.75 * GC;
  SGC = libm.sin(0.5 * GC);
  const P = 2.0 * SGC * SGC;
  const AALT = R4THD + AHT, BALT = R4THD + BHT;
  const DA = Math.sqrt(DELHT * DELHT + 2.0 * AALT * BALT * P);
  SAELV = 0.5 * (DA * DA + Math.abs(DELHT) * (AALT + BALT)) / (DA * AALT);
  ARG = fmax(0.0001, (1.0 - SAELV * SAELV));
  let ATAKOF = libm.atan(SAELV / Math.sqrt(ARG));
  const BTAKOF = (ATAKOF - GC) * RTOD;
  ATAKOF = -ATAKOF * RTOD;
  if (DELHT - 0.0 < 0) { Z.ZTELV = AELV; Z.ZRELV = BELV; Z.ZTAKOF = ATAKOF; Z.ZRAKOF = BTAKOF; }
  else { Z.ZTELV = BELV; Z.ZRELV = AELV; Z.ZTAKOF = BTAKOF; Z.ZRAKOF = ATAKOF; }
}

// ================================================================== OUTAREA
function xlimit6(x, i) {
  const xmin = [0, -999.9, -99.99, -9.999, -.9999], xmax = [0, 9999.9, 999.99, 99.999, 9.9999];
  let r = x;
  if (x < xmin[i]) r = xmin[i];
  if (x > xmax[i]) r = xmax[i];
  return r;
}
function dayinterp(snr, snrx) {
  if (snrx > snr[1]) return 0.;
  for (let i = 1; i <= 10; i++) {
    if (snrx <= snr[i] && snrx >= snr[i + 1]) return ((i - 1) + (snr[i] - snrx) / (snr[i] - snr[i + 1])) / 10.;
  }
  return 1.;
}
export function pwrcut(snr50, snr_lw, snr_up, SNR88, SNR91) {
  const fact = [0, 1.28, .84, .525, .255];
  const snr = new Float64Array(12);
  const std_lw = snr_lw / 1.28;
  snr[11] = snr50 - fact[1] * std_lw * 2.;
  snr[10] = snr50 - fact[1] * std_lw;
  snr[9] = snr50 - fact[2] * std_lw;
  snr[8] = snr50 - fact[3] * std_lw;
  snr[7] = snr50 - fact[4] * std_lw;
  snr[6] = snr50;
  const std_up = snr_up / 1.28;
  snr[5] = snr50 + fact[4] * std_up;
  snr[4] = snr50 + fact[3] * std_up;
  snr[3] = snr50 + fact[2] * std_up;
  snr[2] = snr50 + fact[1] * std_up;
  snr[1] = snr50 + fact[1] * std_up * 2.;
  const day3dB = dayinterp(snr, SNR88);
  const day6dB = dayinterp(snr, SNR91);
  return 1. - (1. - day3dB) - (day3dB - day6dB) / 2. - day6dB / 4.;
}
export function txpwr(P) {
  let alf;
  if (P >= 10.) alf = w1('(f8.2,2hkW)', P);
  if (P >= 1. && P < 10.) alf = w1('(f8.4,2hkW)', P);
  if (P < 1.) alf = w1('(f8.4,1hW)', P * 1000.);
  alf = (alf ?? '').padEnd(10).slice(0, 10);
  let s = alf.replace(/ /g, '');
  let nch = s.length;
  alf = s.padEnd(10);
  const sub = (a, b) => alf.slice(a - 1, b);
  const put = (a, b, t) => { alf = alf.slice(0, a - 1) + t + alf.slice(b); };
  for (;;) {
    const alft = alf;
    if (sub(nch - 1, nch) === '0W') put(nch - 1, nch, 'W ');
    if (sub(nch - 2, nch) === '0kW') put(nch - 2, nch, 'kW ');
    if (alft === alf) break;
    nch = nch - 1;
  }
  if (sub(nch - 1, nch) === '.W') { put(nch - 1, nch, 'W '); nch = nch - 1; }
  else if (sub(nch - 2, nch) === '.kW') { put(nch - 2, nch, 'kW '); nch = nch - 1; }
  if (alf[0] === 'W') { alf = '0W'.padEnd(10); nch = 2; }
  return { alf, nch };
}
// SQUEEZ: squeeze runs of blanks to one (within lcount)
function squeez(alf, maxch) {
  let nch = lcount(alf, maxch);
  for (;;) {
    const idx = alf.slice(0, nch).indexOf('  ') + 1;
    if (idx === 0) return alf;
    const nn = nch - idx - 1;
    const tmp = (alf.slice(idx + 1, nch) + ' ').slice(0, nn);
    alf = alf.slice(0, idx) + tmp.padEnd(nch - idx) + alf.slice(nch);
    nch = nch - 1;
  }
}

// OUTAREA; ciraf = OUTCIRAF (outciraf.for): 23 columns (no ANGLER), the
// point's latitude/longitude as computed, |beam| in the label
function outarea(C, ix, iy, ciraf = false) {
  const S = C.S, SO = S.SON, F = S.FRQ, D = S.DON, G = S.RGRID, AL = S.ALPHA, AN = S.CANTENNA;
  const nf = S.TON.NF;
  const put = (spec, ...items) => C.units[S.FILES.LUO].lines.push(...fmt(spec, ...items));
  if (ix >= 0) {
    const alfs = [];
    alfs[1] = w1('(f6.2)', F.FREL[12]);
    if (S.CONTRL.JLONG < 0) alfs[2] = w1('(2x,i2,a2)', SO.NHP[1], AL.MODE[1]);
    else alfs[2] = w1('(2x,a2,a2)', AL.MODE[1], AL.MODER[1]);
    const SNXX = S.SNCOM.SNXX;
    for (let i = 2; i <= nf; i++) {
      if (SO.DBU[i] > SO.DBU[1]) SO.DBU[1] = SO.DBU[i];
      if (SO.DBW[i] > SO.DBW[1]) SO.DBW[1] = SO.DBW[i];
      if (SO.SNDB[i] > SO.SNDB[1]) SO.SNDB[1] = SO.SNDB[i];
      if (SO.RELIAB[i] > SO.RELIAB[1]) SO.RELIAB[1] = SO.RELIAB[i];
      if (SO.SPROB[i] > SO.SPROB[1]) SO.SPROB[1] = SO.SPROB[i];
      if (SNXX[i] > SNXX[1]) SNXX[1] = SNXX[i];
    }
    const power_cut = pwrcut(SO.SNDB[1], SO.SNRLW[1], SO.SNRUP[1], 88., 91.);
    const f62 = (v) => w1('(f6.2)', xlimit6(v, 2)), f61 = (v) => w1('(f6.1)', xlimit6(v, 1)), f63 = (v) => w1('(f6.3)', xlimit6(v, 3));
    alfs[3] = f62(SO.ANGLE[1]);
    alfs[4] = f62(SO.DELAY[1]);
    alfs[5] = f61(SO.VHIGH[1]);
    alfs[6] = f63(SO.CPROB[1]);
    alfs[7] = f61(SO.DBLOS[1]);
    alfs[8] = f61(SO.DBU[1]);
    alfs[9] = f61(SO.DBW[1]);
    alfs[10] = f61(SO.XNYNOIS[1] + SO.RNEFF[1]);
    alfs[11] = f61(SO.SNDB[1]);
    alfs[12] = f61(SO.SNPR[1]);
    alfs[13] = f63(SO.RELIAB[1]);
    alfs[14] = f63(SO.PROBMP[1]);
    alfs[15] = f63(SO.SPROB[1]);
    alfs[16] = f62(S.CGAINS.GAINT[1]);
    alfs[17] = f62(S.CGAINS.GAINR[1]);
    alfs[18] = f61(SNXX[1]);
    alfs[19] = f62(S.DUDL_NOIS.DU_NOIS[1]);
    alfs[20] = f62(S.DUDL_NOIS.DL_NOIS[1]);
    alfs[21] = f62(SO.DBLOSL[1]);
    alfs[22] = f62(SO.DBLOSU[1]);
    alfs[23] = f63(power_cut);
    if (ciraf) {
      if (nf === 1) put('(2i3,2f10.4,23a6)', ix, iy, D.RLATD, D.RLONGD, ...alfs.slice(1));
      else put('(2i3,2f10.4,23a6)', ix, iy, D.RLATD, D.RLONGD, alfs[1], alfs[8], alfs[9], alfs[11], alfs[13], alfs[15], alfs[18]);
      return;
    }
    let angr = SO.ANGLER[1];
    if (angr <= 0.) angr = SO.ANGLE[1];
    alfs[24] = f62(angr);
    let xlatd, xlongd;
    if (S.CAREACH.AREACH === 'A') { xlatd = D.RLATD; xlongd = D.RLONGD; }
    else { xlatd = D.TLATD; xlongd = D.TLONGD; }
    if (G.IPROJ !== 7 && G.XMIN < 0.) {
      if (ix === 1 || xlongd > 180.) xlongd = xlongd - 360.;
    }
    if (xlongd < -359.) xlongd = 0.;
    if (nf === 1) put('(2i3,2f10.4,24a6)', ix, iy, xlatd, xlongd, ...alfs.slice(1));
    else put('(2i3,2f10.4,23a6)', ix, iy, xlatd, xlongd, alfs[1], alfs[8], alfs[9], alfs[11], alfs[13], alfs[15], alfs[18]);
    return;
  }
  // header
  put("('VOACAPL Version',1x,a8)", C.versn);
  const path = S.ION.NPSL !== 0 ? '/Long' : '     ';
  const itr = 1;
  const { alf: alfPwr, nch: nchp } = txpwr(S.PANTENNA.PWRKW[itr]);
  let daily = '   ';
  if (S.CDAILY.IDAILY[1] !== 0) daily = w1('(1h.,i2.2)', S.CDAILY.IDAILY[1]);
  let islew = 0;
  const afile = AN.ANTFILE[itr].padEnd(24).slice(0, 24);
  const ncha = lcount(afile, 24);
  const slew = afile.slice(ncha - 4, ncha);
  if (slew.slice(0, 2) === '.m' || slew.slice(0, 2) === '.p') {
    const t = slew.slice(2, 4);
    if (/^ *[+-]?\d* *$/.test(t)) {
      islew = t.trim() === '' ? 0 : parseInt(t, 10);
      if (slew[1] === 'm') islew = -islew;
    }
  }
  let antbear;
  if (islew === 0) antbear = w1('(i3,3hdeg)', ciraf ? Math.abs(nint(AN.BEAMMAIN[itr])) : nint(AN.BEAMMAIN[itr]));
  else {
    let mainbeam = nint(AN.BEAMMAIN[itr]) + islew;
    if (mainbeam < 0) mainbeam = mainbeam + 360;
    antbear = w1('(1h(,i3,1h,,i3,4h)deg)', mainbeam, islew);
  }
  antbear = antbear.padEnd(12).slice(0, 12);
  const K = S.CONTRL;
  let label;
  if (nf === 1) {
    label = w1("(2a10,1h[,a10,2h] ,a,1x,a,i3.2,'ut',f7.3,'MHz ',2a3,i4,'ssn',a)",
      AL.ITRAN[1], AL.ITRAN[2], AN.ANTNAME[itr].slice(0, 10), alfPwr.slice(0, nchp),
      antbear, S.CHOURS.IHOURS[1], F.FREL[1], AL.IMON[K.MONTHS[1]], daily, nint(K.SUNSP[1]), path);
  } else {
    label = w1("(2a10,1h[,a10,2h] ,a,1x,a,i3.2,'ut',i3,'Freqs ',2a3,i4,'ssn',a)",
      AL.ITRAN[1], AL.ITRAN[2], AN.ANTNAME[itr].slice(0, 10), alfPwr.slice(0, nchp),
      antbear, S.CHOURS.IHOURS[1], nf, AL.IMON[K.MONTHS[1]], daily, nint(K.SUNSP[1]), path);
  }
  if (label.length > 90) throw new Error('OUTAREA label longer than 90 (Fortran end-of-record)');
  label = squeez(label.padEnd(90), 90);
  const nch = lcount(label, 90);
  if (S.CPROGRESS.IAREA_BATCH !== 0) S.CPROGRESS.ALF_LABEL = label.slice(0, 80);
  C.units[S.FILES.LUO].lines.push(label.slice(0, nch));
  if (nf === 1) {
    put("(2i3,'  Latitude Longitude','   MUF  MODE ANGLE DELAY VHITE MUFda  LOSS','   DBU  SDBW  NDBW   SNR RPWRG   REL MPROB',' SPROB TGAIN RGAIN SNRxx    DU    DL SIGLW SIGUP PWRCT'" + (ciraf ? ')' : ",'ANGLER')"), -ix, -iy);
  } else {
    put("(2i3,'  Latitude Longitude','   MUF   DBU  SDBW   SNR   REL SPROB SNRxx')", -ix, -iy);
  }
}
