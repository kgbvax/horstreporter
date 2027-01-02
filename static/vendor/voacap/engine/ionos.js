// Path geometry and ionospheric parameters.
// Ports of voacapw/{redmap,geom,magvar,magfin,noisy,sang,geotim,cngtim,
// virtim,timvar,ef1var,versy,f2var,esind,ionset,setout}.for
// Array index convention: Fortran A(i,j) with dims (d1,..) -> A[i + d1*(j-1)].
import { ftrunc, sign, fmax, fmin, powc } from './fortran.js';
import * as libm from './libm.js';

// ------------------------------------------------------------------ REDMAP
// Load the monthly coefficient set and interpolate in sunspot number.
export function redmap(C, SSN, MONTH) {
  const S = C.S, O = S.ONE, T = S.TWO, F1 = S.FONE;
  let coeff = S.CCOEFF.COEFF;
  if (coeff !== 'URSI') coeff = S.CCOEFF.COEFF = 'CCIR';
  const X = C.data.coeffs;
  const XF2COF = X.fof2[coeff][MONTH - 1];
  const m = X.months[MONTH - 1];
  const put = (dst, src) => { for (let k = 0; k < src.length; k++) dst[k + 1] = src[k]; };
  put(O.IKIM, m.IKIM);
  put(T.FAKP, m.FAKP); put(T.FAKABP, m.FAKABP);
  put(T.DUD, m.DUD); put(T.FAM, m.FAM); put(T.SYS, m.SYS);
  put(T.F2D, m.F2D); put(T.PERR, m.PERR);
  put(F1.ANEW, m.ANEW); put(F1.BNEW, m.BNEW); put(F1.ACHI, m.ACHI); put(F1.BCHI, m.BCHI);
  put(T.FAKMAP, m.FAKMAP); put(T.ABMAP, m.ABMAP);
  const XFM3CF = m.XFM3CF, XESMCF = m.XESMCF, XPMAP = m.XPMAP;
  const XESLCF = m.XESLCF, XESUCF = m.XESUCF, XERCOF = m.XERCOF;
  // X(I,J,K) with dims (n1,n2,2), 0-based JS arrays
  const SSN100 = 100. - SSN;
  for (let i = 1; i <= 13; i++) for (let j = 1; j <= 76; j++) {
    const a = (i - 1) + 13 * (j - 1);
    O.F2COF[i + 13 * (j - 1)] = (XF2COF[a] * SSN100 + XF2COF[a + 988] * SSN) / 100.;
  }
  const SSN150 = 150. - SSN;
  const SSN10 = SSN - 10.;
  for (let i = 1; i <= 7; i++) for (let j = 1; j <= 61; j++) {
    const a = (i - 1) + 7 * (j - 1);
    O.ESMCOF[i + 7 * (j - 1)] = (XESMCF[a] * SSN150 + XESMCF[a + 427] * SSN10) / 140.;
  }
  const SSN125 = 125. - SSN;
  const SSN25 = SSN - 25.;
  for (let i = 1; i <= 29; i++) for (let j = 1; j <= 16; j++) {
    const a = (i - 1) + 29 * (j - 1);
    T.HMYM[i + 29 * (j - 1)] = (XPMAP[a] * SSN125 + XPMAP[a + 464] * SSN25) / 100.;
  }
  for (let i = 1; i <= 5; i++) for (let j = 1; j <= 55; j++) {
    const a = (i - 1) + 5 * (j - 1);
    O.ESLCOF[i + 5 * (j - 1)] = (XESLCF[a] * SSN150 + XESLCF[a + 275] * SSN10) / 140.;
    O.ESUCOF[i + 5 * (j - 1)] = (XESUCF[a] * SSN150 + XESUCF[a + 275] * SSN10) / 140.;
  }
  for (let i = 1; i <= 9; i++) for (let j = 1; j <= 49; j++) {
    const a = (i - 1) + 9 * (j - 1);
    O.FM3COF[i + 9 * (j - 1)] = (XFM3CF[a] * SSN100 + XFM3CF[a + 441] * SSN) / 100.;
  }
  for (let i = 1; i <= 9; i++) for (let j = 1; j <= 22; j++) {
    const a = (i - 1) + 9 * (j - 1);
    O.ERCOF[i + 9 * (j - 1)] = (XERCOF[a] * SSN150 + XERCOF[a + 198] * SSN10) / 140.;
  }
}

// ------------------------------------------------------------------ GEOM


