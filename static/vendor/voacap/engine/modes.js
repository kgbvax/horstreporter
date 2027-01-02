// Ionograms, reflectrix, mode finding and short-path mode losses.
// Ports of voacapw/{selmod, genion, fobby, alosfv, setlng, sigdis
// (SIGDIS_orig), findf, penang, fdist, inmuf, regmod, esmod, esreg,
// allmodes}.for
import { fmt, ftrunc, ipow, fmax, fmin, FortranStop, aif } from './fortran.js';
import { gethp, bendy, pen, xlin } from './muf.js';
import { gain, pwrdb, prbmuf, syssy } from './noise.js';
import * as libm from './libm.js';

const x3 = (j, k) => j + 3 * (k - 1);          // FI/YI/HI (3,5), FS (3,5), DELPEN(3,5)
const x30 = (i, k) => i + 30 * (k - 1);        // HPRIM/HTRUE/FVERT/AFAC (30,5)
const x45 = (i, k) => i + 45 * (k - 1);        // REFLX/LOSX (45,3)
const x6 = (i, k) => i + 6 * (k - 1);          // MODES (6,3)
const xfob = (a, h, k) => a + 40 * (h - 1) + 1200 * (k - 1);   // IFOB(40,30,5)

// ------------------------------------------------------------------ SELMOD
export function selmod(C) {
  const R = C.S.RON, F = C.S.FRQ, FI = R.FI;
  if (R.KFX === 1) F.JMODE = 1;
  else if (R.KFX === 2) F.JMODE = FI[x3(1, 1)] > FI[x3(1, 2)] ? 2 : 1;
  else {
    const DELFI = FI[x3(3, 1)] - FI[x3(3, 3)];
    if (Math.abs(DELFI) < 0.01) F.JMODE = FI[x3(1, 1)] > FI[x3(1, 3)] ? 3 : 1;
    else F.JMODE = DELFI > 0. ? 3 : 1;
  }
}

// ------------------------------------------------------------------ GENION
const HTE_T = [0, 70.00, 84.51, 88.52, 93.00, 94.26, 95.71, 97.68, 100.27, 104.22, 107.19];
const HPE_T = [0, 70.00, 87.40, 94.00, 98.68, 100.20, 102.65, 107.15, 113.74, 125.25, 140.03];
export function genion(C, K) {
  const S = C.S, R = S.RON, FI = R.FI, FV = R.FVERT;
  const XTAIL = .85;
  const FEX = FI[x3(1, K)] * Math.sqrt(1. - XTAIL * XTAIL);
  const v = (i) => x30(i, K);
  FV[v(1)] = .01;
  FV[v(4)] = FEX;
  let FDIF = (FV[v(4)] - FV[v(1)]) / 3.;
  FV[v(2)] = FV[v(1)] + FDIF;
  FV[v(3)] = FV[v(2)] + FDIF;
  FV[v(9)] = .957 * FI[x3(1, K)];
  FV[v(10)] = 0.99 * FI[x3(1, K)];
  FDIF = (FV[v(9)] - FV[v(4)]) / 5.;
  FV[v(5)] = FV[v(4)] + FDIF;
  FV[v(6)] = FV[v(5)] + FDIF;
  FV[v(7)] = FV[v(6)] + FDIF;
  FV[v(8)] = FV[v(7)] + FDIF;
  FV[v(11)] = 1.05 * FI[x3(1, K)];
  FV[v(30)] = 0.99 * FI[x3(3, K)];
  FV[v(29)] = 0.98 * FI[x3(3, K)];
  FV[v(28)] = 0.96 * FI[x3(3, K)];
  FV[v(27)] = 0.92 * FI[x3(3, K)];
  if (FI[x3(2, K)] <= 0) {
    FDIF = (FV[v(27)] - FV[v(11)]) / 16.;
    for (let IF = 12; IF <= 26; IF++) FV[v(IF)] = FV[v(IF - 1)] + FDIF;
  } else {
    FV[v(20)] = 0.99 * FI[x3(2, K)];
    FDIF = (FV[v(20)] - FV[v(11)]) / 9.;
    for (let IF = 12; IF <= 19; IF++) FV[v(IF)] = FV[v(IF - 1)] + FDIF;
    FV[v(21)] = 1.01 * FI[x3(2, K)];
    FDIF = (FV[v(27)] - FV[v(21)]) / 6.;
    for (let IF = 22; IF <= 26; IF++) FV[v(IF)] = FV[v(IF - 1)] + FDIF;
  }
  if (S.MFAC.IEDP < 0) {
    for (let IF = 1; IF <= 30; IF++) {
      const [HPX, HTX] = gethp(C, FV[v(IF)]);
      R.HPRIM[v(IF)] = HPX;
      R.HTRUE[v(IF)] = HTX;
    }
    return;
  }
  for (let IF = 1; IF <= 10; IF++) {
    R.HTRUE[v(IF)] = HTE_T[IF];
    R.HPRIM[v(IF)] = HPE_T[IF];
  }
  for (let IF = 11; IF <= 30; IF++) {
    const FN = FV[v(IF)] * FV[v(IF)];
    R.HTRUE[v(IF)] = xlin(FN, R.FNSQ, R.HTR, 50, 1);
  }
  if (FI[x3(2, K)] <= 0) {
    for (let IF = 11; IF <= 30; IF++) {
      const FN = FV[v(IF)];
      R.HPRIM[v(IF)] = R.HI[x3(3, K)] - R.YI[x3(3, K)] + bendy(C, 3, K, FN)
        + (pen(C, 1, K, FN) - 2. * R.YI[x3(1, K)]);
    }
  } else {
    for (let IF = 11; IF <= 30; IF++) {
      const [HPX] = gethp(C, FV[v(IF)]);
      R.HPRIM[v(IF)] = HPX;
    }
  }
}

// ------------------------------------------------------------------ FOBBY
export function fobby(C, K) {
  const S = C.S, R = S.RON, Y = S.RAYS, K0 = S.CON;
  for (let IA = 1; IA <= Y.NANG; IA++) {
    const DEL = Y.ANG[IA] * K0.D2R;
    const RCOSD = K0.RZ * libm.cos(DEL);
    for (let IH = 1; IH <= 30; IH++) {
      const FV = R.FVERT[x30(IH, K)];
      const SPHE = RCOSD / (K0.RZ + R.HTRUE[x30(IH, K)]);
      let SQCOS = 1. - SPHE * SPHE;
      SQCOS = fmax(.000001, SQCOS);
      const CPHE = Math.sqrt(SQCOS);
      const FREQ = FV / CPHE;
      Y.IFOB[xfob(IA, IH, K)] = 1000. * FREQ;      // INTEGER assignment truncates
    }
  }
}

