// Noise, antenna gain lookup and probability helpers.
// Ports of voacapw/{anois1, genois (GENOIS + GENOIS_old), genfam, gain,
// pwrdb, prbmuf, fnorml, syssy}.for
import { ftrunc, fmax, fmin } from './fortran.js';
import { noisy } from './ionos.js';
import * as libm from './libm.js';

const sq = (x) => x * x;

// ------------------------------------------------------------------ ANOIS1
// 1 MHz atmospheric noise at the receiver for the two bracketing 4-h blocks
export function anois1(C) {
  const S = C.S, A = S.ANOIS, D = S.DON;
  if (S.TWO.F2D[1] <= 0) { A.ATNU = 0.0; A.ATNY = 0.0; return; }
  A.CC = S.TIME.GMTR;
  A.KJ = 6;
  if (A.CC - 22. < 0) A.KJ = ftrunc(A.CC / 4. + 1.);
  A.TM = 4 * A.KJ - 2;
  if (A.CC - A.TM < 0) A.JK = A.KJ - 1;
  else if (A.CC - A.TM === 0) A.JK = A.KJ;
  else A.JK = A.KJ + 1;
  if (A.JK <= 0) A.JK = 6;
  else if (A.JK - 6 > 0) A.JK = 1;
  const CEG = D.RLONG < 0 ? 360. + D.RLONG * S.CON.R2D : D.RLONGD;
  const XLA = D.RLAT * S.CON.R2D;
  A.ATNU = noisy(C, A.KJ, XLA, CEG);
  A.ATNY = noisy(C, A.JK, XLA, CEG);
}

// ------------------------------------------------------------------ GENFAM
// returns [FA, DUA, DLA, DMS, DUS, DLS]
export function genfam(C, Y2, IBLK, FREQ, Z) {
  const T = C.S.TWO, FAM = T.FAM, DUD = T.DUD;
  let IBK = IBLK;
  if (Y2 < 0.) IBK = IBK + 6;
  let U1 = -.75;
  let X = libm.log10(FREQ);
  const U = (8. * libm.pow(2., X) - 11.) / 4.;
  let KOP = 1, PZ, PX, CZ;
  const fam = (i, j) => FAM[i + 14 * (j - 1)];
  for (;;) {
    PZ = U1 * fam(1, IBK) + fam(2, IBK);
    PX = U1 * fam(8, IBK) + fam(9, IBK);
    for (let I = 3; I <= 7; I++) {
      PZ = U1 * PZ + fam(I, IBK);
      PX = U1 * PX + fam(I + 7, IBK);
    }
    if (KOP === 1) {
      CZ = Z * PZ + PX;
      CZ = Z + Z - CZ;
      U1 = U;
      KOP = 2;
      continue;
    }
    break;
  }
  const FA = CZ * PZ + PX;
  if (FREQ > 20.) X = libm.log10(20.);
  const V = [0, 0, 0, 0, 0, 0];
  for (let I = 1; I <= 5; I++) {
    if (I === 5 && FREQ > 10.) X = 1.;
    let Y = DUD[1 + 5 * (IBK - 1) + 60 * (I - 1)];
    for (let J = 2; J <= 5; J++) Y = Y * X + DUD[J + 5 * (IBK - 1) + 60 * (I - 1)];
    V[I] = Y;
  }
  return [FA, V[1], V[2], V[5], V[3], V[4]];
}

// ------------------------------------------------------------------ GENOIS
const CONN = [0, 27.7, 27.7, 27.7, 28.6, 37.5, 29.1];
const XNINT = [0, 76.8, 72.5, 67.2, 53.6, 83.2, 65.2];
const DFAC = 7.87384, BFAC = 30.99872, CFAC = 5.56765;