export function geom(C) {
  const S = C.S, K = S.CON, D = S.DON, R = S.RON, G = S.GEOG;
  const EPSLON = 1.E-7, ddx = .03;
  const { D2R, R2D, PI, PI2, PIO2, RZ } = K;
  const GLT = S.CNORTH_POLE.G_MAGNETIC_LAT * D2R;
  const GLG = S.CNORTH_POLE.G_MAGNETIC_LON * D2R;
  if (Math.abs(D.TLATD - D.RLATD) <= ddx && Math.abs(D.TLONGD - D.RLONGD) <= ddx) {
    let dd = ddx;
    if (D.RLATD < 0.) dd = -ddx;
    D.RLATD = D.TLATD - dd;
  }
  D.TLAT = D.TLATD * D2R;
  D.TLONG = D.TLONGD * D2R;
  D.RLAT = D.RLATD * D2R;
  D.RLONG = D.RLONGD * D2R;
  if (Math.abs(D.RLATD) > 89.9) D.RLONG = 0.;
  if (Math.abs(D.TLATD) > 89.9) D.TLONG = 0.;
  const { TLAT, TLONG, RLAT, RLONG } = D;
  D.DLONG = TLONG - RLONG;
  if (Math.abs(D.DLONG) > PI) D.DLONG = D.DLONG - sign(PI2, D.DLONG);
  if (S.ION.NPSL === 1) D.DLONG = D.DLONG - sign(PI2, D.DLONG);
  let QCOS = libm.sin(TLAT) * libm.sin(RLAT) + libm.cos(TLAT) * libm.cos(RLAT) * libm.cos(D.DLONG);
  if (Math.abs(QCOS) > 1.0) QCOS = sign(1.0, QCOS);
  D.GCD = libm.acos(QCOS);
  if (D.GCD < 0.000001) D.GCD = 0.000001;
  if (S.ION.NPSL === 1) D.GCD = PI2 - D.GCD;
  D.GCDKM = D.GCD * RZ;
  const GCD = D.GCD;
  // bearing T->R
  if (libm.cos(TLAT) - EPSLON <= 0) {
    D.BTR = TLAT <= 0 ? 0.0 : PI;
  } else {
    QCOS = (libm.sin(RLAT) - libm.sin(TLAT) * libm.cos(GCD)) / (libm.cos(TLAT) * libm.sin(GCD));
    if (Math.abs(QCOS) > 1.0) QCOS = sign(1.0, QCOS);
    D.BTR = libm.acos(QCOS);
  }
  if (D.DLONG > 0.0) D.BTR = PI2 - D.BTR;
  // bearing R->T
  let BRT;
  if (libm.cos(RLAT) - EPSLON <= 0) {
    BRT = RLAT <= 0 ? 0. : PI;
  } else {
    QCOS = (libm.sin(TLAT) - libm.sin(RLAT) * libm.cos(GCD)) / (libm.cos(RLAT) * libm.sin(GCD));
    if (Math.abs(QCOS) > 1.0) QCOS = sign(1.0, QCOS);
    BRT = libm.acos(QCOS);
  }
  if (D.DLONG < 0.0) BRT = PI2 - BRT;
  D.BTRD = D.BTR * R2D;
  D.BRTD = BRT * R2D;
  // sample (control) points
  if (D.GCDKM <= 2000.01) {
    R.KM = 1;
    R.RD[1] = GCD / 2.;
  } else if (D.GCDKM <= 4000.) {
    R.KM = 3;
    R.RD[1] = 1000. / RZ;
    R.RD[2] = GCD / 2.;
    R.RD[3] = GCD - R.RD[1];
  } else {
    R.KM = 5;
    R.RD[1] = 1000. / RZ;
    R.RD[2] = R.RD[1] + R.RD[1];
    R.RD[3] = GCD / 2.;
    R.RD[4] = GCD - R.RD[2];
    R.RD[5] = GCD - R.RD[1];
  }
  for (let I = 1; I <= R.KM; I++) {
    const DRF = R.RD[I];
    const CTLAT = libm.cos(TLAT);
    let RFLT, RFLG;
    if (CTLAT - EPSLON < 0) {
      RFLT = TLAT - sign(DRF, TLAT);
      if (Math.abs(RFLT) > PIO2) RFLT = PIO2 * sign(1., RFLT);
      RFLG = RLONG;
    } else {
      QCOS = libm.cos(DRF) * libm.sin(TLAT) + libm.sin(DRF) * libm.cos(TLAT) * libm.cos(D.BTR);
      if (Math.abs(QCOS) > 1.0) QCOS = sign(1.0, QCOS);
      RFLT = PIO2 - libm.acos(QCOS);
      if (libm.cos(RFLT) - EPSLON <= 0) {
        RFLG = TLONG;
      } else {
        QCOS = (libm.cos(DRF) - libm.sin(RFLT) * libm.sin(TLAT)) / (libm.cos(RFLT) * libm.cos(TLAT));
        if (Math.abs(QCOS) > 1.0) QCOS = sign(1.0, QCOS);
        RFLG = libm.acos(QCOS);
        if (DRF >= PI) RFLG = PI2 - RFLG;
        RFLG = TLONG - sign(RFLG, D.DLONG);
        if (Math.abs(RFLG) > PI) RFLG = RFLG - sign(PI2, RFLG);
      }
    }
    QCOS = libm.sin(GLT) * libm.sin(RFLT) + libm.cos(GLT) * libm.cos(RFLT) * libm.cos(RFLG - GLG);
    if (Math.abs(QCOS) > 1.0) QCOS = sign(1.0, QCOS);
    const GAT = libm.acos(QCOS);
    R.GLAT[I] = PIO2 - GAT;
    R.CLAT[I] = RFLT;
    R.CLONG[I] = RFLG;
    const CLG = magvar(C, RFLT, RFLG, I);
    const RFLTD = RFLT * R2D;
    let CLGD = CLG * R2D;
    if (CLGD < 0.) CLGD = CLGD + 360.;
    const WLD = noisy(C, 7, RFLTD, CLGD);
    if (WLD >= 0) { G.SIGPAT[I] = 0.001; G.EPSPAT[I] = 4.; }
    else { G.SIGPAT[I] = 5.; G.EPSPAT[I] = 80.; }
  }
  D.ALATD = Math.abs(R.CLAT[1]) * R2D;
  if (R.KM !== 1) D.ALATD = Math.abs((R.CLAT[1] + R.CLAT[2] + R.CLAT[3]) / 3.0) * R2D;
}