// ------------------------------------------------------------------ ALOSFV
export function alosfv(C, K) {
  const S = C.S, R = S.RON, M = S.MUFS, A = C.alosfvA;   // DATA A, SAVEd and modified
  const HT = R.HTRUE, HPR = R.HPRIM, AF = R.AFAC, YI = R.YI;
  const HM = [0, 0, 0];
  HM[1] = M.HPMUF[1] - M.HTMUF[1];
  let HZ = R.HI[x3(1, K)] - YI[x3(1, K)];
  // CF is unset when no E-layer height qualifies.  gfortran keeps CF in the
  // callee-saved register d9, and no routine between main and here uses d9,
  // so the stale value read by A(2) = CF is the process-startup d9 (0).
  let CF = 0;
  for (let IH = 1; IH <= 10; IH++) {
    if (HT[x30(IH, K)] - M.HTMUF[1] <= 0) { AF[x30(IH, K)] = 0.0; continue; }
    let ZEXP = -2. * (HT[x30(IH, K)] - HZ) / YI[x3(1, K)];
    ZEXP = fmax(ZEXP, -10.);
    CF = A[1] * libm.exp(ZEXP);
    AF[x30(IH, K)] = CF * (HPR[x30(IH, K)] - HT[x30(IH, K)] - HM[1]);
  }
  if (R.FI[x3(2, K)] <= 0) {
    A[2] = CF;
    HZ = HT[x30(11, K)];
    HM[2] = HPR[x30(13, K)] - HT[x30(13, K)];
    for (let IH = 11; IH <= 12; IH++) {
      let ZEXP = -2. * (HT[x30(IH, K)] - HZ) / YI[x3(3, K)];
      ZEXP = fmax(ZEXP, -10.);
      CF = A[2] * libm.exp(ZEXP);
      CF = fmax(CF, 0.05);
      AF[x30(IH, K)] = CF * (HPR[x30(IH, K)] - HT[x30(IH, K)] - HM[2]);
    }
    AF[x30(13, K)] = 0.0;
    A[3] = 0.1;
    HM[2] = M.HPMUF[3] - M.HTMUF[3];
    for (let IH = 14; IH <= 30; IH++) {
      if (HT[x30(IH, K)] - M.HTMUF[3] <= 0) { AF[x30(IH, K)] = 0.0; continue; }
      let ZEXP = -2. * (HT[x30(IH, K)] - HZ) / YI[x3(3, K)];
      ZEXP = fmax(ZEXP, -10.);
      CF = A[3] * libm.exp(ZEXP);
      CF = fmax(CF, 0.5);
      AF[x30(IH, K)] = CF * (HPR[x30(IH, K)] - HT[x30(IH, K)] - HM[2]);
    }
  } else {
    A[2] = CF;
    HZ = HT[x30(11, K)];
    HM[2] = HPR[x30(13, K)] - HT[x30(13, K)];
    for (let IH = 11; IH <= 12; IH++) {
      let ZEXP = -2. * (HT[x30(IH, K)] - HZ) / YI[x3(2, K)];
      ZEXP = fmax(ZEXP, -10.);
      CF = A[2] * libm.exp(ZEXP);
      CF = fmax(CF, 0.05);
      AF[x30(IH, K)] = CF * (HPR[x30(IH, K)] - HT[x30(IH, K)] - HM[2]);
    }
    AF[x30(13, K)] = 0.0;
    A[2] = 0.1;
    let HTM = M.HTMUF[2];
    let HTP = M.HPMUF[2];
    HM[2] = HTP - HTM;
    for (let IH = 14; IH <= 20; IH++) {
      if (HT[x30(IH, K)] - HTM <= 0) { AF[x30(IH, K)] = 0.0; continue; }
      let ZEXP = -2. * (HT[x30(IH, K)] - HZ) / YI[x3(2, K)];
      ZEXP = fmax(ZEXP, -10.);
      CF = A[3] * libm.exp(ZEXP);
      CF = fmax(CF, 0.05);
      AF[x30(IH, K)] = CF * (HPR[x30(IH, K)] - HT[x30(IH, K)] - HM[2]);
    }
    A[3] = CF;
    HZ = HT[x30(21, K)];
    HM[2] = HPR[x30(23, K)] - HT[x30(23, K)];
    for (let IH = 21; IH <= 22; IH++) {
      let ZEXP = -2. * (HT[x30(IH, K)] - HZ) / YI[x3(3, K)];
      ZEXP = fmax(ZEXP, -10.);
      CF = A[3] * libm.exp(ZEXP);
      CF = fmax(0.05, CF);
      AF[x30(IH, K)] = CF * (HPR[x30(IH, K)] - HT[x30(IH, K)] - HM[2]);
    }
    AF[x30(23, K)] = 0.0;
    A[3] = 0.1;
    HTM = M.HTMUF[3];
    HTP = M.HPMUF[3];
    HM[2] = HTP - HTM;
    for (let IH = 24; IH <= 30; IH++) {
      if (HT[x30(IH, K)] - HTM <= 0) { AF[x30(IH, K)] = 0.0; continue; }
      let ZEXP = -2. * (HT[x30(IH, K)] - HZ) / YI[x3(3, K)];
      ZEXP = fmax(ZEXP, -10.);
      CF = A[3] * libm.exp(ZEXP);
      CF = fmax(CF, .05);
      AF[x30(IH, K)] = CF * (HPR[x30(IH, K)] - HT[x30(IH, K)] - HM[2]);
    }
  }
  for (let IH = 1; IH <= 30; IH++) AF[x30(IH, K)] = fmax(0., AF[x30(IH, K)]);
}

// ------------------------------------------------------------------ SETLNG
export function setlng(C) {
  const S = C.S, R = S.RON, G = S.GEOG, E = S.ES, Y = S.RAYS;
  if (R.KFX >= 3) return;
  const copyArea = (IS, src) => {
    R.CLAT[IS] = R.CLAT[src]; R.CLONG[IS] = R.CLONG[src]; R.GLAT[IS] = R.GLAT[src];
    R.RD[IS] = R.RD[src]; G.GYZ[IS] = G.GYZ[src]; G.RAT[IS] = G.RAT[src];
    G.GMDIP[IS] = G.GMDIP[src]; G.CLCK[IS] = G.CLCK[src]; G.ABIY[IS] = G.ABIY[src];
    G.ARTIC[IS] = G.ARTIC[src]; G.SIGPAT[IS] = G.SIGPAT[src]; G.EPSPAT[IS] = G.EPSPAT[src];
    E.HS[IS] = E.HS[src];
    for (let IL = 1; IL <= 3; IL++) {
      E.FS[x3(IL, IS)] = E.FS[x3(IL, src)];
      R.FI[x3(IL, IS)] = R.FI[x3(IL, src)];
      R.YI[x3(IL, IS)] = R.YI[x3(IL, src)];
      R.HI[x3(IL, IS)] = R.HI[x3(IL, src)];
    }
  };
  const copyProfile = (IS, src) => {
    for (let IL = 1; IL <= 30; IL++) {
      R.HPRIM[x30(IL, IS)] = R.HPRIM[x30(IL, src)];
      R.HTRUE[x30(IL, IS)] = R.HTRUE[x30(IL, src)];
      R.FVERT[x30(IL, IS)] = R.FVERT[x30(IL, src)];
      R.AFAC[x30(IL, IS)] = R.AFAC[x30(IL, src)];
      for (let IA = 1; IA <= 40; IA++) Y.IFOB[xfob(IA, IL, IS)] = Y.IFOB[xfob(IA, IL, src)];
    }
  };
  if (R.KFX <= 1) {
    for (let IS = 2; IS <= 5; IS++) copyArea(IS, 1);
    for (let IS = 2; IS <= 3; IS++) copyProfile(IS, 1);
  } else {
    for (let IS = 4; IS <= 5; IS++) copyArea(IS, 3);
    copyProfile(3, 2);
  }
}

// ------------------------------------------------------------------ SIGDIS (original)
export function sigdis(C) {
  const S = C.S, R = S.RON, G = S.GEOG, SD = S.SIGD, T = S.TON, M = S.MUFS;
  let GLAV = 0.0;
  const KFXX = R.KFX;
  const XKF = KFXX;
  let XADJ = 0.0, XSU = 0.0, XSL = 0.0, XFMP = 0.0, XSUP = 0.0, XSLP = 0.0, AC = 0.0;
  SD.FEAV = 0.0;
  const v8 = C.versn[7];
  const alex = v8 === 'A' || v8 === 'a';
  for (let K = 1; K <= KFXX; K++) {
    G.ABIY[K] = -0.04 + libm.exp(-2.937 + 0.8445 * R.FI[x3(1, K)]);
    if (!(v8 === 'I' || v8 === 'a')) G.ABIY[K] = fmax(0.1, G.ABIY[K]);
    let IDP = 2;
    if (S.DON.GCDKM > 2500.) IDP = 5;
    const KX = alex ? [0, 1, 3, 5][K] : K;                // SIGDIS_alex: GLAT/CLCK(LX(K))
    const [ADJ, SU, SL, FMP, SUP, SLP] = syssy(C, R.GLAT[KX], G.CLCK[KX], IDP);
    T.ADJ = ADJ; T.SU = SU; T.SL = SL;
    XADJ = XADJ + ADJ;
    XSU = XSU + SU;
    XSL = XSL + SL;
    XFMP = XFMP + FMP;
    XSUP = XSUP + SUP;
    XSLP = XSLP + SLP;
    SD.FEAV = SD.FEAV + R.FI[x3(1, K)];
    AC = AC + G.ABIY[K];
    G.ARTIC[K] = ADJ;
    GLAV = GLAV + Math.abs(R.GLAT[KX]);
  }
  GLAV = GLAV / XKF;
  SD.AGLAT = GLAV;
  SD.ACAV = AC / XKF;
  SD.FEAV = SD.FEAV / XKF;
  T.ADJ = XADJ / XKF;
  T.SU = XSU / XKF;
  T.SL = XSL / XKF;
  T.ADS = XFMP / XKF;
  T.SUS = XSUP / XKF;
  T.SLS = XSLP / XKF;
  const K = S.FRQ.JMODE;
  SD.HTLOSS = 88.;
  SD.XVE = xlin(90., R.HTRUE, R.FVERT, 30, K);
  SD.XVE = SD.XVE / R.FI[x3(1, K)];
  SD.XNUZ = 63.07;
  SD.HNU = 4.39;
  if (SD.FEAV - 2.0 > 0) { SD.AFE = 1.359; SD.BFE = 8.617; }
  else if (SD.FEAV - 0.5 <= 0) { SD.AFE = 0.0; SD.BFE = 0.0; }
  else { SD.AFE = 1.359 * (SD.FEAV - 0.5) / 1.5; SD.BFE = 8.617 * (SD.FEAV - 0.5) / 1.5; }
  GLAV = GLAV * S.CON.R2D;
  let FTAB;
  if (GLAV - 40. <= 0) FTAB = M.YFOT[3];
  else if (GLAV - 50. <= 0) {
    FTAB = M.YFOT[3];
    FTAB = FTAB - (GLAV - 40.) * (FTAB - 10.) / 10.;
  } else FTAB = 10.;
  let ESLSM = 0.0, PES;
  if (M.YMUF[4] > 0.) {
    PES = prbmuf(C, FTAB, M.YMUF[4], M.YMUF[4], 4);
    PES = fmax(0.1, PES);
    PES = fmin(0.9, PES);
    ESLSM = -10. * libm.log10(1. - PES);
  }
  let PF2 = prbmuf(C, FTAB, M.YMUF[3], M.YMUF[3], 3);
  PF2 = fmax(0.1, PF2);
  const F2LSM = -10. * libm.log10(PF2);
  if ((S.INFORM.INFO & 2) > 0) {
    C.w99('(A,A,3F6.2)', ' "SIGDIS" OTM(F2 NO SEC) LOSS E', 'XCL FROM TAB 6 FTAB,YMUF,LOS=', FTAB, M.YMUF[3], F2LSM);
  }
  SD.ASM = T.ADJ - ESLSM - F2LSM;
  SD.ASM = fmax(SD.ASM, 0.0);
  PES = 0.0;
  if (M.YFOT[4] > 0.) {
    PES = prbmuf(C, FTAB, M.YFOT[4], M.YFOT[4], 4);
    PES = fmax(0.1, PES);
    PES = fmin(0.9, PES);
  }
  PF2 = prbmuf(C, FTAB, M.YHPF[3], M.YHPF[3], 3);
  PF2 = fmax(0.1, PF2);
  SD.DSU = 1.28 * T.SL - (+10. * libm.log10(1. - PES) + ESLSM)
    - (+10. * libm.log10(PF2) + F2LSM);
  SD.DSU = fmax(SD.DSU, 0.5);
  PES = 0.0;
  if (M.YHPF[4] > 0.) {
    PES = prbmuf(C, FTAB, M.YHPF[4], M.YHPF[4], 4);
    PES = fmax(0.1, PES);
    PES = fmin(0.9, PES);
  }
  PF2 = prbmuf(C, FTAB, M.YFOT[3], M.YFOT[3], 3);
  PF2 = fmax(0.1, PF2);
  SD.DSL = 1.28 * T.SU - (-10. * libm.log10(1. - PES) - ESLSM)
    - (-10. * libm.log10(PF2) - F2LSM);
  SD.DSL = fmax(1., SD.DSL);
}

