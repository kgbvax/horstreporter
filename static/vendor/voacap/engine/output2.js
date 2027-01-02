// Remaining printed-output methods: OUTPAR (1), OUTION/IONPLT (2),
// NOMMUF+OUTMUF (3, 26), OUTGPH/SETGPH/GPHBOD (4-6, 8-11, 27-29),
// OUTLAY (7), OUTANT (13-15), OUTTAB/TABBOD (24), OUTALL (25).
// Run-time FORMAT strings are assembled exactly as the Fortran does (arrays
// of CHARACTER*6 pieces concatenated; columns patched with internal WRITEs).
import { fmt, ftrunc, nint, fmax, fmin, aif } from './fortran.js';
import { outtop } from './output.js';
import { lecden } from './muf.js';
import { genion } from './modes.js';
import * as libm from './libm.js';

function put(C, spec, ...items) {
  C.units[C.S.FILES.LUO].lines.push(...fmt(spec, ...items));
}
const k3 = (i, k) => i + 3 * (k - 1);          // (3,5) arrays
const k30 = (i, k) => i + 30 * (k - 1);        // (30,5) arrays

// ------------------------------------------------------------------ OUTPAR
export function outpar(C) {
  const S = C.S, O = S.OUTPRT, R = S.RON, G = S.GEOG, MF = S.MFAC, L = S.OUTLAB, ES = S.ES;
  const R2D = S.CON.R2D;
  for (let K = 1; K <= R.KM; K++) {
    O.LINES = O.LINES + 1;
    if (O.LINES - O.LINMAX > 0) {
      outtop(C);
      put(C, "(' ')");
      put(C, "(' ',32X,'YE = ',F5.1,5X,'HE = ',F5.1,5X,'HS = ',F5.1,/)", R.YI[k3(1, 1)], R.HI[k3(1, 1)], ES.HS[1]);
      put(C, "(' ',2X,'LAT',3X,'LONG',4X,'LMT',4X,'UT',4X,'E',5X,'F1',4X,'Y1',5X,'H1',2X,'FH/2',3X,'F2Z',4X,"
        + "'Y2',5X,'H2',3X,'ES',2X,'MED',3X,'HI',1X,'M3000',3X,'HPF2',3X,'RAT',4X,'ZEN',2X,'ZMAX',2X,'MAGL')");
      O.LINES = O.LINTOP[15];
    }
    const GL = Math.abs(R.GLAT[K] * R2D);
    const XLAT = Math.abs(R.CLAT[K] * R2D);
    const XLONG = Math.abs(R.CLONG[K] * R2D);
    const GYZH = G.GYZ[K] / 2.;
    const IGLAT = R.GLAT[K] < 0 ? L.ISOUTH : L.INORTH;
    const ISLAT = R.CLAT[K] < 0 ? L.ISOUTH : L.INORTH;
    const ISLONG = R.CLONG[K] < 0 ? L.IWEST : L.IEAST;
    put(C, '(2(1X,F5.1,A1),2F6.1,F6.2,2F6.1,F7.1,3F6.1,F7.1,3F5.1,F6.2,2(F7.1,F6.1),F6.1,A1)',
      XLAT, ISLAT, XLONG, ISLONG, G.CLCK[K], S.TIME.GMT, R.FI[k3(1, K)],
      R.FI[k3(2, K)], R.YI[k3(2, K)], R.HI[k3(2, K)], GYZH, R.FI[k3(3, K)], R.YI[k3(3, K)], R.HI[k3(3, K)],
      ES.FS[k3(1, K)], ES.FS[k3(2, K)], ES.FS[k3(3, K)], MF.F2M3[K], MF.HPF2[K], G.RAT[K], MF.ZENANG[K],
      MF.ZENMAX[K], GL, IGLAT);
  }
}

// ------------------------------------------------------------------ NOMMUF
const AE = [0, -1.133200756E-2, 3.761385053E-2, -5.038476266E-3,
  2.624808315E-4, -5.976618436E-6, 1.334494261E-7, -4.368460907E-9];
const AF = [0, 4.699243101E-3, 2.264634341E-3, 9.202437332E-5,
  6.865259817E-5, -9.985831104E-6, 4.49151441E-7, -6.712654756E-9];