// MAGVAR: returns CLG (east longitude); sets GYZ(II), GMDIP(II)
export function magvar(C, CENLAT, CENLG, II) {
  const S = C.S, G = S.GEOG;
  const C360 = 360. * S.CON.D2R;
  const CLG = CENLG < 0 ? C360 + CENLG : CENLG;
  const UNE = magfin(CENLAT, CLG, 300000.);
  const HHM = Math.sqrt(UNE[1] * UNE[1] + UNE[2] * UNE[2] + UNE[3] * UNE[3]);
  G.GYZ[II] = 2.8 * HHM;
  const TMP = UNE[2] * UNE[2] + UNE[3] * UNE[3];
  let GOB = libm.cos(CENLAT);
  if (GOB <= .000001) GOB = .000001;
  G.GMDIP[II] = libm.atan(libm.atan(-UNE[1] / Math.sqrt(TMP)) / Math.sqrt(GOB));
  return CLG;
}

// MAGFIN: Jensen & Cain epoch-1960 field.  P, DP, SP, CP are DATA-initialised
// locals in the Fortran, hence static; kept static here too.
const MF = (() => {
  const P = new Float64Array(50); P[1] = 1.0;
  const DP = new Float64Array(50);
  const SP = new Float64Array(8); SP[1] = 0.0;
  const CP = new Float64Array(8); CP[1] = 1.0;
  const z = (n) => Array(n).fill(0.0);
  const CT = [0.0, 0.0, .33333333, .26666667, .25714286, .25396825, .25252525,
    ...z(3), .2, .22857142, .23809523, .24242424, ...z(4), .14285714,
    .19047619, .21212121, ...z(5), .11111111, .16161616, ...z(6),
    .09090909, ...z(14)];
  const G = [0.0, .304112, .024035, -.031518, -.041794, .016256, -.019523, 0., .021474, -.051253, .062130, -.045298,
    -.034407, -.004853, ...z(2), -.013381, -.024898, -.021795,
    -.019447, .003212, ...z(3), -.006496, .007008, -.000608, .021413,
    ...z(4), -.002044, .002775, .001051, ...z(5), .000697, .000227, ...z(6),
    .001115];
  const H = [...z(8), -.057989, .033124, .014870, -.011825,
    -.000796, -.005758, ...z(2), -.001579, -.004075, .010006,
    -.002, -.008735, ...z(3), .00021, .00043, .004597, -.003406, ...z(4),
    .001385, .002421, -.000118, ...z(5), -.001218, -.001116, ...z(6),
    -.000325];
  if (CT.length !== 49 || G.length !== 49 || H.length !== 49) throw new Error('MAGFIN DATA count');
  const one = (a) => { const t = new Float64Array(50); a.forEach((v, k) => { t[k + 1] = v; }); return t; };
  return { P, DP, SP, CP, AOR: new Float64Array(8), CT: one(CT), G: one(G), H: one(H), RD: 1.56905124, HC: 6371200. };
})();