// ------------------------------------------------------------------ PENANG
export function penang(C, K) {
  const S = C.S, R = S.RON, X = S.REFLX, RZ = S.CON.RZ, R2D = S.CON.R2D;
  const FREQ = S.FRQ.FREQ, FMHZ = FREQ;
  const DP = X.DELPEN;
  let HT = R.HTRUE[x30(10, K)];
  let FV = R.FVERT[x30(10, K)];
  let FRAT = FV / FREQ;
  FRAT = FRAT * FRAT;
  if (aif(FRAT - 0.9999) >= 0) {
    DP[x3(1, K)] = 89.9; DP[x3(2, K)] = 90.0; DP[x3(3, K)] = 90.0;
    return;
  }
  let CDEL = (RZ + HT) * Math.sqrt(1. - FRAT) / RZ;
  DP[x3(1, K)] = CDEL - .999999 <= 0 ? libm.acos(CDEL) * R2D : 0.0;
  let goF2;
  if (R.FI[x3(2, K)] <= 0) {
    DP[x3(2, K)] = DP[x3(1, K)];
    goF2 = true;
  } else {
    // label 180: cusp for F1
    HT = R.HTRUE[x30(20, K)];
    FV = R.FVERT[x30(20, K)];
    FRAT = FV / FREQ;
    FRAT = FRAT * FRAT;
    if (aif(FRAT - 0.9999) >= 0) {
      DP[x3(2, K)] = 89.9;
      DP[x3(3, K)] = 90.;
      return;
    }
    CDEL = (RZ + HT) * Math.sqrt(1. - FRAT) / RZ;
    DP[x3(2, K)] = CDEL - .999999 <= 0 ? libm.acos(CDEL) * R2D : 0.;
    goF2 = true;
  }
  if (goF2) {
    // label 155
    if (R.FVERT[x30(30, K)] - FREQ + 0.0001 >= 0) { DP[x3(3, K)] = 89.9; return; }
    const m = (i) => { const r = R.FVERT[x30(i, K)] / FMHZ; return (RZ + R.HTRUE[x30(i, K)]) * Math.sqrt(1.0 - r * r); };
    const XM28 = m(28), XM29 = m(29), XM30 = m(30);
    if (XM30 - XM29 < 0) {
      CDEL = XM29 - XM28 < 0 ? XM28 / RZ : XM29 / RZ;
    } else {
      CDEL = XM30 - XM28 < 0 ? XM28 / RZ : XM30 / RZ;
    }
    if (CDEL - .999999 <= 0) DP[x3(3, K)] = libm.acos(CDEL) * R2D;
    else {
      DP[x3(3, K)] = 0.0;
      X.DSKPKM[K] = -1.;
      X.DMAXKM[K] = -1.;
    }
  }
}