export function genois(C) {
  const S = C.S;
  if (S.ALPHA.NYEAR === ' 2089') return genoisOld(C);
  const A = S.ANOIS, T = S.TON, F = S.FRQ, R = S.RON, Z = S.ZON;
  const FREQ = F.FREQ;
  const DUME = fmin(FREQ, 55.);
  let MAN = S.ION.NOISE;
  let ATNOS, DUA, DLA, SMA, SUA, SLA;
  if (S.TWO.F2D[1] < 0) {
    ATNOS = 204.;
    ATNOS = 0.;
    DUA = 9.; DLA = 7.; SMA = 3.; SUA = 1.5; SLA = 1.5;
  } else {
    let ATNZ, ATNX, DX, DQ, SIGZ, SIGX, SIGSQ;
    [ATNZ, A.DU, A.DL, A.SIGM, A.SXGU, A.SXGL] = genfam(C, S.DON.RLAT, A.KJ, DUME, A.ATNU);
    [ATNX, DX, DQ, SIGZ, SIGX, SIGSQ] = genfam(C, S.DON.RLAT, A.JK, DUME, A.ATNY);
    const SLOP = Math.abs(A.CC - A.TM) / 4.;
    ATNOS = ATNZ + (ATNX - ATNZ) * SLOP;
    DUA = A.DU + (DX - A.DU) * SLOP;
    DLA = A.DL + (DQ - A.DL) * SLOP;
    SMA = A.SIGM + (SIGZ - A.SIGM) * SLOP;
    SUA = A.SXGU + (SIGX - A.SXGU) * SLOP;
    SLA = A.SXGL + (SIGSQ - A.SXGL) * SLOP;
  }
  // atmospheric
  const atnos_sav = ATNOS;
  const AU1 = libm.exp(sq(DUA / DFAC) + (ATNOS / 4.34294));
  const VU1 = AU1 * AU1 * (libm.exp(DUA * DUA / BFAC) - 1.);
  const AL1 = libm.exp(sq(DLA / DFAC) + (ATNOS / 4.34294));
  const VL1 = AL1 * AL1 * (libm.exp(DLA * DLA / BFAC) - 1.);
  ATNOS = atnos_sav;
  // galactic
  T.GNOS = 52. - 23. * libm.log10(FREQ);
  const DUG = 2., DLG = 2., SMG = .5, SUG = .2, SLG = .2;
  S.C_NOISE.MODE_N2 = 1;
  let AU2 = libm.exp(sq(DUG / DFAC) + (T.GNOS / 4.34294));
  let VU2 = AU2 * AU2 * (libm.exp(DUG * DUG / BFAC) - 1.);
  let AL2 = libm.exp(sq(DLG / DFAC) + (T.GNOS / 4.34294));
  let VL2 = AL2 * AL2 * (libm.exp(DLG * DLG / BFAC) - 1.);
  if (FREQ <= R.FI[3 + 3 * (R.KFX - 1)]) {
    S.C_NOISE.MODE_N2 = 0;
    T.GNOS = 0.; AU2 = 0.; VU2 = 0.; AL2 = 0.; VL2 = 0.;
  }
  // man-made
  MAN = S.ION.NOISE;
  let XNOIS = MAN;
  let MA = Math.abs(MAN);
  T.ZNOISE = XNOIS;
  if (MAN > 0) {
    XNOIS = 204.0 - XNOIS + 13.22;
    XNOIS = XNOIS - 27.7 * libm.log10(FREQ);
  } else {
    if (MAN === 0) MA = 4;
    MA = fmin(4, MA);
    XNOIS = XNINT[MA] - CONN[MA] * libm.log10(FREQ);
    T.ZNOISE = 204.0 - XNINT[MA] + CONN[MA] * libm.log10(3.);
  }
  const DUM = 9.7, DLM = 6., SUM = 1.5, SMM = 5.4, SLM = 1.5;
  const AU3 = libm.exp(sq(DUM / DFAC) + (XNOIS / 4.34294));
  const VU3 = AU3 * AU3 * (libm.exp(DUM * DUM / BFAC) - 1.);
  const AL3 = libm.exp(sq(DLM / DFAC) + (XNOIS / 4.34294));
  const VL3 = AL3 * AL3 * (libm.exp(DLM * DLM / BFAC) - 1.);
  const VU = VU1 + VU2 + VU3;
  const VL = VL1 + VL2 + VL3;
  const AU = AU1 + AU2 + AU3;
  const AL = AL1 + AL2 + AL3;
  // receiver antenna efficiency
  const [, reff] = gain(C, 2, 0.0, FREQ);
  for (let IM = 1; IM <= 6; IM++) Z.EFF[IM] = reff;
  ATNOS = ATNOS - 204.;
  T.GNOS = T.GNOS - 204.;
  XNOIS = XNOIS - 204.;
  S.C_NOISES.XN_ATNOS = ATNOS;
  S.C_NOISES.XN_GALACTIC = T.GNOS;
  S.C_NOISES.XN_MMN = XNOIS;
  const rnse = 4.34294 * libm.log(libm.pow(10., ATNOS * .1) + libm.pow(10., T.GNOS * .1)
    + libm.pow(10., XNOIS * .1));
  let SIGTSQu = libm.log(1. + VU / (AU * AU));
  let SIGTSQl = libm.log(1. + VL / (AL * AL));
  S.C_METHOD_USED.METHOD_USED = 2;
  if (!(DUA <= 12. && DLA <= 12.)) {
    let dxx = rnse;
    dxx = dxx + 204.;
    const dxx2 = 2. * (libm.log(AU) - dxx / 4.34294);
    const dxx3 = 2. * (libm.log(AL) - dxx / 4.34294);
    if (SIGTSQu > dxx2 && dxx2 > 0.) { S.C_METHOD_USED.METHOD_USED = 1; SIGTSQu = dxx2; }
    if (SIGTSQl > dxx3 && dxx3 > 0.) { S.C_METHOD_USED.METHOD_USED = 1; SIGTSQl = dxx3; }
  }
  const XRNSE = 4.34294 * (libm.log(AU) - SIGTSQu / 2.) - 204.;
  A.DU = CFAC * Math.sqrt(SIGTSQu);
  A.DL = CFAC * Math.sqrt(SIGTSQl);
  const QPA = libm.pow(10., (ATNOS - XRNSE) * 0.1);
  let QPG = libm.pow(10., (T.GNOS - XRNSE) * 0.1);
  if (S.C_NOISE.MODE_N2 === 0) QPG = 0.;
  const QPM = libm.pow(10., (XNOIS - XRNSE) * 0.1);
  A.SIGM = Math.sqrt(sq(QPA * SMA) + sq(QPG * SMG) + sq(QPM * SMM));
  let PV = QPA * libm.exp((DUA - A.DU) * 0.23026);
  const SYGU1 = sq(PV * SUA) + sq((PV - QPA) * SMA);
  PV = QPG * libm.exp((DUG - A.DU) * 0.23026);
  const SYGU2 = sq(PV * SUG) + sq((PV - QPG) * SMG);
  PV = QPM * libm.exp((DUM - A.DU) * 0.23026);
  const SYGU3 = sq(PV * SUM) + sq((PV - QPM) * SMM);
  A.SXGU = Math.sqrt(SYGU1 + SYGU2 + SYGU3);
  PV = QPA * libm.exp((DLA - A.DL) * 0.23026);
  const SYGL1 = sq(PV * SLA) + sq((PV - QPA) * SMA);
  PV = QPG * libm.exp((DLG - A.DL) * 0.23026);
  const SYGL2 = sq(PV * SLG) + sq((PV - QPG) * SMG);
  PV = QPM * libm.exp((DLM - A.DL) * 0.23026);
  const SYGL3 = sq(PV * SLM) + sq((PV - QPM) * SMM);
  A.SXGL = Math.sqrt(SYGL1 + SYGL2 + SYGL3);
  A.RCNSE = XRNSE;
  T.XNOISE = XNOIS;
}