export function magfin(lat, lon, height) {
  const { P, DP, SP, CP, AOR, CT, G, H, RD, HC } = MF;
  const ix = (n, m) => n + 7 * (m - 1);
  let P2 = lon, P1 = lat;
  if (P1 - RD > 0) { P1 = RD; P2 = 0; }
  else if (P1 - RD < 0 && P1 + RD < 0) { P1 = -RD; P2 = 0; }
  const PHI = P2;
  const AR = HC / (HC + height);
  const Cc = libm.sin(P1);
  const Ss = Math.sqrt(CP[1] - Cc * Cc);
  SP[2] = libm.sin(PHI);
  CP[2] = libm.cos(PHI);
  AOR[1] = AR * AR;
  AOR[2] = AOR[1] * AR;
  for (let M = 3; M <= 7; M++) {
    SP[M] = SP[2] * CP[M - 1] + CP[2] * SP[M - 1];
    CP[M] = CP[2] * CP[M - 1] - SP[2] * SP[M - 1];
    AOR[M] = AR * AOR[M - 1];
  }
  let BV = 0., BN = BV, BPHI = BV;
  for (let N = 2; N <= 7; N++) {
    const FN = N;
    let SUMR = 0., SUMT = SUMR, SUMP = SUMT;
    for (let M = 1; M <= N; M++) {
      if (N === M) {
        P[ix(N, N)] = Ss * P[ix(N - 1, N - 1)];
        DP[ix(N, N)] = Ss * DP[ix(N - 1, N - 1)] + Cc * P[ix(N - 1, N - 1)];
      } else if (N === 2) {
        P[ix(2, 1)] = Cc;
        DP[ix(2, 1)] = -Ss;
      } else {
        P[ix(N, M)] = Cc * P[ix(N - 1, M)] - CT[ix(N, M)] * P[ix(N - 2, M)];
        DP[ix(N, M)] = Cc * DP[ix(N - 1, M)] - Ss * P[ix(N - 1, M)] - CT[ix(N, M)] * DP[ix(N - 2, M)];
      }
      const FM = M - 1;
      const TS = G[ix(N, M)] * CP[M] + H[ix(N, M)] * SP[M];
      SUMR = SUMR + P[ix(N, M)] * TS;
      SUMT = SUMT + DP[ix(N, M)] * TS;
      SUMP = SUMP + FM * P[ix(N, M)] * (-G[ix(N, M)] * SP[M] + H[ix(N, M)] * CP[M]);
    }
    BV = BV + AOR[N] * FN * SUMR;
    BN = BN - AOR[N] * SUMT;
    BPHI = BPHI - AOR[N] * SUMP;
  }
  return [0, -BV, BN, -BPHI / Ss];
}

// NOISY: 2-D Fourier series in (latitude, east longitude) of map KJ
const NZ = { SX: new Float64Array(16), ZZ: new Float64Array(30) };
export function noisy(C, KJ, XLA, CEG) {
  const T = C.S.TWO;
  const { SX, ZZ } = NZ;
  const ALF = T.ABP[1 + 2 * (KJ - 1)];
  const BET = T.ABP[2 + 2 * (KJ - 1)];
  let LM, LN;
  if (KJ === 8) { LM = 15; LN = 10; } else { LM = 29; LN = 15; }
  let Q = .0087266466 * CEG;
  let C1 = libm.cos(Q), S1 = libm.sin(Q);
  SX[1] = S1;
  let CX = C1;
  for (let k = 2; k <= LN; k++) {
    const TX = SX[k - 1];
    SX[k] = TX * C1 + CX * S1;
    CX = CX * C1 - TX * S1;
  }
  for (let J = 1; J <= LM; J++) {
    let R = 0.;
    for (let k = 1; k <= LN; k++) R = R + SX[k] * T.P[J + 29 * (k - 1) + 464 * (KJ - 1)];
    ZZ[J] = R + T.P[J + 29 * 15 + 464 * (KJ - 1)];
  }
  Q = .01745329252 * (XLA + 90.);
  S1 = libm.sin(Q);
  C1 = libm.cos(Q);
  SX[1] = S1;
  CX = C1;
  let R = 0.;
  for (let k = 1; k <= LM; k++) {
    R = R + SX[1] * ZZ[k];
    const SS = SX[1] * C1 + CX * S1;
    CX = CX * C1 - SX[1] * S1;
    SX[1] = SS;
  }
  return R + ALF + BET * Q;
}

// ------------------------------------------------------------------ SANG
const NANGX = [0, 40, 34, 29, 24, 19, 14, 12, 9];
export function sang(C) {
  const S = C.S, D = S.DON, Y = S.RAYS;
  let ID = ftrunc(D.GCDKM / 2000. + 1.);
  ID = fmin(ID, 8);
  let IANG = NANGX[ID];
  if (D.AMIND > 0) {
    if (Y.ANG[IANG] - 10. - D.AMIND < 0) {
      for (let IA = 1; IA <= 40; IA++) {
        IANG = IA;
        if (Y.ANG[IANG] - 8.5 - D.AMIND >= 0) break;
      }
    }
  }
  Y.NANG = IANG;
}

// ------------------------------------------------------------------ GEOTIM / CNGTIM
// CNGTIM(TIME, XTHETA, ISW): returns [functionValue, newTIME]
export function cngtim(TIME, XTHETA, ISW) {
  if (XTHETA === 0) return [0, TIME];
  const THETA = XTHETA < 0 ? 360. + XTHETA : XTHETA;
  let INT1 = ftrunc(THETA / 180.);
  let INT2 = ftrunc(THETA / 360.);
  const FINT1 = INT1, FINT2 = INT2;
  const FISW = ISW;
  TIME = TIME + FISW * (THETA / 15.0 - FINT1 * 24. + FINT2 * 24.);
  INT1 = ftrunc((TIME - 23.99999999) / 24.0);
  INT2 = ftrunc(TIME / 24.0);
  const CNG = INT1 + INT2;
  if (TIME < 0) TIME = TIME + 24.;
  TIME = TIME - FINT2 * 24.;
  for (;;) {
    if (TIME < 0) { TIME = TIME + 24.; continue; }
    if (TIME - 24. > 0) { TIME = TIME - 24.; continue; }
    break;
  }
  return [CNG, TIME];
}