// ------------------------------------------------------------------ FINDF
const ITYPE = [0, 1, 2, 3];
export function findf(C, K) {
  const S = C.S, R = S.RON, X = S.REFLX, Y = S.RAYS, D = S.DON, L = S.LOSX, K0 = S.CON;
  const FREQ = S.FRQ.FREQ;
  const JFHZ = ftrunc(1000. * FREQ);
  X.DMAXKM[K] = 0.;
  X.DSKPKM[K] = 10000.;
  for (let IA = 1; IA <= 45; IA++) {
    X.HPFLX[x45(IA, K)] = 0.;
    X.DELFX[x45(IA, K)] = 0.;
    X.GDFLX[x45(IA, K)] = 0.;
  }
  const FC2 = R.FI[x3(3, K)] * R.FI[x3(3, K)];
  penang(C, K);
  const INFO = S.INFORM.INFO;
  const trace = (INFO & 32) > 0 || (INFO & 8) > 0;
  if (trace) {
    C.w99('(A1,/,/,18X,8H  FREQ  ,F7.3,8H   NANG ,I4,8H  AMIND ,F6.2,/,31X,12HCONTROL AREA,I4,/,16X,20HPENETRATION ANGLES  ,3F8.3)',
      '\f', FREQ, Y.NANG, D.AMIND, K, X.DELPEN[x3(1, K)], X.DELPEN[x3(2, K)], X.DELPEN[x3(3, K)]);
    C.w99("(/,A,A,/)", '  IDX  CUSP  DISTANCE  ANGLE V', 'IRTUAL M.CORR   TRUE  MODE  FVERT COLL-ADJ');
  }
  let IA = 0, IAF = 1, ICUSP = -1, IL = 1, IH = 1, ILOW = 1, IHIGH = 10;
  let FV = 0, HP = 0;
  const ifob = (a, h) => Y.IFOB[xfob(a, h, K)];
  let lab = 275;
  for (;;) {
    switch (lab) {
      case 225:
        IH = 11; ILOW = 11;
        if (R.FI[x3(2, K)] <= 0) { IL = 3; ICUSP = -1; IHIGH = 30; }
        else { IL = 2; ICUSP = -1; IHIGH = 20; }
        lab = 275; break;
      case 255:
        IL = 3; ICUSP = -1; ILOW = IHIGH + 1; IHIGH = 30; IH = 21;
        lab = 275; break;
      case 265:
        lab = IL === 1 ? 225 : IL === 2 ? 255 : 400; break;
      case 275:
        if (X.DELPEN[x3(IL, K)] <= 0) { lab = 265; break; }
        if (X.DELPEN[x3(IL, K)] - 89.99 > 0) { lab = 400; break; }
        IA = IA + 1;
        if (IA - Y.NANG > 0) { lab = 400; break; }
        if (X.DELPEN[x3(IL, K)] - Y.ANG[IA] <= 0) { lab = 345; break; }
        lab = 305; break;
      case 305:
        if (ifob(IA, ILOW) - JFHZ < 0) {
          if (IH - IHIGH < 0) {
            const d = ifob(IA, IH) - JFHZ;
            lab = d < 0 ? 335 : d === 0 ? 325 : 330;
          } else lab = 275;
        } else lab = 325;
        break;
      case 325:
        X.DELFX[x45(IAF, K)] = Y.ANG[IA];
        X.HTFLX[x45(IAF, K)] = R.HTRUE[x30(IH, K)];
        X.AFFLX[x45(IAF, K)] = R.AFAC[x30(IH, K)];
        FV = R.FVERT[x30(IH, K)];
        HP = R.HPRIM[x30(IH, K)];
        X.IMODE[x45(IAF, K)] = ITYPE[IL];
        lab = 375; break;
      case 330:
        IH = IH + 1;
        lab = 305; break;
      case 335:
        lab = ifob(IA, IH + 1) - JFHZ < 0 ? 330 : 340; break;
      case 340: {
        let SLOPD = ifob(IA, IH + 1) - ifob(IA, IH);
        SLOPD = fmax(1., SLOPD);
        let SLOPE = JFHZ - ifob(IA, IH);
        SLOPE = SLOPE / SLOPD;
        const h = (A) => A[x30(IH, K)] + SLOPE * (A[x30(IH + 1, K)] - A[x30(IH, K)]);
        X.HTFLX[x45(IAF, K)] = h(R.HTRUE);
        FV = h(R.FVERT);
        X.DELFX[x45(IAF, K)] = Y.ANG[IA];
        HP = h(R.HPRIM);
        X.AFFLX[x45(IAF, K)] = h(R.AFAC);
        X.IMODE[x45(IAF, K)] = ITYPE[IL];
        lab = 375; break;
      }
      case 345:
        X.DELFX[x45(IAF, K)] = X.DELPEN[x3(IL, K)];
        X.HTFLX[x45(IAF, K)] = R.HTRUE[x30(IHIGH, K)];
        X.AFFLX[x45(IAF, K)] = R.AFAC[x30(IHIGH, K)];
        FV = R.FVERT[x30(IHIGH, K)];
        HP = R.HPRIM[x30(IHIGH, K)];
        IA = IA - 1;
        ICUSP = 0;
        X.IMODE[x45(IAF, K)] = ITYPE[IL];
        lab = 375; break;
      case 350:
        if (IL - 3 >= 0) { lab = 400; break; }
        if (X.DELPEN[x3(IL, K)] - 89.9 >= 0) { lab = 400; break; }
        X.DELFX[x45(IAF, K)] = X.DELFX[x45(IAF - 1, K)] + .001;
        X.HTFLX[x45(IAF, K)] = R.HTRUE[x30(IHIGH + 1, K)];
        X.AFFLX[x45(IAF, K)] = R.AFAC[x30(IHIGH + 1, K)];
        FV = R.FVERT[x30(IHIGH + 1, K)];
        HP = R.HPRIM[x30(IHIGH + 1, K)];
        ICUSP = 1;
        X.IMODE[x45(IAF, K)] = R.FI[x3(2, K)] <= 0 ? ITYPE[3] : ITYPE[IL + 1];
        lab = 375; break;
      case 375: {
        const DEL = X.DELFX[x45(IAF, K)] * K0.D2R;
        const RCOSD = K0.RZ * libm.cos(DEL);
        const XFSQ = FREQ * FREQ / FC2;
        const HT = X.HTFLX[x45(IAF, K)];
        const XMUT = 1. - FV * FV / (FREQ * FREQ);
        const XHP = (HP - HT) / K0.RZ;
        const SPH = XFSQ * XMUT * XHP * (HT + 2. * (K0.RZ + HT) * XHP);
        HP = HP + SPH;
        let PHE = RCOSD / (K0.RZ + HP);
        PHE = libm.asin(PHE);
        const GDR = 2. * K0.RZ * (K0.PIO2 - DEL - PHE);
        X.GDFLX[x45(IAF, K)] = GDR;
        X.HPFLX[x45(IAF, K)] = HP;
        X.FVFLX[x45(IAF, K)] = FV;
        // arithmetic IFs: gfortran sends NaN to the third (positive) label
        if (!(X.DSKPKM[K] - GDR <= 0)) {
          X.DSKPKM[K] = GDR;
          X.DELSKP[K] = X.DELFX[x45(IAF, K)];
          X.HTSKP[K] = HT;
          X.HPSKP[K] = HP;
          X.FVSKP[K] = FV;
          X.ISKP[K] = ITYPE[IL];
          C.findfSKPSPH = SPH;
          C.findfICUSPSKP = ICUSP;
        }
        if (X.DMAXKM[K] - GDR <= 0 && !(X.DELFX[x45(IAF, K)] - D.AMIND < 0)) {
          X.DMAXKM[K] = GDR;
          C.findfICUSPMAX = ICUSP;
        }
        if (trace) {
          C.w99('(2I5,F11.1,F7.2,F8.2,F6.2,F9.2,I4,F8.3,F7.2))', IAF, ICUSP, X.GDFLX[x45(IAF, K)], X.DELFX[x45(IAF, K)],
            X.HPFLX[x45(IAF, K)], SPH, X.HTFLX[x45(IAF, K)], X.IMODE[x45(IAF, K)], X.FVFLX[x45(IAF, K)], X.AFFLX[x45(IAF, K)]);
        }
        L.IAFTXR[K] = IAF;
        IAF = IAF + 1;
        if (IAF - 45 > 0) { lab = 400; break; }
        lab = ICUSP < 0 ? 275 : ICUSP === 0 ? 350 : 265;
        break;
      }
      case 400:
        if (trace) {
          // SKPSPH/ICUSPSKP/ICUSPMAX are non-SAVEd locals: stale if not set this call
          C.w99("(/,5H SKIP,I5,F11.1,F7.2,F8.2,F6.2,F9.2,I4,F8.3,/,A,I5,F11.1)", C.findfICUSPSKP ?? 0, X.DSKPKM[K], X.DELSKP[K],
            X.HPSKP[K], C.findfSKPSPH ?? 0, X.HTSKP[K], X.ISKP[K], X.FVSKP[K], ' MAX ', C.findfICUSPMAX ?? 0, X.DMAXKM[K]);
        }
        return;
      default:
        throw new Error('FINDF bad label ' + lab);
    }
  }
}

// ------------------------------------------------------------------ FDIST
export function fdist(C, IHOP, K) {
  const S = C.S, X = S.REFLX, M = S.MODES, D = S.DON, K0 = S.CON, FREQ = S.FRQ.FREQ;
  const DHOPKM = M.GHOP * K0.RZ;
  for (let IM = 1; IM <= 6; IM++) {
    M.HPMOD[x6(IM, K)] = -1.;
    M.ITMOD[x6(IM, K)] = 5;
  }
  const g = (ih) => X.GDFLX[x45(ih, K)];
  if (!(DHOPKM >= X.DMAXKM[K])) {
    let IH = 0, IL = 0;
    let lab = 140;
    loop: for (;;) {
      switch (lab) {
        case 140: IL = IL + 1; lab = 145; break;
        case 145:
          IH = IH + 1;
          if (IH > 44) break loop;
          if (X.HPFLX[x45(IH + 1, K)] <= 0.) break loop;
          {
            const d = g(IH) - g(IH + 1);
            lab = d < 0 ? 170 : d === 0 ? 160 : 215;
          }
          break;
        case 160:
          // (sic) VOACAP 16.1207: skips the mode when the distances MATCH
          lab = Math.abs(DHOPKM - g(IH)) <= .001 ? 145 : 165; break;
        case 165: {
          const a = x6(IL, K), b = x45(IH, K);
          M.DELMOD[a] = X.DELFX[b]; M.HPMOD[a] = X.HPFLX[b]; M.HTMOD[a] = X.HTFLX[b];
          M.ITMOD[a] = X.IMODE[b]; M.AFMOD[a] = X.AFFLX[b]; M.FVMOD[a] = X.FVFLX[b];
          lab = 305; break;
        }
        case 170: {
          const d = g(IH) - DHOPKM;
          lab = d < 0 ? 175 : d === 0 ? 165 : 145; break;
        }
        case 175: {
          const d = DHOPKM - g(IH + 1);
          lab = d < 0 ? 180 : d === 0 ? 176 : 145; break;
        }
        case 176: IH = IH + 1; lab = 165; break;
        case 180: {
          const DTH2 = g(IH + 1) - g(IH);
          if (Math.abs(DTH2) - 0.001 <= 0) { lab = 165; break; }
          const DTH = DHOPKM - g(IH);
          const THET = 0.5 * DHOPKM / K0.RZ;
          const HP1 = X.HPFLX[x45(IH, K)], HP2 = X.HPFLX[x45(IH + 1, K)];
          const HT1 = X.HTFLX[x45(IH, K)], HT2 = X.HTFLX[x45(IH + 1, K)];
          const HP = HP1 + (HP2 - HP1) * DTH / DTH2;
          const HT = HT1 + (HT2 - HT1) * DTH / DTH2;
          const a = x6(IL, K);
          M.AFMOD[a] = X.AFFLX[x45(IH, K)] + (X.AFFLX[x45(IH + 1, K)] - X.AFFLX[x45(IH, K)]) * DTH / DTH2;
          M.HPMOD[a] = HP;
          const ST = libm.sin(THET);
          const TANP = ST / (1. - libm.cos(THET) + HP / K0.RZ);
          const PHE = libm.atan(TANP);
          M.DELMOD[a] = (K0.PIO2 - PHE - THET) * K0.R2D;
          let SPHI = K0.RZ * libm.cos(M.DELMOD[a] * K0.D2R) / (K0.RZ + HT);
          SPHI = 1. - SPHI * SPHI;
          SPHI = fmax(SPHI, 0.000001);
          M.FVMOD[a] = FREQ * Math.sqrt(SPHI);
          M.HTMOD[a] = HT;
          M.ITMOD[a] = X.IMODE[x45(IH, K)];
          lab = 305; break;
        }
        case 305:
          if (M.DELMOD[x6(IL, K)] >= D.AMIND) { lab = IL - 6 < 0 ? 140 : 999; if (lab === 999) break loop; break; }
          M.HPMOD[x6(IL, K)] = -Math.abs(M.HPMOD[x6(IL, K)]);
          lab = 145; break;
        case 215: {
          const d = g(IH) - DHOPKM;
          lab = d < 0 ? 145 : d === 0 ? 165 : 220; break;
        }
        case 220: {
          const d = DHOPKM - g(IH + 1);
          lab = d < 0 ? 145 : d === 0 ? 176 : 180; break;
        }
        default: throw new Error('FDIST bad label ' + lab);
      }
    }
  }
  let NUMMOD = 0;
  const MODZ = ['   ', '   ', '   ', '   ', '   ', '   '];
  const mlay = [null, '  E', ' F1', ' F2'];
  for (let ilm = 1; ilm <= 6; ilm++) {
    if (M.HPMOD[x6(ilm, K)] < 0.) continue;
    NUMMOD = NUMMOD + 1;
    MODZ[NUMMOD - 1] = mlay[M.ITMOD[x6(ilm, K)]] ?? '\0\0\0';
  }
  if ((C.S.INFORM.INFO & 1) > 0) {
    C.w99('(16h "FDIST"   Nhop=,I1,3x,6hHopkm=,f6.0,7h  Mods=,I1,3X,6A3)', IHOP, DHOPKM, NUMMOD, ...MODZ);
  }
  return NUMMOD;
}