export function nommuf(C) {
  const S = C.S, MU = S.MUFS, R = S.RON, D = S.DON, MF = S.MFAC, ES = S.ES, RZ = S.CON.RZ;
  const IT = S.TIME.IT;
  const ARC = D.GCDKM * 0.0062137;
  let ELFC, FLFC;
  if (ARC < 16.) {
    ELFC = ((((((AE[7] * ARC + AE[6]) * ARC + AE[5]) * ARC + AE[4]) * ARC
      + AE[3]) * ARC + AE[2]) * ARC + AE[1]) * ARC + 0.2085;
  } else ELFC = 1.02;
  if (24. <= ARC) FLFC = 1.0;
  else {
    FLFC = ((((((AF[7] * ARC + AF[6]) * ARC + AF[5]) * ARC + AF[4]) * ARC
      + AF[3]) * ARC + AF[2]) * ARC + AF[1]) * ARC;
  }
  let EC = 1000.;
  for (let K = 1; K <= R.KM; K++) if (EC > R.FI[k3(1, K)]) EC = R.FI[k3(1, K)];
  MU.EMUF[IT] = 4.871 * EC * ELFC;
  MU.F2MUF[IT] = 1000.;
  for (let K = 1; K <= R.KM; K++) {
    const FOUR = MF.F2M3[K] * R.FI[k3(3, K)] * 1.1;
    const FMUF = R.FI[k3(3, K)] + FLFC * (FOUR - R.FI[k3(3, K)]);
    if (FMUF < MU.F2MUF[IT]) MU.F2MUF[IT] = FMUF;
  }
  MU.F1MUF[IT] = -1.;
  MU.ALLMUF[IT] = MU.EMUF[IT] >= MU.F2MUF[IT] ? MU.EMUF[IT] : MU.F2MUF[IT];
  const FOTFY = 0.85 * MU.F2MUF[IT];
  MU.FOT[IT] = amax1(FOTFY, MU.EMUF[IT]);
  const HPFFY = 1.15 * MU.F2MUF[IT];
  MU.HPF[IT] = amax1(HPFFY, MU.EMUF[IT]);
  MU.ESMUF[IT] = 1000.;
  for (let K = 1; K <= R.KM; K++) {
    if (ES.FS[k3(2, K)] <= 0.) continue;
    const DMAX = 225. * Math.sqrt(ES.HS[K]);
    const HOP = D.GCDKM / DMAX + 1.;
    const PSI = 0.5 * D.GCD / HOP;
    const TDEL = (libm.cos(PSI) - RZ / (RZ + ES.HS[K])) / libm.sin(PSI);
    const CDEL = 1. / Math.sqrt(1. + TDEL * TDEL);
    const SPHE = RZ * CDEL / (RZ + ES.HS[K]);
    const SECP = 1. / Math.sqrt(1. - SPHE * SPHE);
    const ESD = ES.FS[k3(2, K)] * SECP;
    if (MU.ESMUF[IT] > ESD) MU.ESMUF[IT] = ESD;
  }
}
// gfortran MAX(a,b) for two reals: a > b ? a : b with b returned on ties/NaN a
const amax1 = (a, b) => (a > b || Number.isNaN(b) ? a : b);

// ------------------------------------------------------------------ OUTLAY
export function outlay(C) {
  const S = C.S, O = S.OUTPRT, MU = S.MUFS, T = S.TIME;
  if (O.LINES - O.LINMAX >= 0) {
    outtop(C);
    put(C, "(/,26X,'ELAYER/F2LAYER',28X,'F1LAYER(E)/ESLAYER',/)");
    put(C, "(1X,' GMT   LMT',2('   FOT   MUF   HPF ANGLE VIRTL  TRUE ','FVERT',2X),/)");
    O.LINES = O.LINES + 4;
  }
  const row = (i) => [MU.YFOT[i], MU.YMUF[i], MU.YHPF[i], MU.DELMUF[i], MU.HPMUF[i], MU.HTMUF[i], MU.FVMUF[i]];
  put(C, "(' ',F4.1,F6.1,2(4F6.1,2F6.0,F6.1,2X))", T.UTIME[T.IT], T.XLMT[T.IT], ...row(1), ...row(2));
  put(C, '(11X,2(4F6.1,2F6.0,F6.1,2X))', ...row(3), ...row(4));
  O.LINES = O.LINES + 2;
}