// GENOIS_old: pre-2007 combination (selected by MONTH card year " 2089")
const XNINT_OLD = [0, 76.8, 72.5, 67.2, 53.6];
function genoisOld(C) {
  const S = C.S, A = S.ANOIS, T = S.TON, F = S.FRQ, R = S.RON, Z = S.ZON;
  const FREQ = F.FREQ;
  const DUME = fmin(FREQ, 55.);
  let ATNOS, DUA, DLA, SMA, SUA, SLA;
  if (S.TWO.F2D[1] < 0) {
    ATNOS = 204.; DUA = 9.; DLA = 7.; SMA = 3.; SUA = 1.5; SLA = 1.5;
  } else {
    let ATNZ, ATNX, DX, DQ, SIGZ, SIGX, SIGSQ;
    [ATNZ, A.DU, A.DL, A.SIGM, A.SXGU, A.SXGL] = genfam(C, S.DON.RLAT, A.KJ, DUME, A.ATNU);
    [ATNX, DX, DQ, SIGZ, SIGX, SIGSQ] = genfam(C, S.DON.RLAT, A.JK, DUME, A.ATNY);
    const SLOP = Math.abs(A.CC - A.TM) / 4.;
    ATNOS = ATNZ + (ATNX - ATNZ) * SLOP;
    DUA = A.DU + (DX - A.DU) * SLOP;
    DLA = A.DL + (DQ - A.DL) * SLOP;
    SMA = A.SIGM + (SIGZ - A.SIGM) * SLOP;
    SUA = A.SXGU + (SIGX - A.SXGU) * SLOP;
    SLA = A.SXGL + (SIGSQ - A.SXGL) * SLOP;
  }
  let AU = libm.exp(sq(DUA / DFAC) + (ATNOS / 4.34294));
  let VU = AU * AU * (libm.exp(DUA * DUA / BFAC) - 1.);
  let AL = libm.exp(sq(DLA / DFAC) + (ATNOS / 4.34294));
  let VL = AL * AL * (libm.exp(DLA * DLA / BFAC) - 1.);
  if (FREQ <= R.FI[3 + 3 * (R.KFX - 1)]) T.GNOS = 0.;
  else T.GNOS = 52. - 23. * libm.log10(FREQ);
  const DUG = 2.;
  let AT = libm.exp(sq(DUG / DFAC) + (T.GNOS / 4.34294));
  AU = AU + AT;
  VU = VU + AT * AT * (libm.exp(DUG * DUG / BFAC) - 1.);
  const DLG = 2.;
  AT = libm.exp(sq(DLG / DFAC) + (T.GNOS / 4.34294));
  AL = AL + AT;
  VL = VL + AT * AT * (libm.exp(DLG * DLG / BFAC) - 1.);
  const SMG = .5, SUG = .2, SLG = .2;
  const MAN = S.ION.NOISE;
  let XNOIS = MAN;
  let MA = Math.abs(MAN);
  T.ZNOISE = XNOIS;
  if (MAN > 0) {
    XNOIS = 204.0 - XNOIS + 13.22;
    XNOIS = XNOIS - 27.7 * libm.log10(FREQ);
  } else {
    if (MAN === 0) MA = 4;
    MA = fmin(4, MA);
    const CONNo = 27.7;
    XNOIS = XNINT_OLD[MA] - CONNo * libm.log10(FREQ);
    T.ZNOISE = 204.0 - XNINT_OLD[MA] + 13.22;
  }
  const DUM = 9.7;
  AT = libm.exp(sq(DUM / DFAC) + (XNOIS / 4.34294));
  AU = AU + AT;
  VU = VU + AT * AT * (libm.exp(DUM * DUM / BFAC) - 1.);
  const DLM = 6.;
  AT = libm.exp(sq(DLM / DFAC) + (XNOIS / 4.34294));
  AL = AL + AT;
  VL = VL + AT * AT * (libm.exp(DLM * DLM / BFAC) - 1.);
  const SUM = 1.5, SMM = 5.4, SLM = 1.5;
  const [, reff] = gain(C, 2, 0.0, FREQ);
  for (let IM = 1; IM <= 6; IM++) Z.EFF[IM] = reff;
  ATNOS = ATNOS - 204.;
  T.GNOS = T.GNOS - 204.;
  XNOIS = XNOIS - 204.;
  let SIGTSQ = libm.log(1. + VU / (AU * AU));
  const XRNSE = 4.34294 * (libm.log(AU) - SIGTSQ / 2.) - 204.;
  A.DU = CFAC * Math.sqrt(SIGTSQ);
  SIGTSQ = libm.log(1. + VL / (AL * AL));
  A.DL = CFAC * Math.sqrt(SIGTSQ);
  if (S.METSET.ITRUN !== 8) {
    const QPA = libm.pow(10., (ATNOS - XRNSE) * 0.1);
    const QPG = libm.pow(10., (T.GNOS - XRNSE) * 0.1);
    const QPM = libm.pow(10., (XNOIS - XRNSE) * 0.1);
    A.SIGM = Math.sqrt(sq(QPA * SMA) + sq(QPG * SMG) + sq(QPM * SMM));
    let PV = QPA * libm.exp((DUA - A.DU) * 0.23026);
    A.SXGU = sq(PV * SUA) + sq((PV - QPA) * SMA);
    PV = QPG * libm.exp((DUG - A.DU) * 0.23026);
    A.SXGU = A.SXGU + sq(PV * SUG) + sq((PV - QPG) * SMG);
    PV = QPM * libm.exp((DUM - A.DU) * 0.23026);
    A.SXGU = Math.sqrt(A.SXGU + sq(PV * SUM) + sq((PV - QPM) * SMM));
    PV = QPA * libm.exp((DLA - A.DL) * 0.23026);
    A.SXGL = sq(PV * SLA) + sq((PV - QPA) * SMA);
    PV = QPG * libm.exp((DLG - A.DL) * 0.23026);
    A.SXGL = A.SXGL + sq(PV * SLG) + sq((PV - QPG) * SMG);
    PV = QPM * libm.exp((DLM - A.DL) * 0.23026);
    A.SXGL = Math.sqrt(A.SXGL + sq(PV * SLM) + sq((PV - QPM) * SMM));
  }
  A.RCNSE = XRNSE;
  T.XNOISE = XNOIS;
}