// ------------------------------------------------------------------ INMUF
export function inmuf(C, IHOP) {
  const S = C.S, M = S.MODES, U = S.MUFS, R = S.RON, D = S.DON, K0 = S.CON;
  const FREQ = S.FRQ.FREQ;
  const EPS = .4001;
  let K = S.FRQ.JMODE;
  let IRESET = 0;
  const INM = [0, -1, -1, -1];
  const OSIGL = [0, 0, 0, 0], OSIGU = [0, 0, 0, 0], OYFOT = [0, 0, 0, 0], OYHPF = [0, 0, 0, 0], OYMUF = [0, 0, 0, 0];
  let INUM = 0;
  const INFO = S.INFORM.INFO;
  const MLAY1 = [null, '  E ', ' F1 ', ' F2 '], MLAY2 = [null, '  Ex', ' F1x', ' F2x'];
  const MODZ = [null, '    ', '    ', '    '];
  const HIMUFS = [null, '', '', ''];
  let INEW = C.inmufINEW ?? 0;                 // non-SAVEd locals: stale values persist
  const mods = () => { const r = []; for (let II = 1; II <= INEW; II++) r.push(MODZ[II].slice(0, 3)); return r; };
  const cp = (dst, src) => {
    M.DELMOD[x6(dst, K)] = M.DELMOD[x6(src, K)]; M.HPMOD[x6(dst, K)] = M.HPMOD[x6(src, K)];
    M.HTMOD[x6(dst, K)] = M.HTMOD[x6(src, K)]; M.FVMOD[x6(dst, K)] = M.FVMOD[x6(src, K)];
    M.AFMOD[x6(dst, K)] = M.AFMOD[x6(src, K)]; M.ITMOD[x6(dst, K)] = M.ITMOD[x6(src, K)];
  };
  for (let IM = 1; IM <= 6; IM++) {
    if (M.HPMOD[x6(IM, K)] - 70. < 0) continue;
    INUM = INUM + 1;
    const ITP = M.ITMOD[x6(IM, K)];
    INM[ITP] = 1;
    cp(INUM, IM);
  }
  let ISAV = INUM;
  let lab;
  if (U.DELMUF[U.MODMUF] >= 89.9) lab = 250;
  else {
    for (let ILY = 1; ILY <= 3; ILY++) {
      if (ILY === 2 && R.FI[x3(2, K)] <= 0.) continue;
      if (INUM >= 5) break;
      if (INM[ILY] < 0) {
        if ((FREQ + EPS) >= U.YMUF[ILY] && IHOP === U.NHOPMF[ILY]) {
          INUM = INUM + 1;
          const a = x6(INUM, K);
          M.DELMOD[a] = U.DELMUF[ILY]; M.HPMOD[a] = U.HPMUF[ILY]; M.HTMOD[a] = U.HTMUF[ILY];
          M.FVMOD[a] = U.FVMUF[ILY]; M.AFMOD[a] = U.AFMUF[ILY]; M.ITMOD[a] = ILY;
          INM[ILY] = 1;
          INEW = INUM - ISAV;
          MODZ[INEW] = MLAY1[ILY];
        }
      }
    }
    if (INUM > ISAV) {
      if ((INFO & 1) > 0) {
        C.w99('(16h "INMUF1"  Nhop=,I1,3x,6hHopkm=,f6.0,7h  Mods=,I1,3X,3A3)', IHOP, M.GHOP * K0.RZ, INUM, ...mods());
      }
      for (let i = 1; i <= 3; i++) MODZ[i] = '    ';
      ISAV = INUM;
    }
    if (IHOP === U.NHOPMF[U.MODMUF]) lab = INUM > 0 ? 275 : 250;
    else {
      IRESET = 1;
      for (let IL = 1; IL <= 3; IL++) {
        OSIGL[IL] = U.SIGL[IL]; OSIGU[IL] = U.SIGU[IL]; OYFOT[IL] = U.YFOT[IL];
        OYHPF[IL] = U.YHPF[IL]; OYMUF[IL] = U.YMUF[IL];
      }
      for (let JH = 1; JH <= 3; JH++) HIMUFS[JH] = '  *****';
      for (let JH = 1; JH <= 3; JH++) {
        if (INUM >= 5) break;
        if (INM[JH] > 0) continue;
        if (JH === 2 && R.FI[x3(2, K)] <= 0.) continue;
        if (IHOP <= U.NHOPMF[JH]) continue;
        const FV = U.FVMUF[JH];
        K = S.FRQ.JMODE;
        const HT = U.HTMUF[JH];
        const HPVER = xlin(FV, R.FVERT, R.HPRIM, 30, K);
        const XHP = (HPVER - HT) / K0.RZ;
        let HPNOW = HPVER;
        const NNOW = IHOP;
        C.inmufNNOW = NNOW;
        const HOP = NNOW;
        const PSI = .5 * D.GCD / HOP;
        let TDEL = (libm.cos(PSI) - K0.RZ / (K0.RZ + HPNOW)) / libm.sin(PSI);
        let CDEL = 1. / Math.sqrt(1. + TDEL * TDEL);
        let SPHE = K0.RZ * CDEL / (K0.RZ + HT);
        let SECP = 1. / Math.sqrt(1. - SPHE * SPHE);
        let ESD = FV * SECP;
        const FOB1 = ESD;
        const XMUT = SPHE * SPHE;
        const XFSQ = FOB1 * FOB1 / (R.FI[x3(JH, K)] * R.FI[x3(JH, K)]);
        const SPH = XFSQ * XMUT * XHP * (HT + 2. * (K0.RZ + HT) * XHP);
        if ((INFO & 8) > 0) C.w99('(A,I2,3(A,F8.2))', ' "INMUF"  LAYER= ', JH, '  HP= ', HPVER, '  MARTYN CORR= ', SPH, '  FOB= ', FOB1);
        HPNOW = HPVER + SPH;
        TDEL = (libm.cos(PSI) - K0.RZ / (K0.RZ + HPNOW)) / libm.sin(PSI);
        CDEL = 1. / Math.sqrt(1. + TDEL * TDEL);
        SPHE = K0.RZ * CDEL / (K0.RZ + HT);
        SECP = 1. / Math.sqrt(1. - SPHE * SPHE);
        ESD = FV * SECP;
        HIMUFS[JH] = fmt('(F7.2)', ESD)[0];
        if (FREQ - ESD + EPS < 0) continue;
        U.YMUF[JH] = ESD;
        U.SIGL[JH] = ESD * OSIGL[JH] / OYMUF[JH];
        U.YFOT[JH] = U.YMUF[JH] - 1.28 * U.SIGL[JH];
        U.SIGU[JH] = ESD * OSIGU[JH] / OYMUF[JH];
        U.YHPF[JH] = U.YMUF[JH] + 1.28 * U.SIGU[JH];
        INUM = INUM + 1;
        const a = x6(INUM, K);
        M.DELMOD[a] = libm.atan(TDEL) * K0.R2D;
        M.HPMOD[a] = HPNOW;
        M.HTMOD[a] = U.HTMUF[JH];
        M.FVMOD[a] = U.FVMUF[JH];
        M.AFMOD[a] = U.AFMUF[JH];
        M.ITMOD[a] = JH;
        INEW = INUM - ISAV;
        MODZ[INEW] = MLAY1[JH];
        M.GHOP = 2. * PSI;
      }
      if (INUM > ISAV && (INFO & 1) > 0) {
        const it = [];
        for (let IL = 1; IL <= 3; IL++) it.push(IHOP, MLAY1[IL].slice(1, 3), HIMUFS[IL]);
        C.w99('(A,3(I1,A2,1H=,A7,2X))', '  MUFS THIS HOP  ', ...it);
        C.w99('(16h "INMUF2"  Nhop=,I1,3x,6hHopkm=,f6.0,7h  Mods=,I1,3X,3A3)', IHOP, M.GHOP * K0.RZ, INUM, ...mods());
      }
      lab = 275;
    }
  }
  if (lab === 250) {
    INUM = INUM + 1;
    INEW = INUM - ISAV;
    const FV = FREQ - 0.001;
    let IHX = 0, found = 0;
    let FMAX = R.FVERT[x30(1, K)];
    for (let IH = 2; IH <= 30; IH++) {
      IHX = IH;
      if (R.FVERT[x30(IH, K)] > FMAX) FMAX = R.FVERT[x30(IH, K)];
      const d = FV - R.FVERT[x30(IH, K)];
      if (d < 0) { found = 260; break; }
      if (d === 0) { found = 265; break; }
    }
    if (found === 260) {
      const SLOPE = R.FVERT[x30(IHX, K)] - R.FVERT[x30(IHX - 1, K)];
      if (SLOPE > 0.01) {
        const SLP = (FV - R.FVERT[x30(IHX - 1, K)]) / SLOPE;
        const a = x6(INUM, K);
        M.DELMOD[a] = 90.0;
        M.HPMOD[a] = R.HPRIM[x30(IHX - 1, K)] + (R.HPRIM[x30(IHX, K)] - R.HPRIM[x30(IHX - 1, K)]) * SLP;
        M.HTMOD[a] = R.HTRUE[x30(IHX - 1, K)] + (R.HTRUE[x30(IHX, K)] - R.HTRUE[x30(IHX - 1, K)]) * SLP;
        M.FVMOD[a] = FV;
        M.AFMOD[a] = R.AFAC[x30(IHX - 1, K)] + (R.AFAC[x30(IHX, K)] - R.AFAC[x30(IHX - 1, K)]) * SLP;
      }
    } else if (found === 265) {
      const a = x6(INUM, K);
      M.DELMOD[a] = 90.;
      M.HPMOD[a] = R.HPRIM[x30(IHX, K)];
      M.HTMOD[a] = R.HTRUE[x30(IHX, K)];
      M.FVMOD[a] = R.FVERT[x30(IHX, K)];
      M.AFMOD[a] = R.AFAC[x30(IHX, K)];
    }
    if (!found && (INFO & 1) > 0) C.w99('(A,I4,2F7.2)', '  FREQ ABOVE TABLE VALUES  K,FMAX,FREQ= ', K, FMAX, FREQ);
    if (found) {
      for (let ILY = 1; ILY <= 3; ILY++) {
        if (ILY === 2 && R.FI[x3(2, K)] <= 0.) continue;
        if (M.HTMOD[x6(INUM, K)] <= R.HI[x3(ILY, K)]) {
          M.ITMOD[x6(INUM, K)] = ILY;
          MODZ[INEW] = MLAY2[ILY];
          INM[ILY] = 1;
          // (sic) "INMUF3" passes MODZ(1) to I1: always a runtime error
          if ((INFO & 1) > 0) {
            const NNOW = C.inmufNNOW ?? 0;
            C.w99('(16h "INMUF3"  Nhop=,I1,3x,6hHopkm=,f6.0,7h  Mods=,I1,3X,A3)', NNOW, D.GCDKM / NNOW, MODZ[1].slice(0, 3), INUM);
          }
          break;
        }
      }
    }
  }
  C.inmufINEW = INEW;
  // label 275
  regmod(C);
  if (IRESET === 1) {
    for (let IL = 1; IL <= 3; IL++) {
      U.SIGL[IL] = OSIGL[IL]; U.SIGU[IL] = OSIGU[IL]; U.YFOT[IL] = OYFOT[IL];
      U.YHPF[IL] = OYHPF[IL]; U.YMUF[IL] = OYMUF[IL];
    }
  }
}