// ------------------------------------------------------------------ OUTMUF
export function outmuf(C) {
  const S = C.S, O = S.OUTPRT, MU = S.MUFS, T = S.TIME, LB = S.OUTLAB.LABEL;
  const METHOD = S.ION.METHOD;
  const NFMT = [null, ',5X,  ', '2H-   ', ',F7.2 ', '      '];
  const IFMT = C.outmufIFMT || (C.outmufIFMT = [null, '(1H , ', '2X,   ', '2F6.1 ',
    ...Array(10).fill('\0'.repeat(6)), '     )']);
  O.LINES = 0;
  outtop(C);
  if (METHOD === 26) {
    put(C, "(//,' ',2X,2A6,5(2X,A5),/)", '   GMT', '   LMT', LB[4], LB[7], LB[3], LB[10], LB[8]);
  } else {
    put(C, "(//,' ',2X,2A6,4(2X,A5),/)", '   GMT', '   LMT', LB[4], LB[7], LB[3], LB[10]);
  }
  for (let JT = 1; JT <= 24; JT++) {
    if (T.UTIME[JT] < 0) continue;
    const XFMT = [];
    for (let J = 4; J <= 12; J += 2) IFMT[J] = NFMT[1];
    for (let J = 5; J <= 13; J += 2) IFMT[J] = NFMT[2];
    IFMT[4] = NFMT[3]; IFMT[5] = NFMT[4]; XFMT.push(MU.FOT[JT]);
    IFMT[6] = NFMT[3]; IFMT[7] = NFMT[4]; XFMT.push(MU.HPF[JT]);
    IFMT[8] = NFMT[3]; IFMT[9] = NFMT[4]; XFMT.push(MU.ESMUF[JT]);
    IFMT[10] = NFMT[3]; IFMT[11] = NFMT[4]; XFMT.push(MU.ALLMUF[JT]);
    if (METHOD !== 26) { IFMT[12] = NFMT[4]; IFMT[13] = NFMT[4]; }
    else { IFMT[12] = NFMT[3]; IFMT[13] = NFMT[4]; XFMT.push(MU.XLUF[JT]); }
    put(C, IFMT.slice(1).join(''), T.UTIME[JT], T.XLMT[JT], ...XFMT);
  }
}

// ------------------------------------------------------------------ OUTTAB / TABBOD
export function outtab(C) {
  const S = C.S, O = S.OUTPRT, GH = S.OUTGH;
  for (let I = 1; I <= 13; I++) GH.XOUT[I] = S.SON.RELIAB[I];
  if (O.LINES >= O.LINMAX) {
    outtop(C);
    O.LINES = 9;
  }
  tabbod(C);
}

const TB_NFMT = [null, '(     ', '  ,2X ', '3F5.1 ', ',3X,  ', '2H-   ',
  ',F5.2 ', '3A5   ', ',F5.1 ', '      ', ',F6.2)', ',A5,/)'];
function tabbod(C) {
  const S = C.S, O = S.OUTPRT, MU = S.MUFS, T = S.TIME, F = S.FRQ, GH = S.OUTGH;
  const NFMT = TB_NFMT;
  const IFMT = C.tabbodIFMT || (C.tabbodIFMT = [null, ...Array(26).fill('\0'.repeat(6))]);   // SAVE
  const IGMT = '  GMT', ILMT = '  LMT', IMUF = '  MUF';
  const XFMT = new Float64Array(14);
  O.JOUT = S.FILES.LUO;
  const IT = T.IT;
  if (T.UTIME[IT] <= 0) return;
  if (MU.ALLMUF[IT] <= 1.) return;
  const w = (...items) => put(C, IFMT.slice(1).join(''), ...items);
  IFMT[1] = NFMT[1];
  for (let J = 4; J <= 24; J += 2) IFMT[J] = NFMT[4];
  for (let J = 5; J <= 25; J += 2) IFMT[J] = NFMT[5];
  if (!(O.LINES > 9)) {
    put(C, "(/,27X,'FREQUENCY / RELIABILITY',/)");
    let IFREQ = 0;
    IFMT[2] = NFMT[7];
    IFMT[3] = NFMT[2];
    IFMT[26] = NFMT[11];
    let lab = 0;
    if (F.FREL[14] <= -2.) lab = 192;
    else {
      for (let IFQ = 1; IFQ <= 11; IFQ++) {
        if (F.FREL[IFQ] <= 0.) continue;
        IFREQ = IFREQ + 1;
        XFMT[IFREQ] = F.FREL[IFQ];
      }
      let KNT = 4;
      for (let IFQ = 1; IFQ <= IFREQ; IFQ++) {
        IFMT[KNT] = NFMT[8];
        IFMT[KNT + 1] = NFMT[9];
        KNT = KNT + 2;
      }
      lab = IFREQ <= 0 ? 195 : 192;
    }
    if (lab === 192) {
      if (!(F.FREL[14] > 0.)) XFMT[1] = 0.0;
      lab = 200;
    }
    if (lab === 195) w(IGMT, ILMT, IMUF, IMUF);
    else w(IGMT, ILMT, IMUF, ...XFMT.slice(1, IFREQ + 1), IMUF);
    O.LINES = O.LINES + 1;
    for (let J = 4; J <= 24; J += 2) IFMT[J] = NFMT[4];
    for (let J = 5; J <= 25; J += 2) IFMT[J] = NFMT[5];
  }
  // label 220
  IFMT[2] = NFMT[3];
  IFMT[26] = NFMT[10];
  let IFREQ = 0;
  let KNT = 4;
  for (let IFQ = 1; IFQ <= 11; IFQ++) {
    if (GH.XOUT[IFQ] > 0.) {
      IFREQ = IFREQ + 1;
      XFMT[IFREQ] = GH.XOUT[IFQ];
      IFMT[KNT] = NFMT[6];
      IFMT[KNT + 1] = NFMT[9];
    }
    KNT = KNT + 2;
  }
  w(T.UTIME[IT], T.XLMT[IT], MU.ALLMUF[IT], ...XFMT.slice(1, IFREQ + 1), GH.XOUT[12]);
  O.LINES = O.LINES + 1;
}