export function geotim(C, JT) {
  const S = C.S, D = S.DON, T = S.TIME, R = S.RON, G = S.GEOG, R2D = S.CON.R2D;
  let CKC = JT, TEMP;
  if (T.ITIM < 0) {
    TEMP = CKC;
    [, CKC] = cngtim(CKC, D.TLONG * R2D, -1);
    T.GMT = CKC;
  } else {
    T.GMT = CKC;
    [, CKC] = cngtim(CKC, D.TLONG * R2D, 1);
    TEMP = CKC;
  }
  T.IT = ftrunc(T.GMT);
  if (T.IT <= 0) T.IT = 24;
  T.UTIME[T.IT] = T.GMT;
  T.XLMT[T.IT] = TEMP;
  [, CKC] = cngtim(T.GMT, D.RLONG * R2D, 1);
  T.GMTR = CKC;
  for (let II = 1; II <= R.KM; II++) {
    [, CKC] = cngtim(T.GMT, R.CLONG[II] * R2D, 1);
    G.CLCK[II] = CKC;
  }
}

// ------------------------------------------------------------------ VIRTIM
const IC = [0, 1, 56, 117, 172, 248, 297];
const VT = { C: new Float64Array(9), S: new Float64Array(9) };
export function virtim(C) {
  const S = C.S, O = S.ONE, AB = S.TWO_AB.AB, COFION = O.COFION;
  const { C: Cc, S: Ss } = VT;
  const TIME = (15. * S.TIME.GMT - 180.) * S.CON.D2R;
  Cc[1] = libm.cos(TIME);
  Ss[1] = libm.sin(TIME);
  for (let JB = 2; JB <= 8; JB++) {
    Cc[JB] = Cc[1] * Cc[JB - 1] - Ss[1] * Ss[JB - 1];
    Ss[JB] = Cc[1] * Ss[JB - 1] + Ss[1] * Cc[JB - 1];
  }
  for (let IZ = 1; IZ <= 6; IZ++) {
    const J = O.IKIM[10 + 10 * (IZ - 1)];
    const I = O.IKIM[9 + 10 * (IZ - 1)] + 1;
    for (let JB = 1; JB <= I; JB++) {
      const ISUBB = O.IA[IZ] + (JB - 1) * O.IB[IZ];
      const ISUBA = IC[IZ] + JB - 1;
      AB[ISUBA] = COFION[ISUBB];
      for (let KA = 1; KA <= J; KA++) {
        const ISUBC = ISUBB + 2 * KA - 1;
        AB[ISUBA] = AB[ISUBA] + Ss[KA] * COFION[ISUBC] + Cc[KA] * COFION[ISUBC + 1];
      }
    }
  }
}

// ------------------------------------------------------------------ TIMVAR
export function timvar(C) {
  const S = C.S, T = S.TIME, K = S.CON, R = S.RON, G = S.GEOG, SUN = S.SSP.SUN, MONTH = S.SSP.MONTH;
  const SSL = (180. - 15. * T.GMT) * K.D2R;
  for (let II = 1; II <= R.KM; II++) {
    const CENLG = R.CLONG[II];
    const CENLAT = R.CLAT[II];
    const CENDOG = Math.abs(CENLAT - K.D2R * SUN[1 + 2 * (MONTH - 1)]);
    let SSP = SUN[2 + 2 * (MONTH - 1)] * K.D2R;
    const CENCAT = Math.abs(CENLAT - SSP);
    if (CENDOG - CENCAT > 0) SSP = SUN[1 + 2 * (MONTH - 1)] * K.D2R;
    let CLOCK = T.GMT + CENLG / .261799387;
    if (24. - CLOCK < 0) CLOCK = CLOCK - 24.;
    else if (CLOCK <= 0) CLOCK = CLOCK + 24.;
    G.CLCK[II] = CLOCK;
    let Z = CENLG - SSL;
    let CYCEN = libm.sin(CENLAT) * libm.sin(SSP) + libm.cos(CENLAT) * libm.cos(SSP) * libm.cos(Z);
    CYCEN = libm.acos(CYCEN);
    CYCEN = ef1var(C, CYCEN, II);
    const GM = Math.abs(R.GLAT[II]) * K.R2D - 45.;
    Z = CYCEN * K.R2D;
    if (CLOCK - 12.0 < 0) Z = -Z;
    Z = Z + 180.0;
    let YM = noisy(C, 8, GM, Z);
    if (YM - 2.0 < 0) YM = 2.0;
    G.RAT[II] = YM;
    const ABI = -.04 + libm.exp(-2.937 + .8445 * R.FI[1 + 3 * (II - 1)]);
    G.ABIY[II] = ABI;
  }
}