// ------------------------------------------------------------------ REGMOD
const LX = [0, 1, 3, 5];
export function regmod(C) {
  const S = C.S, M = S.MODES, U = S.MUFS, R = S.RON, D = S.DON, K0 = S.CON, Z = S.ZON;
  const SD = S.SIGD, E = S.ES, G = S.GEOG, A = S.ANOIS, Y = S.RAYS;
  const FREQ = S.FRQ.FREQ;
  const K = S.FRQ.JMODE;
  const L = LX[K];
  const AC = 677.2 * SD.ACAV;
  const BC = libm.pow(FREQ + G.GYZ[L], 1.98);
  const IHOP = ftrunc(D.GCD / M.GHOP + .01);
  const HOP = IHOP;
  for (let IM = 1; IM <= 7; IM++) {
    Z.HN[IM] = -1.;
    Z.HP[IM] = -1.;
    if (IM >= 7) continue;
    if (M.HPMOD[x6(IM, K)] <= 0.) continue;
    let DEL = K0.D2R * M.DELMOD[x6(IM, K)];
    DEL = fmin(DEL, 89.99 * K0.D2R);
    let CDEL = libm.cos(DEL);
    let PSI = M.GHOP * 0.5;
    let PHE = K0.PIO2 - PSI - DEL;
    let PATH = 2. * (M.HPMOD[x6(IM, K)] + K0.RZ * (1. - libm.cos(PSI))) / libm.cos(PHE);
    PATH = Math.abs(PATH * HOP);
    Z.TIMED[IM] = PATH / K0.VOFL;
    Z.FSLOS[IM] = 32.45 + 20. * libm.log10(PATH * FREQ);
    let OBFU, OBFL, XNSQ;
    const fvm = M.FVMOD[x6(IM, K)], htm = M.HTMOD[x6(IM, K)], afm = M.AFMOD[x6(IM, K)];
    if (aif(R.FI[x3(1, K)] - fvm) >= 0) {
      // D-E mode
      if (SD.HTLOSS - htm <= 0) XNSQ = 10.2;
      else {
        const HNUX = 61. + 3. * (htm - 70.) / 18.;
        XNSQ = SD.XNUZ * libm.exp(-2. * (HNUX - 60.) / SD.HNU);
      }
      const HEFF = fmin(100., htm);
      const SINP = K0.RZ * CDEL / (K0.RZ + HEFF);
      let SECP = 1. / Math.sqrt(1. - SINP * SINP);
      Z.ABPS[IM] = SECP * AC / (BC + XNSQ);
      const XV = fmax(fvm / R.FI[x3(1, K)], SD.XVE);
      const ADX = SD.AFE + SD.BFE * libm.log(XV);
      SECP = 1. / libm.sin(DEL + PSI);
      const BCX = BC;
      Z.ADV[IM] = SECP * afm * (libm.pow(fvm + G.GYZ[L], 1.98) + XNSQ) / (BCX + XNSQ) + ADX;
      Z.OBF[IM] = 0.0; OBFU = 0.0; OBFL = 0.0;
    } else {
      XNSQ = 10.2;
      const SINP = K0.RZ * CDEL / (K0.RZ + 100.);
      let SECP = 1. / Math.sqrt(1. - SINP * SINP);
      Z.ABPS[IM] = SECP * AC / (BC + XNSQ);
      SECP = 1. / libm.sin(DEL + PSI);
      Z.ADV[IM] = SECP * afm * (libm.pow(fvm + G.GYZ[L], 1.98) + XNSQ) / (BC + XNSQ);
      Z.OBF[IM] = 0.0; OBFU = 0.0; OBFL = 0.0;
      if (E.FS[x3(2, K)] > 0.) {
        let FSDEAD = Y.IFOB[xfob(1, 3, K)];
        FSDEAD = FSDEAD / 1000.;
        FSDEAD = fmin(FSDEAD, 3.);
        const FMHZ = fmax(FREQ, FSDEAD);
        const SINS = K0.RZ * CDEL / (K0.RZ + E.HS[K]);
        const SECS = 1. / Math.sqrt(1. - SINS * SINS);
        let ESD = E.FS[x3(2, K)] * SECS;
        let PROS = prbmuf(C, FMHZ, ESD, U.YMUF[4], 4);
        PROS = fmin(PROS, .90);
        Z.OBF[IM] = -10. * libm.log10(1. - PROS);
        ESD = E.FS[x3(1, K)] * SECS;
        PROS = prbmuf(C, FMHZ, ESD, U.YFOT[4], 4);
        PROS = fmin(PROS, 0.90);
        OBFU = -10. * libm.log10(1. - PROS);
        PROS = prbmuf(C, FMHZ, ESD, U.YHPF[4], 4);
        PROS = fmin(PROS, 0.9);
        OBFL = -10. * libm.log10(1. - PROS);
      }
    }
    let Yg = 0.0;
    for (let IG = 1; IG <= R.KM; IG++) Yg = Yg + gain(C, -IG, DEL, FREQ)[0];
    Z.GRLOS[IM] = Yg / R.KM;
    Z.TGAIN[IM] = gain(C, 1, DEL, FREQ)[0];
    {
      const [g2, e2] = gain(C, 2, DEL, FREQ);
      Z.RGAIN[IM] = g2;
      Z.EFF[IM] = e2;
    }
    const HOPS = fmin(HOP, 2.);
    let XTLOS = Z.FSLOS[IM] + HOP * (Z.ABPS[IM] + Z.ADV[IM]) + Z.GRLOS[IM] * (HOP - 1.)
      + HOPS * Z.OBF[IM] + SD.ASM - Z.RGAIN[IM] - Z.TGAIN[IM];
    const ISMOD = M.ITMOD[x6(IM, K)];
    const SPHET = K0.RZ * CDEL / (K0.RZ + htm);
    let CPHET = 1. - SPHET * SPHET;
    CPHET = fmax(0.000001, CPHET);
    CPHET = Math.sqrt(CPHET);
    // change 1a: MUFday based on hop MUF
    PSI = D.GCD / 2.;
    PSI = PSI / HOP;
    const CPSI = libm.cos(PSI);
    const SPSI = libm.sin(PSI);
    const TANP = SPSI / (1. - CPSI + U.HPMUF[ISMOD] / K0.RZ);
    PHE = libm.atan(TANP);
    DEL = K0.PIO2 - PHE - PSI;
    CDEL = libm.cos(DEL);
    const SPHE = K0.RZ * CDEL / (K0.RZ + U.HTMUF[ISMOD]);
    let XMUF = U.FVMUF[ISMOD] / Math.sqrt(1. - SPHE * SPHE);
    Z.PROB[IM] = prbmuf(C, FREQ, XMUF, U.YMUF[ISMOD], ISMOD);
    if (Z.PROB[IM] < .0001) {
      if (Z.PROB[IM] <= 0.) throw new FortranStop('REGMOD: prob(im) <= 0');
      let xfac = libm.log10(Z.PROB[IM]);
      if (xfac > -4.) xfac = -4.;
      if (xfac < -7.) xfac = -7.;
      const ghlos = (xfac + 4.) * 8.;
      XTLOS = XTLOS - ghlos;
    }
    XMUF = U.FVMUF[ISMOD] / CPHET;
    let P = prbmuf(C, FREQ, XMUF, U.YMUF[ISMOD], ISMOD);
    if (P <= .000001) P = .000001;
    const XLS = -10. * libm.log10(P) / CPHET;
    if ((S.INFORM.INFO & 2) > 0) {
      const DUMMY = U.YMUF[ISMOD];
      C.w99('(13h "REGMOD" LY=,I1,19h FRQ,XMUF,YMUF,RAT=,3F6.2,F5.2,11h  OTMs,OTM=,2F6.2)', ISMOD, FREQ, XMUF, DUMMY, XMUF / DUMMY, XLS, XLS * CPHET);
    }
    XTLOS = XTLOS + XLS * HOP;
    const CPR = U.FVMUF[ISMOD] / U.YMUF[ISMOD];
    const FVFOT = U.YFOT[ISMOD] * CPR;
    XMUF = FVFOT / CPHET;
    let PF = prbmuf(C, FREQ, XMUF, U.YFOT[ISMOD], ISMOD);
    if (PF <= .000001) PF = .000001;
    const XLSL = -10. * libm.log10(PF) / CPHET;
    const FVHPF = U.YHPF[ISMOD] * CPR;
    XMUF = FVHPF / CPHET;
    PF = prbmuf(C, FREQ, XMUF, U.YHPF[ISMOD], ISMOD);
    if (PF <= .000001) PF = .000001;
    const XLSU = -10. * libm.log10(PF) / CPHET;
    if ((S.INFORM.INFO & 2) > 0) {
      C.w99('(2(5X,A,2F7.2))', 'L-DECILE} OTMs,OTM=', XLSL, XLSL * CPHET, 'U-DECILE} OTMs,OTM=', XLSU, XLSU * CPHET);
    }
    Z.TLLOW[IM] = SD.DSL + HOPS * (OBFL - Z.OBF[IM]) + HOP * (XLSL - XLS);
    Z.TLHGH[IM] = SD.DSU + HOPS * (Z.OBF[IM] - OBFU) + HOP * (XLS - XLSU);
    Z.TLLOW[IM] = fmin(Z.TLLOW[IM], 25.);
    Z.TLHGH[IM] = fmin(Z.TLHGH[IM], 25.);
    Z.TLOSS[IM] = XTLOS;
    if (FREQ <= 0.) throw new Error('REGMOD: freq <= 0 (Fortran STOP)');
    Z.FLDST[IM] = 107.2 + pwrdb(C, FREQ) + 20. * libm.log10(FREQ) - XTLOS - Z.RGAIN[IM];
    Z.SIGPOW[IM] = pwrdb(C, FREQ) - XTLOS;
    Z.SN[IM] = Z.SIGPOW[IM] - A.RCNSE - Z.EFF[IM];
    Z.B[IM] = M.DELMOD[x6(IM, K)];
    Z.NMODE[IM] = ISMOD;
    Z.HP[IM] = M.HPMOD[x6(IM, K)];
    Z.HN[IM] = IHOP;
  }
}