// ------------------------------------------------------------------ OUTGPH / SETGPH / GPHBOD
export function outgph(C) {
  C.S.OUTPRT.LINES = 0;
  outtop(C);
  setgph(C);
  gphbod(C);
}

function setgph(C) {
  const S = C.S, MU = S.MUFS, GH = S.OUTGH, L = S.OUTLAB, LB = L.LABEL;
  const METHOD = S.ION.METHOD, NHR = 24;
  GH.NPLOTS = 2;
  L.LABLI = LB[10];
  L.LABLJ = LB[4];
  L.LABLK = LB[11];
  for (let ICR = 1; ICR <= NHR; ICR++) { GH.PLOTI[ICR] = MU.ALLMUF[ICR]; GH.PLOTJ[ICR] = MU.FOT[ICR]; }
  const third = (lab, src) => {
    GH.NPLOTS = 3;
    L.LABLK = lab;
    for (let ICR = 1; ICR <= NHR; ICR++) GH.PLOTK[ICR] = src[ICR];
  };
  if (METHOD === 4 || METHOD === 8) return;
  if (METHOD === 5 || METHOD === 9) return third(LB[7], MU.HPF);
  if (METHOD === 6 || METHOD === 11) return third(LB[3], MU.ESMUF);
  if (METHOD === 10) return third(LB[1], MU.ANGMUF);
  if (METHOD === 27) {
    L.LABLI = LB[8];
    for (let ICR = 1; ICR <= NHR; ICR++) GH.PLOTI[ICR] = MU.XLUF[ICR];
    return;
  }
  if (METHOD === 28) return third(LB[8], MU.XLUF);
  if (METHOD === 29) {
    L.LABLJ = LB[8];
    for (let ICR = 1; ICR <= NHR; ICR++) GH.PLOTJ[ICR] = MU.XLUF[ICR];
    return;
  }
  GH.NPLOTS = 0;
}

const IHR = ['', '40', '  ', '38', '  ', '36', '  ', '34', '  ', '32', '  ', '30',
  '  ', '28', '  ', '26', '  ', '24', '  ', '22', '  ', '20', '  ', '18',
  '  ', '16', '  ', '14', '  ', '12', '  ', '10', '  ', '08', '  ', '06',
  '  ', '04', '  ', '02', '  '];