// EF1VAR: E and F1 parameters; returns |CYCEN| (argument is modified)
export function ef1var(C, CYCEN, II) {
  const S = C.S, R = S.RON, M = S.MFAC, D = S.DON, GA = S.A11.GAMMA, F1 = S.FONE, PSC = S.PSCA.PSC;
  const BETAE = 5.5, BETAF1 = 4.0;
  const SSN = D.SSN;
  versy(C, 6, 6, II);
  if (GA[6] - 0.36 < 0) GA[6] = 0.36 * Math.sqrt(1. + 0.0098 * SSN);
  const o = 3 * (II - 1);
  R.FI[1 + o] = GA[6] * PSC[1];
  R.HI[1 + o] = 110.;
  R.YI[1 + o] = R.HI[1 + o] / BETAE;
  CYCEN = Math.abs(CYCEN);
  const Z = CYCEN * S.CON.R2D;
  const COSZ = libm.cos(CYCEN);
  const COSDI = libm.cos(S.GEOG.GMDIP[II]);
  const ZMAX = F1.ACHI[1] + F1.BCHI[1] * SSN + (F1.ACHI[2] + F1.BCHI[2] * SSN) * COSDI;
  M.ZENMAX[II] = ZMAX;
  M.ZENANG[II] = Z;
  if (Z <= ZMAX) {
    R.FI[2 + o] = (F1.ANEW[1] + F1.BNEW[1] * SSN) + (F1.ANEW[2] + F1.BNEW[2] * SSN) * COSZ
      + (F1.ANEW[3] + F1.BNEW[3] * SSN) * COSZ * COSZ;
    R.FI[2 + o] = R.FI[2 + o] * PSC[2];
    R.HI[2 + o] = 165. + 0.6428 * Z;
    R.YI[2 + o] = R.HI[2 + o] / BETAF1;
  } else {
    R.FI[2 + o] = 0.0;
    R.HI[2 + o] = 0.0;
    R.YI[2 + o] = 0.0;
  }
  return CYCEN;
}

// VERSY: geographic variation of maps KIK..LIK at sample area II -> GAMMA(IZ)
const ICV = [0, 1, 56, 117, 172, 248, 297];
export function versy(C, KIK, LIK, II) {
  const S = C.S, R = S.RON, O = S.ONE, AB = S.TWO_AB.AB, GA = S.A11.GAMMA;
  const IKIM = (a, b) => O.IKIM[a + 10 * (b - 1)];
  const G = C.versyG;                 // G(76): local, not SAVEd; kept per run
  const C360 = 360. * S.CON.D2R;
  const CENLG = R.CLONG[II];
  const CENLAT = R.CLAT[II];
  const CLG = CENLG < 0 ? C360 + CENLG : CENLG;
  const GOB = libm.cos(CENLAT);
  for (let IZ = KIK; IZ <= LIK; IZ++) {
    const X = IZ === 6 ? CENLAT : S.GEOG.GMDIP[II];
    const Y = CLG;
    const I = IKIM(9, IZ) + 1;
    const K = IKIM(1, IZ);
    const SX = libm.sin(X);
    G[1] = 1.;
    G[2] = SX;
    if (K !== 1) {
      if (K >= 2) for (let KA = 2; KA <= K; KA++) G[KA + 1] = SX * G[KA];
    }
    let KDIF = IKIM(2, IZ) - K;
    if (KDIF !== 0) {
      let JG = 1;
      let CX = GOB;
      let T = Y;
      for (;;) {
        // label 150
        const KK = IKIM(JG, IZ) + 4;
        G[KK - 2] = CX * libm.cos(T);
        G[KK - 1] = CX * libm.sin(T);
        const LO = IKIM(JG + 1, IZ);
        if (KDIF - 2 !== 0) {
          if (LO - KK >= 0) {
            for (let KA = KK; KA <= LO; KA += 2) {
              G[KA] = SX * G[KA - 2];
              G[KA + 1] = SX * G[KA - 1];
            }
          }
        }
        // label 175
        if (JG === 8) break;
        KDIF = IKIM(JG + 2, IZ) - LO;
        if (KDIF === 0) break;
        CX = CX * GOB;
        JG = JG + 1;
        const FJ = JG;
        T = FJ * Y;
      }
    }
    // label 190
    let ISUBA = ICV[IZ];
    GA[IZ] = G[1] * AB[ISUBA];
    for (let JB = 2; JB <= I; JB++) {
      ISUBA = ICV[IZ] + JB - 1;
      GA[IZ] = GA[IZ] + AB[ISUBA] * G[JB];
    }
  }
}