// ------------------------------------------------------------------ ESMOD
export function esmod(C) {
  const S = C.S, U = S.MUFS, R = S.RON, D = S.DON, K0 = S.CON, Z = S.ZON;
  const SD = S.SIGD, E = S.ES, G = S.GEOG, A = S.ANOIS, Y = S.RAYS;
  const FREQ = S.FRQ.FREQ;
  let K = 1;
  for (let IS = 1; IS <= R.KM; IS++) if (E.FS[x3(2, K)] - E.FS[x3(2, IS)] > 0) K = IS;
  let FSDEAD = Y.IFOB[xfob(1, 3, S.FRQ.JMODE)];
  FSDEAD = FSDEAD / 1000.;
  FSDEAD = fmin(FSDEAD, 3.);
  for (let IHT = 4; IHT <= 5; IHT++) {
    Z.OBF[IHT] = 1000.; Z.ADV[IHT] = 1000.; Z.FSLOS[IHT] = 1000.; Z.TLOSS[IHT] = 1000.;
    Z.ABPS[IHT] = 1000.; Z.EFF[IHT] = 0.0; Z.GRLOS[IHT] = 1000.; Z.RGAIN[IHT] = 0.0;
    Z.TGAIN[IHT] = 0.0; Z.HN[IHT] = -1.; Z.PROB[IHT] = 0.001; Z.CREL[IHT] = -1000.;
    Z.RELY[IHT] = .001; Z.SPRO[IHT] = 0.001; Z.FLDST[IHT] = -1000.; Z.SIGPOW[IHT] = -1000.;
    Z.SN[IHT] = -1000.; Z.HP[IHT] = -1.; Z.B[IHT] = -1.; Z.NMODE[IHT] = 5;
    Z.TLLOW[IHT] = 10.; Z.TIMED[IHT] = -1.; Z.TLHGH[IHT] = 10.;
  }
  if (FREQ <= FSDEAD) return;
  if (E.FS[x3(2, K)] <= 0.) return;
  const SDMAX = 2. * K0.RZ * (K0.PIO2 - libm.asin(1. / (1. + E.HS[K] / K0.RZ)));
  const IHSRT = ftrunc(D.GCDKM / SDMAX + 1.);
  const IHSTP = 2;
  if (IHSRT > 2) return;
  let IH = 3;
  const AC = 677.2 * SD.ACAV / (libm.pow(FREQ + G.GYZ[K], 1.98) + 10.2);
  for (let IHOP = IHSRT; IHOP <= IHSTP; IHOP++) {
    IH = IH + 1;
    const GP = IHOP;
    const GHOP = D.GCD / GP;            // local in ESMOD (no COMMON /MODES/)
    const THET = 0.5 * GHOP;
    const TANS = libm.sin(THET) / (1. - libm.cos(THET) + E.HS[K] / K0.RZ);
    const PSI = libm.atan(TANS);
    const SECS = 1. / libm.cos(PSI);
    const SFVMOD = FREQ / SECS;
    let ESD = E.FS[x3(2, K)] * SECS;
    const DEL = K0.PIO2 - THET - PSI;
    const CDEL = libm.cos(DEL);
    const ADEL = DEL * K0.R2D;
    if (ADEL < D.AMIND) continue;
    let PATH = 2. * libm.sin(.5 * GHOP) * (K0.RZ + E.HS[K]) / CDEL;
    const HOP = IHOP;
    PATH = HOP * PATH;
    const SFLOS = 32.45 + 20. * libm.log10(PATH * FREQ);
    const SINP = K0.RZ * CDEL / (K0.RZ + 100.);
    const COSP = Math.sqrt(1. - SINP * SINP);
    let SABPS = AC / COSP;
    let ADX = 0.0;
    if (R.FI[x3(1, K)] > SFVMOD) ADX = SD.AFE + SD.BFE * libm.log(SFVMOD / R.FI[x3(1, K)]);
    SABPS = SABPS + ADX;
    let PROS = prbmuf(C, FREQ, ESD, U.YMUF[4], 4);
    PROS = fmin(PROS, .90);
    const REF = 8.9136 * libm.pow(PROS, -0.7);
    ESD = E.FS[x3(1, K)] * SECS;
    let PS = prbmuf(C, FREQ, ESD, U.YFOT[4], 4);
    PS = fmin(PS, .9);
    const REFL = 8.9136 * libm.pow(PS, -0.7);
    ESD = E.FS[x3(3, K)] * SECS;
    PS = prbmuf(C, FREQ, ESD, U.YHPF[4], 4);
    PS = fmin(PS, .9);
    const REFU = 8.9136 * libm.pow(PS, -0.7);
    Z.TLLOW[IH] = SD.DSL + HOP * (REFL - REF);
    Z.TLHGH[IH] = SD.DSU + HOP * (REF - REFU);
    Z.TLLOW[IH] = fmin(Z.TLLOW[IH], 25.);
    Z.TLHGH[IH] = fmin(Z.TLHGH[IH], 25.);
    let Yg = 0.0;
    for (let IG = 1; IG <= R.KM; IG++) Yg = Yg + gain(C, -IG, DEL, FREQ)[0];
    const SGRLOS = Yg / R.KM;
    const STGAIN = gain(C, 1, DEL, FREQ)[0];
    const [SRGAIN, eff2] = gain(C, 2, DEL, FREQ);
    Z.EFF[IH] = eff2;
    const XTLOS = SFLOS + HOP * (SABPS + REF + ADX) + (HOP - 1.) * SGRLOS - SRGAIN - STGAIN + SD.ASM;
    Z.FLDST[IH] = 107.2 + pwrdb(C, FREQ) + 20. * libm.log10(FREQ) - XTLOS - SRGAIN;
    Z.SIGPOW[IH] = pwrdb(C, FREQ) - XTLOS;
    PROS = prbmuf(C, FREQ, U.YMUF[4], U.YMUF[4], 4);
    const IHT = IH;
    Z.OBF[IHT] = +8.9136 * libm.pow(PROS, -0.7);
    Z.ADV[IHT] = 0.0;
    Z.FSLOS[IHT] = SFLOS;
    Z.TLOSS[IHT] = XTLOS;
    Z.ABPS[IHT] = AC / COSP + ADX;
    Z.GRLOS[IHT] = SGRLOS;
    Z.RGAIN[IHT] = SRGAIN;
    Z.TGAIN[IHT] = STGAIN;
    Z.HN[IHT] = HOP;
    Z.SIGPOW[IHT] = pwrdb(C, FREQ) - XTLOS;
    Z.SN[IHT] = Z.SIGPOW[IHT] - A.RCNSE - Z.EFF[IHT];
    Z.HP[IHT] = E.HS[K];
    Z.B[IHT] = ADEL;
    Z.NMODE[IHT] = 4;
    Z.PROB[IHT] = ipow(PROS, IHOP);
    Z.TIMED[IHT] = PATH / K0.VOFL;
  }
}