// ------------------------------------------------------------------ GAIN
// ITR<0: ground reflection loss at sample area |ITR|; 1/2: Tx/Rx antenna.
// returns [RAIN, EFF]
export function gain(C, ITR, DELTA, FMC) {
  const S = C.S, A = S.CANTENNA;
  let RAIN = 0., EFF = 0.0;
  if (ITR < 0) {
    const IG = -ITR;
    const SIGMA = S.GEOG.SIGPAT[IG];
    const ER = S.GEOG.EPSPAT[IG];
    if (SIGMA <= 0) return [RAIN, EFF];
    const RELTA = DELTA;
    const X = 18000. * SIGMA / FMC;
    const T = libm.cos(RELTA);
    const Q = libm.sin(RELTA);
    const R = Q * Q;
    const Sx = R * R;
    const ERT = ER - T * T;
    const RHO = Math.sqrt((ERT) * (ERT) + X * X);
    const RHO12 = Math.sqrt(RHO);
    const ALPHA = -libm.atan(X / ERT);
    const U = (ER * ER + X * X);
    const V = Math.sqrt(U);
    const ASXV = libm.asin(X / V);
    const CV = Math.sqrt(RHO * RHO + U * U * Sx - 2. * RHO * U * R * libm.cos(ALPHA + 2. * ASXV))
      / (RHO + U * R + 2. * RHO12 * V * Q * libm.cos(ALPHA * .5 + ASXV));
    const CH = Math.sqrt(RHO * RHO + Sx - 2. * RHO * R * libm.cos(ALPHA))
      / (RHO + R + 2. * RHO12 * Q * libm.cos(ALPHA * .5));
    RAIN = 4.3429 * libm.log(.5 * (CH * CH + CV * CV));
    RAIN = Math.abs(RAIN);
    if (DELTA <= 0.00000001) RAIN = 6.;
    return [RAIN, EFF];
  }
  let iat;
  for (iat = 1; iat <= A.NUMANTS; iat++) {
    if (A.IATS[iat] !== ITR) continue;
    if (A.XFQS[iat] <= FMC && FMC <= A.XFQE[iat]) break;
  }
  if (iat > A.NUMANTS) return [RAIN, EFF];
  if (A.OFFAZIM[iat] === -999.) {                 // area coverage antenna
    EFF = A.AEFF[1 + 30 * (iat - 1)];
    const D = S.DON;
    let ofaz = C.gainOfaz ?? 0;                     // stale if iat > 2 (never)
    if (iat === 1) ofaz = D.BTRD - Math.abs(A.BEAMMAIN[iat]);
    if (iat === 2) ofaz = D.BRTD - A.BEAMMAIN[iat];
    C.gainOfaz = ofaz;
    if (ofaz < 0.) ofaz = ofaz + 360.;
    let i = ftrunc(ofaz + 1.);
    if (i > 360) i = 1;
    let ip1 = i + 1;
    if (ip1 > 360) ip1 = 1;
    const xazim = ofaz - (i - 1);
    const DELTD = DELTA * S.CON.R2D;
    let J = ftrunc(DELTD + 1.);
    J = fmin(J, 91);
    const JP1 = fmin(91, J + 1);
    const XDELTA = DELTD - (J - 1);
    const T = S.CAREAANT.IARRAY360;
    const at = (a, e) => T[a + 360 * (e - 1) + 32760 * (iat - 1)];
    const XX = at(i, J), YX = at(ip1, J), XY = at(i, JP1), YY = at(ip1, JP1);
    const RX = XX + xazim * (YX - XX);
    const RY = XY + xazim * (YY - XY);
    RAIN = RX + XDELTA * (RY - RX);
    RAIN = RAIN / 100.;
    return [RAIN, EFF];
  }
  const I = ftrunc(FMC);
  let IP1 = I + 1;
  IP1 = fmin(30, IP1);
  const XFMC = FMC - I;
  const DELTD = DELTA * S.CON.R2D;
  let J = ftrunc(DELTD + 1.);
  J = fmin(J, 91);
  let JP1 = J + 1;
  JP1 = fmin(91, JP1);
  const XDELTA = DELTD - (J - 1);
  const ar = (i, j) => A.ARRAY[i + 30 * (j - 1) + 2730 * (iat - 1)];
  const XX = ar(I, J), YX = ar(IP1, J), XY = ar(I, JP1), YY = ar(IP1, JP1);
  const RX = XX + XFMC * (YX - XX);
  const RY = XY + XFMC * (YY - XY);
  RAIN = RX + XDELTA * (RY - RX);
  EFF = A.AEFF[I + 30 * (iat - 1)] + XFMC * (A.AEFF[IP1 + 30 * (iat - 1)] - A.AEFF[I + 30 * (iat - 1)]);
  return [RAIN, EFF];
}