// ------------------------------------------------------------------ F2VAR
export function f2var(C) {
  const S = C.S, R = S.RON, M = S.MFAC, G = S.GEOG, GA = S.A11.GAMMA, PSC = S.PSCA.PSC;
  const XF1 = 1.1, DELZ = 2.;
  for (let II = 1; II <= R.KM; II++) {
    const o = 3 * (II - 1);
    versy(C, 4, 5, II);
    M.F2M3[II] = GA[5];
    M.HPF2[II] = 1490. / GA[5] - 176.;
    R.FI[3 + o] = (GA[4] + 0.5 * G.GYZ[II]) * PSC[3];
    const ZMAX = M.ZENMAX[II];
    const Z = M.ZENANG[II];
    R.FI[2 + o] = fmin(R.FI[2 + o], R.FI[3 + o] - .2);
    const FC = 0.834 * R.FI[3 + o];
    const EC = R.FI[1 + o];
    let FCEC = FC / EC;
    FCEC = fmax(FCEC, 1.1);
    let RET = FCEC * libm.log((FCEC + 1.) / (FCEC - 1.));
    RET = (RET - 2.) * R.YI[1 + o];
    const FC1 = R.FI[2 + o];
    if (FC1 > 0) {
      let FFEC = FC / FC1;
      let RFT;
      if (ZMAX - DELZ - Z >= 0) {
        FFEC = fmax(FFEC, XF1);
        RFT = FFEC * libm.log((FFEC + 1.) / (FFEC - 1.));
        RFT = .5 * R.YI[2 + o] * (RFT - 2.);
      } else {
        FFEC = fmax(FFEC, XF1);
        const ZN = ZMAX - DELZ;
        const HN = 165. + .6428 * ZN;
        const YN = HN * (R.YI[2 + o] / R.HI[2 + o]);
        let RFN = FFEC * libm.log((FFEC + 1.) / (FFEC - 1.));
        RFN = .5 * YN * (RFN - 2.);
        const SZ = (Z - ZN) / DELZ;
        RFT = RFN * (1. - SZ);
        const HM = M.HPF2[II] - RET;
        const YM = HM / G.RAT[II];
        const DHN = (HM - YM) - (HN - YN);
        if (DHN > 0) {
          const DH = DHN * (1. - SZ);
          R.HI[2 + o] = (HM - YM) - DH + R.YI[2 + o];
          if (FC1 - FC > 0) {
            const Y1MAX = YN + (YM - YN) * (FC1 / R.FI[3 + o] - 0.834) / 0.166;
            R.YI[2 + o] = YN + (Y1MAX - YN) * SZ;
            R.HI[2 + o] = (HM - YM) - DH + R.YI[2 + o];
          }
        }
      }
      RET = RET + RFT;
    }
    R.HI[3 + o] = M.HPF2[II] - RET;
    R.YI[3 + o] = R.HI[3 + o] / G.RAT[II];
  }
}

// ------------------------------------------------------------------ ESIND
export function esind(C) {
  const S = C.S, R = S.RON, E = S.ES, GA = S.A11.GAMMA, PSC = S.PSCA.PSC;
  for (let II = 1; II <= R.KM; II++) {
    E.HS[II] = 110.;
    versy(C, 1, 3, II);
    const o = 3 * (II - 1);
    E.FS[1 + o] = GA[3] * PSC[4];
    E.FS[2 + o] = GA[2] * PSC[4];
    E.FS[3 + o] = GA[1] * PSC[4];
  }
}

// ------------------------------------------------------------------ IONSET
export function ionset(C) {
  const R = C.S.RON, FI = R.FI, YI = R.YI, HI = R.HI;
  const x = (j, i) => j + 3 * (i - 1);
  const cp = (a, b) => { FI[a] = FI[b]; YI[a] = YI[b]; HI[a] = HI[b]; };
  if (R.KM - 1 <= 0) R.KFX = 1;
  else if (R.KM - 3 <= 0) {
    R.KFX = 2;
    cp(x(3, 1), x(3, 2));
    cp(x(1, 2), x(1, 3));
    cp(x(2, 2), x(2, 3));
  } else {
    R.KFX = 3;
    cp(x(3, 1), x(3, 2));
    for (let I = 1; I <= 3; I++) cp(x(I, 2), x(I, 3));
    cp(x(1, 3), x(1, 5));
    cp(x(2, 3), x(2, 5));
    cp(x(3, 3), x(3, 4));
  }
  for (let K = 1; K <= R.KFX; K++) {
    if (FI[x(2, K)] > 0) {
      if (FI[x(2, K)] - FI[x(1, K)] - 0.2 <= 0 || FI[x(3, K)] - FI[x(2, K)] - 0.2 <= 0) {
        FI[x(2, K)] = 0.0; YI[x(2, K)] = 0.0; HI[x(2, K)] = 0.0;
      } else {
        HI[x(2, K)] = fmin(HI[x(2, K)], HI[x(3, K)]);
      }
    }
    const HDIF = HI[x(3, K)] - HI[x(1, K)] - 2.;
    YI[x(3, K)] = fmin(YI[x(3, K)], HDIF);
  }
}