const G_HEAD = "' ',3X,A2,'-',25(1X,A1),1X,'-',A2";
function gphbod(C) {
  const S = C.S, GH = S.OUTGH, L = S.OUTLAB, T = S.TIME, O = S.OUTPRT;
  const IBLANK = '      ', ISYMBL = '.     ', JSYMBL = 'X     ', KSYMBL = '+     ';
  const NDASH = '-', LTIME = ' GMT', ONE = -.99, NHR = 24, NHRP1 = 25;
  O.JOUT = S.FILES.LUO;
  let ICHAR = '(....)', JCHAR = '(XXXX)', KCHAR = '(++++)';
  const NP = GH.NPLOTS;
  if (NP <= 0) {
    L.LABLI = IBLANK; L.LABLJ = IBLANK; L.LABLK = IBLANK;
    return;
  }
  if (NP < 2) { JCHAR = IBLANK; KCHAR = IBLANK; }
  else if (NP === 2) KCHAR = IBLANK;
  put(C, "(' ',//,10X,3(A5,A6,5X)/)", L.LABLI, ICHAR, L.LABLJ, JCHAR, L.LABLK, KCHAR);
  const F1508 = "(' ',6X,'00  02  04  06  08  10  12  14  16  18  20  22','  00')";
  const F1510 = "(' ',4X,'MHZ+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+','-+-+MHZ')";
  put(C, F1508);
  put(C, F1510);
  let ZOB2 = 40.5;
  T.IT = 1;
  const LIN = new Array(NHRP1 + 1);
  const mark = (P, sym) => {
    for (let ICR = 1; ICR <= NHR; ICR++) {
      if (!(aif(P[ICR] - ONE) > 0)) continue;     // 170,170,140
      if (!(aif(P[ICR] - ZOB1) <= 0)) continue;   // 150,150,170
      if (!(aif(P[ICR] - ZOB2) > 0)) continue;    // 170,170,160
      LIN[ICR + 1] = sym;
      if (ICR === NHR) LIN[1] = sym;
    }
  };
  let ZOB1;
  for (let IDN = 1; IDN <= 40; IDN++) {
    for (let ICR = 1; ICR <= NHRP1; ICR++) LIN[ICR] = IBLANK;
    ZOB1 = ZOB2;
    ZOB2 = ZOB1 - 1.;
    mark(GH.PLOTI, ISYMBL);
    if (NP >= 2) {
      mark(GH.PLOTJ, JSYMBL);
      if (NP >= 3) mark(GH.PLOTK, KSYMBL);
    }
    const lin = LIN.slice(1);
    const head = [IHR[IDN], ...lin, IHR[IDN]];
    const graphOnly = () => put(C, `(${G_HEAD})`, ...head);
    // label 280
    if (IDN < 5 || IDN === 6 || IDN > 30) { graphOnly(); continue; }
    if (IDN === 5) {
      put(C, `(${G_HEAD},3X,A4,3(1X,A5))`, ...head, LTIME, L.LABLI, L.LABLJ, L.LABLK);
      continue;
    }
    // label 330: graph and the variables
    for (;;) {
      if (NHR - T.IT < 0) break;
      if (T.UTIME[T.IT] < 0) { T.IT = T.IT + 1; continue; }
      break;
    }
    if (NHR - T.IT < 0) { graphOnly(); continue; }
    const IT = T.IT, ut = T.UTIME[IT];
    const pi = GH.PLOTI[IT], pj = GH.PLOTJ[IT], pk = GH.PLOTK[IT];
    const has = (v) => aif(v - ONE) > 0;            // IF(v-ONE) dash,dash,value
    const F1515 = `(${G_HEAD},3X,F4.1,3(3X,A1,2X))`;
    const F1516 = `(${G_HEAD},3X,F4.1,3F6.1)`;
    if (NP < 2) {
      if (!has(pi)) put(C, F1515, ...head, ut, NDASH);
      else put(C, F1516, ...head, ut, pi);
    } else if (NP === 2) {
      if (!has(pi)) {
        if (!has(pj)) put(C, F1515, ...head, ut, NDASH, NDASH);
        else put(C, `(${G_HEAD},3X,F4.1,3X,A1,2X,2F6.1)`, ...head, ut, NDASH, pj);
      } else if (!has(pj)) put(C, `(${G_HEAD},3X,F4.1,F6.1,2(3X,A1,2X))`, ...head, ut, pi, NDASH);
      else put(C, F1516, ...head, ut, pi, pj);
    } else if (!has(pi)) {
      if (!has(pj)) {
        if (!has(pk)) put(C, F1515, ...head, ut, NDASH, NDASH, NDASH);
        else put(C, `(${G_HEAD},3X,F4.1,2(3X,A1,2X),F6.1)`, ...head, ut, NDASH, NDASH, pk);
      } else if (!has(pk)) put(C, `(${G_HEAD},3X,F4.1,3X,A1,2X,F6.1,3X,A1)`, ...head, ut, NDASH, pj, NDASH);
      else put(C, `(${G_HEAD},3X,F4.1,3X,A1,2X,2F6.1)`, ...head, ut, NDASH, pj, pk);
    } else if (!has(pj)) {
      if (!has(pk)) put(C, `(${G_HEAD},3X,F4.1,F6.1,2(3X,A1,2X))`, ...head, ut, pi, NDASH, NDASH);
      else put(C, `(${G_HEAD},3X,F4.1,F6.1,3X,A1,2X,F6.1)`, ...head, ut, pi, NDASH, pk);
    } else if (!has(pk)) put(C, `(${G_HEAD},3X,F4.1,2F6.1,3X,A1)`, ...head, ut, pi, pj, NDASH);
    else put(C, F1516, ...head, ut, pi, pj, pk);
    T.IT = T.IT + 1;
  }
  put(C, F1510);
  put(C, F1508);
  put(C, "(' ',20X,'UNIVERSAL TIME')");
}

// ------------------------------------------------------------------ OUTION / IONPLT
export function oution(C) {
  const R = C.S.RON;
  for (let K = 1; K <= R.KFX; K++) {
    lecden(C, K);
    genion(C, K);
    ionplt(C, K);
  }
}