// ------------------------------------------------------------------ ESREG
// Presets slots 6-7 then returns (the Es-F code after the RETURN is dead).
export function esreg(C) {
  const Z = C.S.ZON;
  for (let IM = 6; IM <= 7; IM++) {
    Z.ABPS[IM] = 1000.; Z.CREL[IM] = 1000.; Z.EFF[IM] = 0.0; Z.FLDST[IM] = -1000.;
    Z.GRLOS[IM] = +1000.; Z.HN[IM] = -1.; Z.HP[IM] = -1.; Z.PROB[IM] = .001;
    Z.RELY[IM] = .001; Z.RGAIN[IM] = 0.0; Z.TGAIN[IM] = 0.0; Z.TIMED[IM] = -1.;
    Z.TLOSS[IM] = 1000.; Z.B[IM] = -1.; Z.FSLOS[IM] = 1000.; Z.ADV[IM] = 1000.;
    Z.OBF[IM] = 1000.; Z.NMODE[IM] = 5; Z.TLLOW[IM] = 10.; Z.TLHGH[IM] = 10.;
    Z.SIGPOW[IM] = -1000.; Z.SN[IM] = -1000.; Z.SPRO[IM] = .001;
  }
}

// ------------------------------------------------------------------ ALLMODES
// Copies the /ZON/ modes of the current hop into the /allMODE/ list.
export function allmodes(C, iflg, fval) {
  const S = C.S, Z = S.ZON, AM = S.ALLMODE;
  let ist, lst;
  if (iflg === 0) {
    AM.NMMOD = 0;
    for (let i = 1; i <= 20; i++) {
      AM.TLOSS[i] = 99999.; AM.TLLOW[i] = 999.; AM.TLHGH[i] = 999.; AM.HP[i] = -1.;
    }
    return;
  }
  if (iflg === 1) {
    ist = 1;
    Z.HP[2] = Z.HP[1];
    AM.TLOSS[2] = 32000.;
    lst = 1;
    AM.NMODE[AM.NMMOD + 2] = Z.NMODE[2];
    AM.B[AM.NMMOD + 2] = Z.B[2];
  } else if (iflg === 2) { ist = 4; lst = 5; }
  else { ist = 1; lst = 6; }
  for (let i = ist; i <= lst; i++) {
    if (!(Z.HP[i] > 0.)) continue;
    AM.NMMOD = AM.NMMOD + 1;
    const n = AM.NMMOD;
    AM.TLOSS[n] = Z.TLOSS[i]; AM.TLLOW[n] = Z.TLLOW[i]; AM.TLHGH[n] = Z.TLHGH[i];
    AM.HP[n] = Z.HP[i]; AM.CREL[n] = Z.CREL[i]; AM.RELY[n] = Z.RELY[i]; AM.HN[n] = Z.HN[i];
    AM.NMODE[n] = Z.NMODE[i]; AM.SN[n] = Z.SN[i]; AM.FLDST[n] = Z.FLDST[i];
    AM.SIGPOW[n] = Z.SIGPOW[i]; AM.B[n] = Z.B[i]; AM.TIMED[n] = Z.TIMED[i];
    AM.ABPS[n] = Z.ABPS[i]; AM.PROB[n] = Z.PROB[i]; AM.RGAIN[n] = Z.RGAIN[i];
    AM.TGAIN[n] = Z.TGAIN[i]; AM.FSLOS[n] = Z.FSLOS[i]; AM.SPRO[n] = Z.SPRO[i];
    AM.EFF[n] = Z.EFF[i]; AM.GRLOS[n] = Z.GRLOS[i]; AM.ADV[n] = Z.ADV[i]; AM.OBF[n] = Z.OBF[i];
  }
  void fval;
}