// ------------------------------------------------------------------ SETOUT
export function setout(C) {
  const S = C.S, M = S.MUFS, O = S.OUTPRT, T = S.TIME, METHOD = S.ION.METHOD, ITRUN = S.METSET.ITRUN;
  for (let ICR = 1; ICR <= 24; ICR++) {
    T.UTIME[ICR] = -1.; M.EMUF[ICR] = -1.; M.F1MUF[ICR] = -1.; M.F2MUF[ICR] = -1.;
    M.ESMUF[ICR] = -1.; M.ALLMUF[ICR] = -1.; M.FOT[ICR] = -1.; M.XLUF[ICR] = -1.;
    M.HPF[ICR] = -1.; M.ANGMUF[ICR] = -1.;
  }
  O.GRPTYP = 1.;
  O.LINES = O.LINMAX;
  O.NLINE = O.LINMAX;
  for (let L = 1; L <= 15; L++) O.LINTOP[L] = -1;
  for (let L = 1; L <= 26; L++) O.LINBOT[L] = -1;
  if (METHOD !== 23) {
    let NTOP = 3, NBOD = 1;
    if (ITRUN === 3 || ITRUN === 4) NTOP = 3;
    else if (ITRUN === 8) NTOP = 6;
    else if (METHOD === 16) { NTOP = 7; NBOD = 13; }
    else if (METHOD === 17) NTOP = 7;
    else if (METHOD === 18) NTOP = 6;
    else if (METHOD === 19) { NTOP = 3; NBOD = 5; }
    else if (METHOD === 20 || METHOD === 21 || METHOD === 22) { NTOP = 7; NBOD = 21; }
    else if (METHOD === 24) NTOP = 6;
    else if (METHOD === 25) { NTOP = 6; NBOD = 22; }
    for (let L = 1; L <= NTOP; L++) O.LINTOP[L] = 1;
    let jump = false;
    if (METHOD === 17 || METHOD === 18) {
      NBOD = 6;
      for (const L of [1, 2, 5, 7, 10, METHOD === 17 ? 12 : 14]) O.LINBOT[L] = 1;
      jump = true;
    } else if (METHOD === 24) {
      NBOD = 1;
      O.LINBOT[12] = 1;
      jump = true;
    }
    if (!jump) for (let L = 1; L <= NBOD; L++) O.LINBOT[L] = 1;
    O.LINTOP[15] = NTOP;
    O.LINBOT[26] = NBOD;
  }
  // label 515
  if (O.LINTYP > 0) {
    for (let L = 1; L <= 15; L++) O.LINTOP[L] = -1;
    let NTOP = 0;
    for (let L = 1; L <= 14; L++) {
      const IT = O.LINTP[L];
      if (IT > 0 && IT - 14 <= 0) { O.LINTOP[IT] = 1; NTOP += 1; }
    }
    O.LINTOP[15] = NTOP;
  }
  if (O.LINBYP > 0) {
    for (let L = 1; L <= 26; L++) O.LINBOT[L] = -1;
    let NBOD = 0;
    for (let L = 1; L <= 14; L++) {
      const IT = O.LINBD[L];
      if (IT > 0 && IT - 25 <= 0) { O.LINBOT[IT] = 1; NBOD += 1; }
    }
    O.LINBOT[26] = NBOD;
  }
}

// ------------------------------------------------------------------ REDAILY
// Daily foF2 coefficients (MONTH card with a day, e.g. 10.15): F2COF from the
// 9 harmonic sets of fof2daly.asc, for day-of-year and sunspot number.
const MONN = [0, 1, 32, 60, 91, 121, 152, 182, 213, 244, 274, 305, 335, 366];
export function redaily(C, SSN, MONTH, IDAY) {
  const F2COF = C.S.ONE.F2COF;
  const X = C.data.coeffs.daily;
  const PI2 = 6.283185307;
  const DJR = (MONN[MONTH] + IDAY - 16) * PI2 / 365.0;
  for (let I = 1; I <= 13; I++) for (let J = 1; J <= 76; J++) F2COF[I + 13 * (J - 1)] = 0.0;
  const c = new Float64Array(10);
  c[1] = 1.;
  c[2] = libm.cos(DJR);
  c[3] = libm.sin(DJR);
  const C2 = powc(c[2], 2);
  const S2 = powc(c[3], 2);
  c[4] = C2 - S2;
  c[5] = 2.0 * c[3] * c[2];
  c[6] = c[2] * (4.0 * C2 - 3.0);
  c[7] = c[3] * (3.0 - 4.0 * S2);
  c[8] = 1.0 + 8.0 * C2 * (C2 - 1.);
  c[9] = c[5] * (4.0 * C2 - 2.0);
  const TFLUX = 63.7493 + 0.7274 * SSN + 0.000895 * SSN * SSN;
  for (let K = 1; K <= 9; K++) {
    const XS = X[K - 1];
    for (let I = 1; I <= 13; I++) {
      for (let J = 1; J <= 76; J++) {
        const o = I + 13 * (J - 1);
        F2COF[o] = F2COF[o] + (XS[o - 1] + XS[o - 1 + 988] * TFLUX) * c[K];
      }
    }
  }
}