const ILY = ['', ' E=', 'F1=', 'F2=', 'ES='];
const IBB = ['', '600', '500', '400', '300', '200', '100'];
const IS_ = ['', 'U  ', 'M  ', 'L  '];
const INTG = ['', 'GAUSSIAN  ', 'MODEL SEG '];
const IFONE = ['', 'GONE      ', 'PARABOLIC ', 'LINEAR    '];
function ionplt(C, K) {
  const S = C.S, R = S.RON, T = S.TIME, MF = S.MFAC, G = S.GEOG, ES = S.ES, K0 = S.CON;
  if (S.ION.METHOD !== 2) throw new Error('IONPLT to unit 61 (METHOD != 2) not ported');
  const IMINUS = '-', IPLUS = '+', IBLANK = '   ', IDOT = '.  ', IXXX = 'X  ';
  outtop(C);
  const JFSCAL = [];
  let FINC;
  if (R.FI[k3(3, K)] - 10. <= 0) { FINC = .1; for (let IJ = 1; IJ <= 10; IJ++) JFSCAL.push(IJ); }
  else { FINC = .2; for (let IJ = 1; IJ <= 10; IJ++) JFSCAL.push(IJ + IJ); }
  const CLA = R.CLAT[K] * K0.R2D;
  const CLON = R.CLONG[K] * K0.R2D;
  const IDX = 2 * K - 1;
  const IDY = R.KFX < 3 ? R.KFX : K + 1;
  const RDX = R.RD[IDX] * K0.RZ;
  const RDY = R.RD[IDY] * K0.RZ;
  const CKC = G.CLCK[K];
  let INDEX = 1, INE;
  if (R.FI[k3(2, K)] <= 0) {
    INE = 1;
    if (!(MF.IEDP < 0)) INDEX = 2;
  } else if (MF.FSECV[K] <= 0) INE = 2;
  else INE = 3;
  put(C, "(' ',2X,'GMT = ',F5.1,3X,'LMT = ',F5.1,3X,'LAT = ',F6.2,' N',2X,F7.2,' W  DIST = ',2(F5.0,1X),' KM',2X,A10,' HP   F1 IS ',A10,/)",
    T.GMT, CKC, CLA, CLON, RDX, RDY, INTG[INDEX], IFONE[INE]);
  put(C, "(' ',20X,'VIRTUAL HEIGHT - REFLECTION HEIGHT VS. SOUNDING',' FREQUENCY -MHZ-')");
  put(C, "(' ',13X,9(I2,8X),I2,6X,'FVERT',2X,'HTRUE',2X,'HPRIM')", ...JFSCAL);
  put(C, "(' ',4X,20('+----'))");
  let IBI = 1;
  let ZOB2 = 605.;
  const IHLS = ftrunc((ZOB2 - ES.HS[K]) * .1 + 1.0);
  let IPX = 1;
  const IX = new Array(101);
  for (let IDN = 1; IDN <= 51; IDN++) {
    for (let ICR = 1; ICR <= 100; ICR++) IX[ICR] = IBLANK;
    const ZOB1 = ZOB2;
    ZOB2 = ZOB1 - 10.;
    let IC, IB;
    if (IDN < IPX) { IC = IMINUS; IB = IBLANK; }
    else { IC = IPLUS; IB = IBB[IBI]; IBI = IBI + 1; IPX = IPX + 10; }
    if (IDN === IHLS) {
      let ISX = 0;
      for (let IZ = 1; IZ <= 3; IZ++) {
        const ISB = ISX + 1;
        ISX = ftrunc(ES.FS[k3(IZ, K)] / FINC + 0.5);
        ISX = fmin(100, ISX);
        if (ISX < ISB) continue;
        if (ISB < 1) throw new Error('IONPLT: negative Es index (Fortran writes out of bounds)');
        for (let JJ = ISB; JJ <= ISX; JJ++) IX[JJ] = IS_[IZ];
      }
    } else {
      for (let IH = 1; IH <= 30; IH++) {
        let ICR = ftrunc(R.FVERT[k30(IH, K)] / FINC + 1.0);
        ICR = fmin(100, ICR);
        ICR = fmax(1, ICR);
        const hp = R.HPRIM[k30(IH, K)], ht = R.HTRUE[k30(IH, K)];
        if (hp - ZOB1 <= 0 && hp - ZOB2 > 0) IX[ICR] = IXXX;
        if (ht - ZOB1 <= 0 && ht - ZOB2 > 0) IX[ICR] = IDOT;
      }
    }
    const fv = () => [IDN, R.FVERT[k30(IDN, K)], R.HTRUE[k30(IDN, K)], R.HPRIM[k30(IDN, K)]];
    if (IDN <= 3) {
      put(C, "(' ',1X,A3,A1,1X,A3,F5.2,2(1X,F5.1),1X,78A1,A1,I3,3F7.2)", IB, IC, ILY[IDN],
        R.FI[k3(IDN, K)], R.YI[k3(IDN, K)], R.HI[k3(IDN, K)], ...IX.slice(23, 101), IC, ...fv());
    } else if (IDN === 4) {
      put(C, "(' ',1X,A3,A1,1X,A3,3(F5.2,1X),F5.1,1X,72A1,A1,I3,3F7.2)", IB, IC, ILY[IDN],
        ES.FS[k3(1, K)], ES.FS[k3(2, K)], ES.FS[k3(3, K)], ES.HS[K], ...IX.slice(29, 101), IC, ...fv());
    } else if (IDN <= 30) {
      put(C, "(' ',1X,A3,A1,100A1,A1,I3,3F7.2)", IB, IC, ...IX.slice(1, 101), IC, ...fv());
    } else {
      put(C, "(' ',1X,A3,A1,100A1,A1)", IB, IC, ...IX.slice(1, 101), IC);
    }
  }
  put(C, "(' ',4X,20('+----'))");
  put(C, "(' ',13X,10(I2,8X))", ...JFSCAL);
}