// ------------------------------------------------------------------ PWRDB
export function pwrdb(C, freq) {
  const A = C.S.CANTENNA, P = C.S.PANTENNA;
  let f = freq;
  if (f < 2.) f = 2.;
  if (f > 30.) f = 30.;
  for (let i = 1; i <= A.NUMANTS; i++) {
    if (A.IATS[i] !== 1) continue;
    if (A.XFQS[i] <= f && f <= A.XFQE[i]) return P.PWRDBA[i];
  }
  return 30.;
}

// ------------------------------------------------------------------ PRBMUF / FNORML
const PC = [0, .196854, .115194, .000344, .019527];
export function prbmuf(C, FMHZ, FGO, FSET, IL) {
  const M = C.S.MUFS;
  let Z = FMHZ - FGO;
  let QX;
  if (!(FSET > 0.)) {
    QX = Z <= 0. ? 1. : 0.0;
    return QX;
  }
  let SIG = Z <= 0. ? FGO * M.SIGL[IL] / FSET : FGO * M.SIGU[IL] / FSET;
  SIG = fmax(SIG, 0.001);
  Z = Z / SIG;
  let YP = Z;
  const YPX = Z;
  if (YPX < 0.) YP = -YPX;
  YP = fmin(5.0, YP);
  QX = 1. + YP * (PC[1] + YP * (PC[2] + YP * (PC[3] + YP * PC[4])));
  QX = QX * QX * QX * QX;
  QX = 1. / QX;
  QX = .5 * QX;
  if (YPX < 0.) QX = 1. - QX;
  return QX;
}