// ------------------------------------------------------------------ OUTANT
export function outant(C) {
  const S = C.S, A = S.CANTENNA, O = S.OUTPRT, METHOD = S.ION.METHOD;
  const ITL = '          ELEVATION ANGLE IN DEGREES'.padEnd(46);
  const xmtrecv = ['', 'TRANSMITTER', 'RECEIVER   '];
  let itr1 = 1, itr2 = 2;
  if (METHOD === 13) itr2 = 1;
  if (METHOD === 14) itr1 = 2;
  const f506 = '(4X,21(4X,I2))';
  const f510 = "(/,/,48X,'FREQUENCY IN MEGAHERTZ')";
  for (let itr = itr1; itr <= itr2; itr++) {
    for (let ian = 1; ian <= A.NUMANTS; ian++) {
      if (A.IATS[ian] !== itr) continue;
      O.LPAGES = O.LPAGES + 1;
      put(C, "(1H\f,32X,'METHOD',I3,1X,a8,1x,a8,2X,'PAGE',I4,/)", METHOD, S.CMODEL.MODEL, C.versn, O.LPAGES);
      put(C, "(1x,a10,' ANTENNA PACKAGE',26X,'ANTENNA PATTERN',10x,a,/2h [,a21,2h] ,a70,/' Frequency Range  ','Design Freq  Bearing   Off Azim  Conduct.  Dielect.')",
        A.ANTTYPE[ian], xmtrecv[itr], A.ANTFILE[ian], A.ANTNAME[ian]);
      put(C, "(1X,F5.1,' to ',F5.1,2X,f10.3,2f10.1,2f10.3)", A.XFQS[ian], A.XFQE[ian], A.DESIGNFREQ[ian],
        A.BEAMMAIN[ian], A.OFFAZIM[ian], A.COND[ian], A.DIEL[ian]);
      const if1 = ftrunc(A.XFQS[ian]), if2 = ftrunc(A.XFQE[ian]);
      const iff = [];
      if (if2 - if1 <= 20) {
        const nf = if2 - if1 + 1;
        for (let i = 1; i <= nf; i++) iff.push(if1 + i - 1);
      } else {
        for (let i = 1; i <= 13; i++) iff.push(i + 1);
        for (let i = 14; i <= 21; i++) iff.push(16 + (i - 14) * 2);
      }
      put(C, f506, ...iff);
      for (let K = 1; K <= 91; K += 2) {
        const L = 92 - K, M = L - 1, N = (K + 1) / 2;
        put(C, '(1X,A1,1X,I2,21F6.1)', ITL[N - 1], M,
          ...iff.map((f) => A.ARRAY[f + 30 * (L - 1) + 2730 * (ian - 1)]));
      }
      put(C, f506, ...iff);
      put(C, f510);
      put(C, "(/,/,48X,'ANTENNA EFFICIENCY',/,' ',4X,21F6.1)", ...iff.map((f) => A.AEFF[f + 30 * (ian - 1)]));
      put(C, f506, ...iff);
      put(C, f510);
    }
  }
}

// ------------------------------------------------------------------ OUTALL
const NNAME = ['', ' TIME DEL.', ' ANGLE    ', ' ABSORB   ',
  ' FS. LOSS ', ' T. GAIN  ', ' ES OBSCUR', ' ADD. LOSS',
  ' GROUND L.', ' TRAN.LOSS', ' FIELD ST.', ' SIG. POW.',
  ' SNR      ', ' MODE PROB', ' R. PWRG  ', ' RELIABIL ',
  ' SERV PROB', ' ANT. EFF ', ' VIR. HITE', ' R. GAIN  ',
  ' 252-FLDST', ' SIG LOW  ', ' SIG  UP  '];
export function outall(C, IF) {
  const S = C.S, O = S.OUTPRT, SO = S.SON, AM = S.ALLMODE, AL = S.ALPHA, F = S.FRQ;
  const AN = S.ANOIS, D = S.DON, SG = S.SIGD, TN = S.TON;
  if (S.ION.METHOD !== 25) return;
  const NADD = 30;
  // DATA-initialised CHARACTER locals: implicitly SAVEd, patched in place
  const fs = C.outallF || (C.outallF = {
    f505: '(   x,9h Most REL)',
    f512: '(12x,  (3x,f4.0,a2,1x),4x,f4.0,a2)',
    f513: '(1x,a10,  (1x,f9.2),2x,f9.2)',
  });
  const patch = (s, a, b, txt) => s.slice(0, a - 1) + txt + s.slice(b);
  O.JOUT = S.FILES.LUO;
  if (IF === 1) {
    O.LINES = O.LINMAX;
    outpar(C);
  }
  O.LINES = O.LINES + NADD;
  if (O.LINES > O.LINMAX) {
    outtop(C);
    O.LINES = O.LINTOP[10] + NADD;
  }
  put(C, "(' ')");
  put(C, "(' ')");
  const XNHP = SO.NHP[IF];
  const SIGPW = SO.DBW[IF];
  put(C, "(' SUMMARY  ',I3,' MODES   FREQ = ',F5.1,' MHZ  UT = ',F5.1)", AM.NMMOD, F.FREQ, S.TIME.GMT);
  const IST = AM.NMMOD;
  const ITEMP = [];
  for (let IM = 1; IM <= IST; IM++) ITEMP[IM] = S.OUTLAB.LAYTYP[AM.NMODE[IM]];
  const rows = (lo, hi, withSummary) => {
    const r = (name, arr, extra) => {
      const v = [];
      for (let IM = lo; IM <= hi; IM++) v.push(arr[IM]);
      if (withSummary && extra !== undefined) v.push(extra);
      put(C, fs.f513, NNAME[name], ...v);
    };
    const hn = [];
    for (let IM = lo; IM <= hi; IM++) hn.push(AM.HN[IM], ITEMP[IM]);
    if (withSummary) put(C, fs.f512, ...hn, XNHP, AL.MODE[IF]);
    else put(C, fs.f512, ...hn);
    const NREL = AM.NREL;
    r(1, AM.TIMED, SO.DELAY[IF]);
    r(2, AM.B, SO.ANGLE[IF]);
    r(18, AM.HP, SO.VHIGH[IF]);
    r(9, AM.TLOSS, SO.DBLOS[IF]);
    r(5, AM.TGAIN, AM.TGAIN[NREL]);
    r(19, AM.RGAIN, AM.RGAIN[NREL]);
    r(3, AM.ABPS);
    r(4, AM.FSLOS);
    r(10, AM.FLDST, SO.DBU[IF]);
    r(11, AM.SIGPOW, SIGPW);
    r(12, AM.SN, SO.SNDB[IF]);
    r(13, AM.PROB, SO.CPROB[IF]);
    r(14, AM.CREL, SO.SNPR[IF]);
    r(15, AM.RELY, SO.RELIAB[IF]);
    r(16, AM.SPRO, SO.SPROB[IF]);
    r(21, AM.TLLOW, SO.DBLOSL[IF]);
    r(22, AM.TLHGH, SO.DBLOSU[IF]);
  };
  const i3 = (n) => String(n).padStart(3).slice(-3);
  const i2 = (n) => (String(n).length > 2 ? '**' : String(n).padStart(2));
  if (IST < 20) {
    const IST1 = 10 * IST + 13;
    fs.f505 = patch(fs.f505, 2, 4, i3(IST1));
    fs.f512 = patch(fs.f512, 6, 7, i2(IST));
    fs.f513 = patch(fs.f513, 9, 10, i2(IST));
    put(C, fs.f505);
    rows(1, IST, true);
  } else {
    fs.f512 = patch(fs.f512, 6, 7, '10');
    fs.f513 = patch(fs.f513, 9, 10, '10');
    rows(1, 10, false);
    O.LINES = O.LINES + NADD;
    if (O.LINES > O.LINMAX) {
      outtop(C);
      O.LINES = O.LINTOP[10] + NADD;
    }
    put(C, "(' ')");
    put(C, "(' ')");
    const irem = IST - 10;
    const IST1 = 10 * irem + 13;
    fs.f505 = patch(fs.f505, 2, 4, i3(IST1));
    fs.f512 = patch(fs.f512, 6, 7, i2(irem));
    fs.f513 = patch(fs.f513, 9, 10, i2(irem));
    put(C, fs.f505);
    rows(11, IST, true);
  }
  const NRCNSE = nint(SO.XNYNOIS[IF] + SO.RNEFF[IF]);   // anint() then int
  put(C, "(' ',' NOISE = ',I6,5X,' S. POWER = ',F6.1)", NRCNSE, SO.DBW[IF]);
  put(C, "(' ',' SIGNAL =',3F7.1,'  /',3F8.1)", SG.DSL, SG.ASM, SG.DSU, TN.SLS, TN.ADS, TN.SUS);
  const XRCNSE = AN.RCNSE + SO.RNEFF[IF];
  put(C, "(' ',' NOISE = ',3F7.1,'  /',3F8.1)", AN.DU, XRCNSE, AN.DL, AN.SXGU, AN.SIGM, AN.SXGL);
  put(C, "(' ',' RELIAB =',3F7.1)", D.D90R, D.D50R, D.D10R);
  put(C, "(' ',' SPROB = ',3F7.1)", D.D90S, D.D50S, D.D10S);
}