export function fnorml(YPX) {
  let YP = YPX;
  if (YPX < 0) YP = -YPX;
  YP = fmin(5.0, YP);
  let QX = 1. + YP * (PC[1] + YP * (PC[2] + YP * (PC[3] + YP * PC[4])));
  QX = QX * QX * QX * QX;
  QX = 1. / QX;
  QX = .5 * QX;
  if (YPX < 0) return QX;
  return 1. - QX;
}

// ------------------------------------------------------------------ SYSSY
// returns [FM, SU, SL, FMP, SUP, SLP]
export function syssy(C, G, PT, NN) {
  const T = C.S.TWO, SYS = T.SYS, PERR = T.PERR;
  if (T.F2D[1] <= 0) {
    const DL = 4., DU = 9.;
    return [9., DU / 1.28, DL / 1.29, 5.6, .60, 1.63];
  }
  const J = ftrunc(PT + .5);
  const GG = Math.abs(G) * 5.729577E1;
  let KJ = ftrunc(((GG - 40.) / 5.) + 1.5);
  if (KJ <= 0) KJ = 1;
  else if (KJ - 9 > 0) KJ = 9;
  let KK, ND;
  if (G < 0) { KK = 8; ND = 3; } else { KK = 0; ND = 0; }
  let LJ = ftrunc(J / 3. + .67);
  if (LJ - 1 < 0) LJ = 8;
  const LOL = LJ + KK;
  let LD = ftrunc(J / 6. + .67);
  if (LD - 1 < 0) LD = 4;
  const sys = (a, b, c) => SYS[a + 9 * (b - 1) + 144 * (c - 1)];
  const perr = (a, b, c) => PERR[a + 9 * (b - 1) + 36 * (c - 1)];
  const FM = sys(KJ, LOL, NN);
  const DU = sys(KJ, LOL, NN + 1);
  const DL = sys(KJ, LOL, NN - 1);
  const FMP = perr(KJ, LD, ND + 1);
  const SUP = perr(KJ, LD, ND + 2);
  const SLP = perr(KJ, LD, ND + 3);
  return [FM, DU / 1.28, DL / 1.28, FMP, SUP, SLP];
}
