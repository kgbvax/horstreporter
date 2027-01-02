// HFMUFES / ITS-78 antenna models (types 31-47): hfmufesw/{mufesint,
// mufesgan, csz1, onej, sim, zmut, coll, ech, mutual, agauss, react, resist,
// cmpinv, matinv, sqmult, cang}.for
//
// MUFESGAN SAVEs only FLOG,C2KEL,S2KEL,ZT,RZERO,RIN, but its KAS>1 fast
// paths also read other locals (Yagi/LP element currents CIX/CIY, XK, N,
// the radial-ground ETA/CAYA...) left over from the previous call.  All its
// locals therefore live in a per-run object (C.mufes), i.e. the values
// persist exactly as long as the Fortran stack frame happens to.
import { ftrunc, powc, sign, FortranStop, FortranHang, fmax, fmin } from './fortran.js';
import {
  cx, cadd, csub, cmul, cmulr, cdivr, cdiv, conjg, rsub, radd, rdiv, cabs, csqrt, csq,
} from './cplx.js';
import * as libm from './libm.js';

const sq = (x) => x * x;

// prev = ANTCALC's locals AND/ANL/ANH as the previous IONINIT/MUFESINT left
// them: indices 10 and 12 return without setting them (sic).
export function mufesint(index, parm, prev = null) {
  const r = { asig: parm[4], aeps: parm[3], and: 0, anl: 0, anh: 0, aex: [0, 0, 0, 0, 0] };
  if (index === 10 || index === 12) {
    r.stale = !prev;
    if (prev) { r.and = prev.and; r.anl = prev.anl; r.anh = prev.anh; }
  }
  const e = r.aex;
  switch (index) {
    case 1: r.and = parm[6]; r.anl = parm[7]; r.anh = parm[8]; break;
    case 2: r.anl = parm[6]; r.anh = parm[7]; r.and = 0.; break;
    case 3: r.anl = -.5; r.anh = parm[7]; r.and = parm[8]; break;
    case 4: r.anh = parm[6]; r.anl = parm[7]; r.and = parm[8]; e[1] = parm[9]; e[2] = parm[12]; e[3] = parm[10]; e[4] = parm[11]; break;
    case 5: r.anl = parm[6]; r.anh = parm[7]; r.and = parm[8]; break;
    case 6: r.and = parm[6]; r.anl = parm[7]; r.anh = parm[8]; e[1] = parm[9]; e[2] = parm[10]; e[3] = parm[11]; e[4] = parm[12]; break;
    case 7: r.and = parm[6]; r.anl = parm[7]; r.anh = parm[8]; e[1] = parm[9]; break;
    case 8: r.anl = parm[6]; r.anh = parm[7]; r.and = 0.; break;
    case 9: r.and = parm[6]; r.anl = parm[7]; r.anh = parm[8]; e[1] = parm[9]; break;
    case 10: break;
    case 11: r.and = parm[6]; r.anl = parm[7]; r.anh = parm[8]; break;
    case 12: break;
    case 13: r.anh = parm[6]; r.anl = parm[7]; r.and = parm[8]; e[1] = parm[9]; e[2] = parm[10]; e[3] = parm[11]; e[4] = parm[12]; break;
    case 14: r.and = parm[6]; r.anl = parm[7]; r.anh = parm[8]; break;
    case 15: r.and = parm[6]; r.anl = parm[7]; r.anh = 0.; break;
    case 16: r.anh = parm[6]; r.anl = parm[7]; r.and = parm[8]; e[1] = parm[9]; e[2] = parm[10]; e[3] = parm[11]; e[4] = parm[12]; break;
    case 17: r.anl = parm[6]; r.and = parm[7]; r.anh = 0.; e[1] = parm[8]; e[2] = parm[9]; break;
    default: break;
  }
  return r;
}

// ------------------------------------------------------------------ CANG
export function cang(C, z) {
  const K = C.S.CON;
  let CANG = 0.0;
  const X = z[0], Y = z[1];
  if (X < 0) {
    if (Y < 0) CANG = -K.PI;
    else if (Y === 0) return K.PI;
    else CANG = K.PI;
  } else if (X === 0) {
    if (Y < 0) return -K.PIO2;
    if (Y === 0) return 0.0;
    return K.PIO2;
  }
  return libm.atan(Y / X) + CANG;
}

// ------------------------------------------------------------------ CSZ1
// In each CSZ1 loop, once the convergence ratio is NaN it stays NaN (the
// terms only propagate it), so the Fortran never leaves the loop: X <= 0
// gives LOG(X) = NaN or 0/0 (curtains whose elements overlap, KOP 6).
const hang = (X) => { throw new FortranHang('CSZ1 would loop forever (argument ' + X + '): antenna geometry is not physical'); };
export function csz1(C, X) {
  const K = C.S.CON;
  const TESTQ = 4.0E-9;
  if (!(X > 6.0)) {
    let EN = 0.0;
    const X2 = X * X;
    let TN = X;
    let SI = X;
    for (;;) {
      EN = EN + 1.0;
      TN = -TN * X2 * (2.0 * EN - 1.0) / ((2.0 * EN) * powc(2.0 * EN + 1.0, 2));
      if (Math.abs(TN / SI) <= TESTQ) break;
      if (Number.isNaN(TN / SI)) hang(X);
      SI = SI + TN;
    }
    EN = 1.0;
    TN = -X2 / 4.0;
    let CI = TN + K.GAMA + libm.log(X);
    for (;;) {
      EN = EN + 1.0;
      TN = -TN * X2 * (2.0 * EN - 2.0) / ((2.0 * EN - 1.0) * powc(2.0 * EN, 2));
      if (Math.abs(TN / CI) <= TESTQ) break;
      if (Number.isNaN(TN / CI)) hang(X);
      CI = CI + TN;
    }
    return [CI, -SI];
  }
  let AM1 = cx(1.0, 0.0), AM2 = cx(1.0, 0.0), BM1 = cx(1.0, 0.0), BM2 = cx(0.0, 0.0);
  let P = 0.0, Kk = 0, TM1 = 0.0;
  let res;
  for (;;) {
    P = P + 1.0;
    Kk = Kk + 1;
    const SA = Kk % 2 === 0 ? cx(0.0, P / (2.0 * X)) : cx(0.0, (P + 1.0) / (2.0 * X));
    const A = cadd(AM1, cmul(SA, AM2));
    const B = cadd(BM1, cmul(SA, BM2));
    res = cdiv(A, B);
    const T = cabs(res);
    if (Math.abs((T - TM1) / T) <= TESTQ) break;
    if (Number.isNaN((T - TM1) / T)) hang(X);
    AM2 = AM1; AM1 = A; BM2 = BM1; BM1 = B; TM1 = T;
  }
  res = cadd(cx(0.0, K.PIO2), cdiv(cx(libm.cos(X), libm.sin(X)), cmul(cx(0.0, X), res)));
  return conjg(res);
}

// ------------------------------------------------------------------ ONEJ
export function onej(C, X) {
  const PI = C.S.CON.PI;
  const R135 = PI * 3.0 / 4.0;
  if (!(X > 4.0)) {
    const T = X / 4.0;
    const Y = T * T;
    return (((((((-1.289769E-4 * Y + 2.2069155E-3) * Y - 2.36616773E-2) * Y + 0.1777582922) * Y
      - 0.8888839649) * Y + 2.666666054) * Y - 3.999999971) * Y + 2.0) * T;
  }
  const T = 4.0 / X;
  const Y = T * T;
  const PSUM = (((((4.2414E-6 * Y - 2.0092E-5) * Y + 5.80759E-5) * Y - 2.23203E-4) * Y
    + 2.9218256E-3) * Y + 0.3989422819) * 2.50662827;
  const QSUM = (((((-3.6594E-6 * Y + 1.622E-5) * Y - 3.98708E-5) * Y + 1.064741E-4) * Y
    - 6.3904E-4) * Y + 3.74008364E-2) * 2.50662827 * T;
  const TX = libm.cos(X - R135);
  const TY = libm.sin(X - R135);
  const TS = Math.sqrt(2.0 / (PI * X));
  return TS * (PSUM * TX - QSUM * TY);
}

// ------------------------------------------------------------------ SIM
export function sim(C) {
  const O = C.S.HFMUFES_ONE;
  for (let J = 1; J <= O.NO; J++) {
    const DJJ = O.D1D[J];
    const DJS = DJJ * DJJ;
    const ELn = O.ELL[O.NMX], ELj = O.ELL[J];
    const HS = ELn + ELj, HD = ELn - ELj;
    const CW1 = libm.cos(HS), CW2 = libm.cos(HD), SW1 = libm.sin(HS), SW2 = libm.sin(HD);
    let TT = Math.sqrt(DJS + HS * HS);
    const UZ = TT - HS, VZ = TT + HS;
    TT = Math.sqrt(DJS + HD * HD);
    const UZP = TT - HD, VZP = TT + HD;
    TT = Math.sqrt(DJS + ELn * ELn);
    const U1 = TT - ELn, V1 = TT + ELn;
    TT = Math.sqrt(DJS + ELj * ELj);
    const U2 = TT - ELj, V2 = TT + ELj;
    const f = (x) => csz1(C, x);
    let zs = cmul(csub(csub(f(UZ), f(U1)), f(U2)), cx(CW1, -SW1));
    zs = cadd(zs, cmul(csub(csub(f(VZ), f(V1)), f(V2)), cx(CW1, SW1)));
    zs = cadd(zs, cmul(csub(csub(f(UZP), f(U1)), f(V2)), cx(CW2, -SW2)));
    zs = cadd(zs, cmul(csub(csub(f(VZP), f(V1)), f(U2)), cx(CW2, SW2)));
    zs = cadd(zs, cmulr(cmulr(f(DJJ), 2.0), CW1 + CW2));
    zs = cdivr(cmulr(zs, 60.0), CW2 - CW1);
    O.ZS_RE[J] = zs[0];
    O.ZS_IM[J] = zs[1];
  }
}

// ------------------------------------------------------------------ ZMUT / COLL / ECH
export function zmut(C) {
  const K = C.S.CON, U = C.S.CUR, PI2 = K.PI2;
  const D2 = U.DIJ * U.DIJ;
  const EL2 = U.EIL * U.EIL;
  let T = Math.sqrt(D2 + 4.0 * EL2);
  const UZ = PI2 * (T - 2.0 * U.EIL);
  const VZ = PI2 * (T + 2.0 * U.EIL);
  const UZP = PI2 * U.DIJ;
  T = Math.sqrt(D2 + EL2);
  const U1 = PI2 * (T - U.EIL);
  const V1 = PI2 * (T + U.EIL);
  const W1 = 2.0 * PI2 * U.EIL;
  const CW1 = libm.cos(W1), SW1 = libm.sin(W1);
  const CSU1 = csz1(C, U1), CSV1 = csz1(C, V1), CSUZP = csz1(C, UZP);
  let Z = cmul(csub(csz1(C, UZ), cmulr(CSU1, 2.0)), cx(CW1, -SW1));
  Z = cadd(Z, cmul(csub(csz1(C, VZ), cmulr(CSV1, 2.0)), cx(CW1, SW1)));
  Z = cadd(Z, cmulr(csub(csub(CSUZP, CSU1), CSV1), 2.0));
  Z = cadd(Z, cmulr(cmulr(CSUZP, 2.0), CW1 + 1.0));
  if (U.KODE > 0) return cdivr(cmulr(Z, 60.0), 1.0 - CW1);
  return cmulr(Z, 30.0);
}

export function coll(C) {
  const K = C.S.CON, U = C.S.CUR, PI2 = K.PI2;
  const { HIJ, EIL } = U;
  const UZ = PI2 * 2.0 * (HIJ - EIL);
  const U1 = PI2 * 2.0 * HIJ;
  const V2 = PI2 * 2.0 * (HIJ + 2.0 * EIL);
  const U3 = PI2 * 2.0 * (HIJ + EIL);
  const V4 = PI2 * 2.0 * (HIJ + 3.0 * EIL);
  const CSU1 = csz1(C, U1), CSV2 = csz1(C, V2), CSU3 = csz1(C, U3);
  const HLOG = libm.log(HIJ / (HIJ + EIL));
  const H2LOG = libm.log((HIJ + 2. * EIL) / (HIJ + EIL));
  const ze = (t) => cx(libm.cos(t), libm.sin(t));
  let T = PI2 * (HIJ - EIL);
  let ZE = ze(T);
  let SUM = cadd(cmul(ZE, csub(csz1(C, UZ), CSU1)), cmulr(conjg(ZE), libm.log(HIJ / (HIJ - EIL))));
  T = PI2 * (HIJ + EIL);
  ZE = ze(T);
  SUM = cadd(cadd(SUM, cmul(ZE, csub(CSU3, CSV2))), cmulr(conjg(ZE), H2LOG));
  SUM = cadd(cadd(SUM, cmul(ZE, cadd(cmulr(CSU1, -1), CSU3))), cmulr(conjg(ZE), HLOG));
  T = PI2 * (HIJ + 3.0 * EIL);
  ZE = ze(T);
  SUM = cadd(cadd(SUM, cmul(ZE, cadd(cmulr(CSV2, -1), csz1(C, V4)))),
    cmulr(conjg(ZE), libm.log((HIJ + 2.0 * EIL) / (HIJ + 3.0 * EIL))));
  const TS = 2.0 * libm.cos(PI2 * EIL);
  T = PI2 * HIJ;
  ZE = ze(T);
  SUM = cadd(cadd(SUM, cmul(cmulr(ZE, TS), cadd(cmulr(CSU1, -1), CSU3))), cmulr(cmulr(conjg(ZE), TS), HLOG));
  T = PI2 * (HIJ + 2.0 * EIL);
  ZE = ze(T);
  SUM = cadd(cadd(SUM, cmul(cmulr(ZE, TS), csub(CSU3, CSV2))), cmulr(cmulr(conjg(ZE), TS), H2LOG));
  if (U.KODE > 0) return cdivr(cmulr(SUM, 30.0), 1.0 - libm.cos(2.0 * PI2 * EIL));
  return cmulr(SUM, 15.0);
}

export function ech(C) {
  const K = C.S.CON, U = C.S.CUR, PI2 = K.PI2;
  const { DIJ, HIJ, EIL } = U;
  const D2 = DIJ * DIJ;
  const HML = HIJ - EIL, HPL = HIJ + EIL;
  let T = Math.sqrt(D2 + HML * HML);
  const UZ = PI2 * (T + HML), VZ = PI2 * (T - HML);
  T = Math.sqrt(D2 + HPL * HPL);
  const UZP = PI2 * (T - HPL), VZP = PI2 * (T + HPL);
  let TS = HIJ;
  T = Math.sqrt(D2 + TS * TS);
  const U1 = PI2 * (T + TS), V1 = PI2 * (T - TS);
  TS = HIJ + 2.0 * EIL;
  T = Math.sqrt(D2 + TS * TS);
  const U2 = PI2 * (T - TS), V2 = PI2 * (T + TS);
  TS = HIJ + 3.0 * EIL;
  T = Math.sqrt(D2 + TS * TS);
  const U4 = PI2 * (T - TS), V4 = PI2 * (T + TS);
  const CSU1 = csz1(C, U1), CSV1 = csz1(C, V1), CSU2 = csz1(C, U2), CSV2 = csz1(C, V2);
  const CSUZP = csz1(C, UZP), CSVZP = csz1(C, VZP);
  const ze = (t) => cx(libm.cos(t), libm.sin(t));
  const neg = (a) => cmulr(a, -1);
  let Z = cx(0.0, 0.0);
  let ZE = ze(PI2 * (EIL - HIJ));
  Z = cadd(cadd(Z, cmul(conjg(ZE), csub(csz1(C, UZ), CSU1))), cmul(ZE, csub(csz1(C, VZ), CSV1)));
  ZE = ze(PI2 * (EIL + HIJ));
  Z = cadd(cadd(Z, cmul(conjg(ZE), csub(CSUZP, CSU2))), cmul(ZE, csub(CSVZP, CSV2)));
  ZE = ze(PI2 * (-EIL - HIJ));
  Z = cadd(cadd(Z, cmul(conjg(ZE), cadd(neg(CSU1), CSVZP))), cmul(ZE, cadd(neg(CSV1), CSUZP)));
  ZE = ze(PI2 * (3.0 * EIL + HIJ));
  Z = cadd(cadd(Z, cmul(conjg(ZE), cadd(neg(CSU2), csz1(C, U4)))), cmul(ZE, cadd(neg(CSV2), csz1(C, V4))));
  TS = 2.0 * libm.cos(PI2 * EIL);
  ZE = ze(PI2 * HIJ);
  Z = cadd(cadd(Z, cmul(cmulr(conjg(ZE), TS), cadd(neg(CSV1), CSUZP))), cmul(cmulr(ZE, TS), cadd(neg(CSU1), CSVZP)));
  ZE = ze(PI2 * (2.0 * EIL + HIJ));
  Z = cadd(cadd(Z, cmul(cmulr(conjg(ZE), TS), csub(CSUZP, CSU2))), cmul(cmulr(ZE, TS), csub(CSVZP, CSV2)));
  if (U.KODE > 0) return cdivr(cmulr(Z, 30.0), 1.0 - libm.cos(2.0 * PI2 * EIL));
  return cmulr(Z, 15.0);
}

// ------------------------------------------------------------------ MUTUAL / AGAUSS / REACT / RESIST
function react(C, S) {
  const K = C.S.CON, M = C.S.MUT;
  const SZ = S * M.CT, SY = S * M.PROD1;
  const TERM = M.Y0 + SY;
  const RHO2 = TERM * TERM;
  const CA = M.Z0 + SZ, CA1 = CA + M.H2, CA2 = CA - M.H2;
  const R = Math.sqrt(RHO2 + CA * CA), R1 = Math.sqrt(RHO2 + CA1 * CA1), R2 = Math.sqrt(RHO2 + CA2 * CA2);
  const CR = libm.cos(K.PI2 * R) / R;
  const FACX = 2.0 * M.CFAC * CR;
  const CR1 = libm.cos(K.PI2 * R1) / R1, CR2 = libm.cos(K.PI2 * R2) / R2;
  return (((CR1 * CA1 + CR2 * CA2 - FACX * CA) * SY) / TERM + (FACX - CR1 - CR2) * SZ)
    * libm.sin(K.PI2 * (M.H2 - Math.abs(S))) / S;
}
function resist(C, S) {
  const K = C.S.CON, M = C.S.MUT;
  const SZ = S * M.CT, SY = S * M.PROD1;
  const TERM = M.Y0 + SY;
  const RHO2 = TERM * TERM;
  const CA = M.Z0 + SZ, CA1 = CA + M.H2, CA2 = CA - M.H2;
  const R = Math.sqrt(RHO2 + CA * CA), R1 = Math.sqrt(RHO2 + CA1 * CA1), R2 = Math.sqrt(RHO2 + CA2 * CA2);
  const SR = libm.sin(K.PI2 * R) / R;
  const FACR = 2.0 * M.CFAC * SR;
  const SR1 = libm.sin(K.PI2 * R1) / R1, SR2 = libm.sin(K.PI2 * R2) / R2;
  return (((SR1 * CA1 + SR2 * CA2 - FACR * CA) * SY) / TERM + (FACR - SR1 - SR2) * SZ)
    * libm.sin(K.PI2 * (M.H2 - Math.abs(S))) / S;
}
function agauss(C, f, H2) {
  const W = C.S.WAITS;
  const TESTD = 5.0E-08;
  let M = 1, ANS = 0.0, CHECK = 1000.0, AG = 0;
  if (H2 === 0.0) return C.agaussUndef ?? 0;     // Fortran returns AGAUSS unset
  for (;;) {
    AG = 0.0;
    for (let L = 1; L <= M; L++) {
      const FL = L, FM = M;
      const BOLIM = -H2 + 2.0 * H2 * (FL - 1.0) / FM;
      const UPLIM = -H2 + 2.0 * H2 * FL / FM;
      let SUM = 0.0;
      for (let I = 1; I <= 48; I++) {
        const S = 0.5 * ((UPLIM - BOLIM) * W.XI[I] + UPLIM + BOLIM);
        SUM = SUM + W.HH[I] * f(C, S);
      }
      SUM = 0.5 * (UPLIM - BOLIM) * SUM;
      AG = AG + SUM;
    }
    const TEST = Math.abs((AG - ANS) / AG);
    if (!(TEST > 0.0005) && TEST <= TESTD) return AG;
    if (M >= 10) {
      if (CHECK >= TEST) return AG;
      return ANS;
    }
    CHECK = TEST - TESTD;
    M = M + 1;
    ANS = AG;
  }
}
function mutual(C) {
  const K = C.S.CON, M = C.S.MUT;
  const XCON = -0.1 * K.VOFL;
  M.CT = libm.cos(M.RHI2);
  M.PROD1 = -libm.sin(M.RHI2);
  M.X21 = 0.0;
  if (!(M.Y0 <= 0.005)) M.X21 = XCON * agauss(C, react, M.H2);
  M.R21 = XCON * agauss(C, resist, M.H2);
}

// ------------------------------------------------------------------ MATINV / SQMULT / CMPINV
// 20x20 real matrices: A[i + 20*(j-1)]
const m2 = (i, j) => i + 20 * (j - 1);
function matinv(C, A, N) {
  const P = C.S.PON;
  let DETERM = 1.0;
  for (let J = 1; J <= N; J++) P.IPIVOT[J] = 0;
  let IROW = 0, ICOLUM = 0;
  for (let I = 1; I <= N; I++) {
    let TEMP = 0.0;
    for (let J1 = 1; J1 <= N; J1++) {
      if (P.IPIVOT[J1] === 1) continue;
      for (let K = 1; K <= N; K++) {
        const d = P.IPIVOT[K] - 1;
        if (d > 0) return;                           // label 155
        if (d === 0) continue;
        if (Math.abs(TEMP) > Math.abs(A[m2(J1, K)])) continue;
        IROW = J1; ICOLUM = K; TEMP = A[m2(J1, K)];
      }
    }
    P.IPIVOT[ICOLUM] = P.IPIVOT[ICOLUM] + 1;
    if (IROW !== ICOLUM) {
      DETERM = -DETERM;
      for (let L = 1; L <= N; L++) {
        TEMP = A[m2(IROW, L)];
        A[m2(IROW, L)] = A[m2(ICOLUM, L)];
        A[m2(ICOLUM, L)] = TEMP;
      }
    }
    P.INDEX[I] = IROW;
    P.INDEX[I + 20] = ICOLUM;
    P.PIVOT[I] = A[m2(ICOLUM, ICOLUM)];
    DETERM = DETERM * P.PIVOT[I];
    if (DETERM === 0.0) return;
    A[m2(ICOLUM, ICOLUM)] = 1.0;
    for (let L1 = 1; L1 <= N; L1++) A[m2(ICOLUM, L1)] = A[m2(ICOLUM, L1)] / P.PIVOT[I];
    for (let I1 = 1; I1 <= N; I1++) {
      if (I1 === ICOLUM) continue;
      TEMP = A[m2(I1, ICOLUM)];
      A[m2(I1, ICOLUM)] = 0.0;
      for (let L2 = 1; L2 <= N; L2++) A[m2(I1, L2)] = A[m2(I1, L2)] - A[m2(ICOLUM, L2)] * TEMP;
    }
  }
  for (let I2 = 1; I2 <= N; I2++) {
    const LL = N + 1 - I2;
    if (P.INDEX[LL] === P.INDEX[LL + 20]) continue;
    IROW = P.INDEX[LL];
    ICOLUM = P.INDEX[LL + 20];
    for (let K1 = 1; K1 <= N; K1++) {
      const TEMP = A[m2(K1, IROW)];
      A[m2(K1, IROW)] = A[m2(K1, ICOLUM)];
      A[m2(K1, ICOLUM)] = TEMP;
    }
  }
}
function sqmult(C, A, B, Cm, N) {        // Cm may alias B (column copied to PIVOT first)
  const P = C.S.PON;
  for (let J = 1; J <= N; J++) {
    for (let K = 1; K <= N; K++) P.PIVOT[K] = B[m2(K, J)];
    for (let I = 1; I <= N; I++) {
      Cm[m2(I, J)] = 0.0;
      for (let L = 1; L <= N; L++) Cm[m2(I, J)] = Cm[m2(I, J)] + A[m2(I, L)] * P.PIVOT[L];
    }
  }
}
function cmpinv(C, A, B, Cm, D, N) {
  const P = C.S.PON;
  const M = N;
  let L = 1;
  for (;;) {
    for (let I = 1; I <= M; I++) for (let J = 1; J <= M; J++) D[m2(I, J)] = -A[m2(I, J)];
    matinv(C, D, M);
    let singular = false;
    for (let K = 1; K <= M; K++) if (P.IPIVOT[K] !== 1) { singular = true; break; }
    if (!singular) {
      sqmult(C, B, D, D, M);
      sqmult(C, D, B, Cm, M);
      for (let I1 = 1; I1 <= M; I1++) for (let J1 = 1; J1 <= M; J1++) Cm[m2(I1, J1)] = A[m2(I1, J1)] - Cm[m2(I1, J1)];
      matinv(C, Cm, M);
      for (let K1 = 1; K1 <= M; K1++) if (P.IPIVOT[K1] !== 1) throw new FortranStop('MATRIX C IN SUBROUTINE CMPINV DOES NOT EXIST.');
      sqmult(C, Cm, D, D, M);
      if (L !== 2) return;
      for (let I3 = 1; I3 <= M; I3++) for (let J3 = 1; J3 <= M; J3++) {
        let TEMP = A[m2(I3, J3)];
        A[m2(I3, J3)] = B[m2(I3, J3)];
        B[m2(I3, J3)] = TEMP;
        TEMP = -Cm[m2(I3, J3)];
        Cm[m2(I3, J3)] = -D[m2(I3, J3)];
        D[m2(I3, J3)] = TEMP;
      }
      return;
    }
    for (let I2 = 1; I2 <= M; I2++) for (let J2 = 1; J2 <= M; J2++) {
      const TEMP = A[m2(I2, J2)];
      A[m2(I2, J2)] = B[m2(I2, J2)];
      B[m2(I2, J2)] = TEMP;
    }
    if (L === 2) throw new FortranStop('MATRICES A AND B BOTH SINGULAR IN SUBR CMPINV.');
    L = 2;
  }
}

// ------------------------------------------------------------------ MUFESGAN
export const XI_ = [-0.99877100725, -0.99353017227, -0.98412458372, -0.97059159255, -0.95298770316, -0.93138669071,
  -0.90587913672, -0.87657202027, -0.84358826162, -0.80706620403, -0.76715903252, -0.72403413092,
  -0.67787237963, -0.62886739678, -0.57722472608, -0.52316097472, -0.46690290475, -0.40868648199,
  -0.34875588629, -0.28736248736, -0.22476379039, -0.16122235607, -0.097004699209, -0.032380170963,
  0.032380170963, 0.097004699209, 0.16122235607, 0.22476379039, 0.28736248736, 0.34875588629,
  0.40868648199, 0.46690290475, 0.52316097472, 0.57722472608, 0.62886739678, 0.67787237963,
  0.72403413092, 0.76715903252, 0.80706620403, 0.84358826162, 0.87657202027, 0.90587913672,
  0.93138669071, 0.95298770316, 0.97059159255, 0.98412458372, 0.99353017227, 0.99877100725];
export const HH_ = [0.0031533460523, 0.007327553901, 0.011477234579, 0.015579315723, 0.019616160457, 0.023570760839,
  0.027426509708, 0.031167227833, 0.034777222565, 0.038241351066, 0.041545082943, 0.044674560857,
  0.047616658492, 0.050359035554, 0.052890189485, 0.055199503700, 0.057277292100, 0.059114839698,
  0.060704439166, 0.062039423160, 0.063114192286, 0.063924238585, 0.064466164436, 0.064737696813,
  0.064737696813, 0.064466164436, 0.063924238585, 0.063114192286, 0.062039423160, 0.060704439166,
  0.059114839698, 0.057277292100, 0.055199503700, 0.052890189485, 0.050359035554, 0.047616658492,
  0.044674560857, 0.041545082943, 0.038241351066, 0.034777222565, 0.031167227833, 0.027426509708,
  0.023570760839, 0.019616160457, 0.015579315723, 0.011477234579, 0.0073275539013, 0.0031533460523];

function newLocals() {
  const z20 = () => Array.from({ length: 21 }, () => [0, 0]);
  return {
    FLOG: 0, C2KEL: 0, S2KEL: 0, ZT: [0, 0], RZERO: 0, RIN: 0,        // SAVEd
    CIX: new Float64Array(21), CIY: new Float64Array(21), XK: new Float64Array(21),
    D: new Float64Array(21), N: 0, NM1: 0, CAYA: 0, ETA: [0, 0], ALPHA: 0, CFAC2: 0, SFAC2: 0, A: 0,
    TX: new Float64Array(401), TY: new Float64Array(401), YR: new Float64Array(401), YI: new Float64Array(401),
    Z: Array.from({ length: 401 }, () => [0, 0]),
    RDZZ: z20(), RTZZ: z20(), RZB: z20(), RPZB: z20(), RDZB: z20(), RTZB: z20(), RZE: z20(), RPZE: z20(),
    RDZE: Array.from({ length: 26 }, () => [0, 0]), RTZE: Array.from({ length: 26 }, () => [0, 0]),
    R: Array.from({ length: 26 }, () => [0, 0]), RP: Array.from({ length: 26 }, () => [0, 0]),
    RDZ: Array.from({ length: 51 }, () => [0, 0]), RT: Array.from({ length: 51 }, () => [0, 0]),
    RZZ: [0, 0], RPZZ: [0, 0],
  };
}

// returns [RAIN, EFF]
export function mufesgan(C, KOP, KAS, TOAZ, YSIG, YEPS, YND, YNL, YNH, TEX, DELTA, FREQ) {
  const S = C.S, K0 = S.CON, O = S.HFMUFES_ONE, U = S.CUR, MU = S.MUT;
  const { D2R, R2D, PI, PI2, PIO2, VOFL, GAMA } = K0;
  const L = C.mufes || (C.mufes = newLocals());
  const XI = S.WAITS.XI, HH = S.WAITS.HH;
  const SQRTWO = 1.41421356237, RINTW = 18.06, RINFR = 100.34, XINTR = .600012;
  const floor = -30., rain_min = .001;
  const RATIO = SQRTWO / 4680.0;
  const BETA = TOAZ, SIGMA = YSIG, ER = YEPS, H = YNH, EL = YNL, PHI = YND;
  const EX = [0, TEX[1], TEX[2], TEX[3], TEX[4]];
  let RAIN, EFF = 0;
  if (DELTA <= 0.) return [floor, 0.0];
  if (KOP === 12) return [H, 0.0];
  const WAVE = VOFL / FREQ;
  EFF = 0.0;
  const Q = libm.sin(DELTA), T = libm.cos(DELTA);
  const DIF = cx(ER, -60.0 * SIGMA * WAVE);
  const ACSQ = csqrt(csub(DIF, cx(T * T, 0)));
  const QPER = cdiv(csub(cmulr(DIF, Q), ACSQ), cadd(cmulr(DIF, Q), ACSQ));
  let CV = cabs(QPER);
  let PSIV = cang(C, QPER);
  const QPAR = cdiv(rsub(Q, ACSQ), radd(Q, ACSQ));
  let CH = cabs(QPAR);
  let PSIH = cang(C, QPAR);
  let EL1 = EL / WAVE;
  if (EL < 0.0) EL1 = Math.abs(EL);
  const FAC = PI * EL1, FAC2 = PI2 * EL1, FAC4 = 2.0 * FAC2;
  let X = H / WAVE;
  if (H < 0.0) X = Math.abs(H);
  let HWAVE = PI2 * X;
  const HQWAVE = 2.0 * HWAVE * Q;
  let RHI = PHI * D2R;
  let SR = libm.sin(RHI), CR = libm.cos(RHI);
  const RETA = BETA * D2R;
  let SB = libm.sin(RETA), CB = libm.cos(RETA);
  let lab;   // 615 (dB conversion) or 630 (return)
  switch (KOP) {
    case 1: {
      const TSC = 1.0 - T * SR * CB, TCS = T * CR * SB;
      const U1 = TSC - TCS, U2 = TSC + TCS;
      const W1 = libm.cos(PSIH - HQWAVE), W3 = libm.cos(PSIV - HQWAVE);
      RAIN = 3.20 * sq(CR * libm.sin(FAC * U1) * libm.sin(FAC * U2) / (U1 * U2))
        * (sq(CB - SR * T) * (CH * CH + 1.0 + 2.0 * CH * W1) + (SB * SB) * (CV * CV + 1.0 - 2.0 * CV * W3) * (Q * Q));
      EFF = -1.7;
      lab = 615; break;
    }
    case 2: case 17: {
      const DMPIO2 = Math.abs(DELTA - PIO2);
      RAIN = .00004;
      if (!(DMPIO2 <= 0.5 * D2R)) {
        L.SFAC2 = libm.sin(FAC2);
        L.CFAC2 = libm.cos(FAC2);
        const HQ = FAC2 * Q;
        L.A = libm.cos(HQ) - L.CFAC2;
        L.AS = libm.sin(HQ) - Q * L.SFAC2;
        if (KAS <= 1) {
          L.FLOG = libm.log(FAC2);
          L.C2KEL = 2.0 * L.CFAC2 * L.CFAC2 - 1.0;
          L.S2KEL = 2.0 * L.CFAC2 * L.SFAC2;
          L.ZT = csz1(C, 4.0 * FAC2);
          L.RZERO = .5 * (L.C2KEL * (L.ZT[0] - L.FLOG - 1.3862943612 - GAMA) - L.S2KEL * L.ZT[1]);
          L.ZT = csz1(C, FAC4);
          L.RZERO = 30. * (L.RZERO + (1. + L.C2KEL) * (-L.ZT[0] + L.FLOG + 0.6931471806 + GAMA) + L.S2KEL * L.ZT[1]);
          L.RIN = L.RZERO;
          if (EL1 < .2) L.RIN = 400. * EL1 * EL1 * RINTW / 16.;
          L.RZERO = L.RIN;
        }
        if (KOP === 17) {
          lab = mufes17(C, L, { KAS, PHI, WAVE, FREQ, SIGMA, ER, EL1, EX, XI, HH, T, CV, PSIV, FAC2 });
          RAIN = L.RAIN17;
          EFF = L.EFF17;
          break;
        }
        const W3 = libm.cos(PSIV), W4 = libm.sin(PSIV);
        RAIN = 30.0 * (sq(L.A * (1.0 + CV * W3) + L.AS * CV * W4) + sq(L.A * CV * W4 + L.AS * (1.0 - CV * W3)))
          / (L.RIN * (T * T));
        RAIN = fmax(RAIN, .00004);
      }
      if (!(EL1 >= 0.35)) {
        EFF = -((((6416.702 * EL1 - 6091.33) * EL1 + 2179.89) * EL1 - 364.817) * EL1 + 25.646);
      }
      lab = 615; break;
    }
    case 3: {
      const SFAC = libm.sin(FAC), CFAC = libm.cos(FAC);
      MU.CFAC = CFAC;
      const W1 = libm.cos(PSIH - HQWAVE), W3 = libm.cos(PSIV - HQWAVE);
      const CPHI = T * SB;
      const SPHI2 = 1. - CPHI * CPHI;
      RAIN = 0.0;
      if (SPHI2 === 0.0) { lab = 615; break; }
      const GI = (libm.cos(FAC * CPHI) - CFAC) / SPHI2;
      const AA = Math.sqrt(1. + CV * CV - 2. * CV * W3) * GI;
      const BB = Math.sqrt(1. + CH * CH + 2. * CH * W1) * GI;
      if (KAS <= 1) {
        O.D1D[1] = 2.0 * HWAVE;
        O.D1D[2] = RATIO * FAC;
        L.SFAC2 = libm.sin(FAC2);
        L.CFAC2 = libm.cos(FAC2);
        for (let J = 1; J <= 2; J++) {
          let TT = Math.sqrt(O.D1D[J] * O.D1D[J] + FAC2 * FAC2);
          const UZ = TT - FAC2, VZ = TT + FAC2;
          TT = Math.sqrt(O.D1D[J] * O.D1D[J] + FAC * FAC);
          const U1 = TT - FAC, V1 = TT + FAC;
          const f = (x) => csz1(C, x);
          let z = cmul(csub(f(UZ), cmulr(f(U1), 2.)), cx(L.CFAC2, -L.SFAC2));
          z = cadd(z, cmul(csub(f(VZ), cmulr(f(V1), 2.)), cx(L.CFAC2, L.SFAC2)));
          z = csub(z, cmulr(cadd(f(U1), f(V1)), 2.));
          z = cadd(z, cmulr(cmulr(f(O.D1D[J]), 2.), L.CFAC2 + 2.));
          L.Z[J] = cdivr(cmulr(z, 60.0), 1.0 - L.CFAC2);
        }
        const SQRD = csqrt(DIF);
        const CXC = cmul(L.Z[1], cdiv(rsub(1.0, SQRD), radd(1.0, SQRD)))[0];
        L.RIN = L.Z[2][0] + CXC;
      }
      RAIN = (120. * (AA * AA * SB * SB * Q * Q + BB * BB * CB * CB)) / (L.RIN * SFAC * SFAC);
      lab = 615; break;
    }
    case 4: {
      RAIN = 0.0;
      if (EL1 < 0.25 || EL1 > 0.75) { lab = 615; break; }
      const W1 = CH * libm.cos(PSIH - HQWAVE), W2 = CH * libm.sin(PSIH - HQWAVE);
      const W3 = CV * libm.cos(PSIV - HQWAVE), W4 = CV * libm.sin(PSIV - HQWAVE);
      L.N = ftrunc(EX[2]);
      const N = L.N, NM1 = N - 1, NM2 = N - 2;
      L.NM1 = NM1;
      const D = L.D, XK = L.XK, ELL = O.ELL;
      D[NM1] = EX[4] / WAVE;
      if (EX[4] < 0.0) D[NM1] = Math.abs(EX[4]);
      D[1] = EX[3] / WAVE;
      if (EX[3] < 0.0) D[1] = Math.abs(EX[3]);
      ELL[N] = PI * PHI / WAVE;
      if (PHI < 0.0) ELL[N] = PI * Math.abs(PHI);
      ELL[NM1] = FAC;
      ELL[1] = PI * EX[1] / WAVE;
      if (EX[1] < 0.0) ELL[1] = PI * Math.abs(EX[1]);
      XK[1] = 0.0;
      if (N !== 3 && !(NM2 < 2)) for (let J = 2; J <= NM2; J++) { ELL[J] = ELL[1]; D[J] = D[1]; }
      if (!(N < 2)) for (let J = 2; J <= N; J++) XK[J] = XK[J - 1] + D[J - 1];
      if (!(KAS > 1)) {
        for (let I = 1; I <= N; I++) {
          O.NO = I;
          O.NMX = I;
          for (let Kk = 1; Kk <= O.NO; Kk++) {
            O.D1D[Kk] = PI2 * Math.abs(XK[I] - XK[Kk]);
            if (I === Kk) O.D1D[Kk] = ELL[I] / 125.1579;
          }
          sim(C);
          for (let J = 1; J <= I; J++) {
            L.YR[m2(O.NMX, J)] = O.ZS_RE[J];
            L.YR[m2(J, O.NMX)] = L.YR[m2(O.NMX, J)];
            L.YI[m2(O.NMX, J)] = O.ZS_IM[J];
            L.YI[m2(J, O.NMX)] = L.YI[m2(O.NMX, J)];
          }
        }
        cmpinv(C, L.YR, L.YI, L.TX, L.TY, N);
        for (let I = 1; I <= N; I++) { L.CIX[I] = L.TX[m2(I, NM1)]; L.CIY[I] = L.TY[m2(I, NM1)]; }
        let V = rdiv(1., cx(L.CIX[NM1], L.CIY[NM1]));
        const SUM1 = V[0];
        const TT = 4.0 * (X * X);
        for (let J = 1; J <= NM1; J++) {
          const TX1 = (NM1 - J) * (NM1 - J);
          O.D1D[J] = PI2 * Math.sqrt(TT + TX1 * (D[J] * D[J]));
        }
        O.D1D[N] = PI2 * Math.sqrt(TT + D[NM1] * D[NM1]);
        O.NMX = NM1;
        O.NO = N;
        sim(C);
        V = cx(0.0, 0.0);
        for (let J = 1; J <= N; J++) V = cadd(V, cmul(cx(L.CIX[J], L.CIY[J]), [O.ZS_RE[J], O.ZS_IM[J]]));
        const SQRD = csqrt(DIF);
        const SUM2 = cdiv(cdiv(cmul(V, rsub(1., SQRD)), radd(1., SQRD)), cx(L.CIX[NM1], L.CIY[NM1]))[0];
        L.RIN = SUM1 + SUM2;
      }
      const CPSI = T * SB;
      const SPSI2 = 1.0 - CPSI * CPSI;
      RAIN = 0.0;
      if (SPSI2 === 0.0) { lab = 615; break; }
      let ETR = 0.0, ETI = 0.0;
      const PR = -CB * PI2 * T;
      for (let J = 1; J <= L.N; J++) {
        const CTK = libm.cos(PR * L.XK[J]), STK = libm.sin(PR * L.XK[J]);
        const SIS = 1.0 / libm.sin(O.ELL[J]);
        const TT = SIS * SIS * (libm.cos(O.ELL[J] * CPSI) - libm.cos(O.ELL[J]));
        ETR = ETR + TT * (L.CIX[J] * CTK - L.CIY[J] * STK);
        ETI = ETI + TT * (L.CIX[J] * STK + L.CIY[J] * CTK);
      }
      const EPMAG = CB * CB * (sq(ETR * (1.0 + W1) - ETI * W2) + sq(ETI * (1.0 + W1) + ETR * W2));
      const ETMAG = (SB * SB) * (Q * Q) * (sq(ETR * (1.0 - W3) + ETI * W4) + sq(ETI * (1.0 - W3) - ETR * W4));
      RAIN = 120.0 * L.RIN * (ETMAG + EPMAG) / (SPSI2 * SPSI2);
      lab = 615; break;
    }
    case 5: {
      const TIP = 0.5 * EL1;
      if (TIP > X) return [floor, EFF];          // "TIP>H/WAVE" (printed, returns floor)
      const CFAC = libm.cos(FAC);
      MU.CFAC = CFAC;
      const SPHI2 = 1.0 - Q * Q;
      RAIN = 0.0;
      if (SPHI2 === 0.0) { lab = 615; break; }
      const GI = (libm.cos(FAC * Q) - CFAC) / SPHI2;
      const W3 = libm.cos(PSIV - HQWAVE);
      const ETETA1 = -T * GI * (1.0 + CV * W3);
      let W4 = libm.sin(PSIV - HQWAVE);
      const ETETA2 = -T * GI * CV * W4;
      const HAC2 = HWAVE + HWAVE, HAC4 = HAC2 + HAC2;
      let AZH = csz1(C, HAC2);
      const W33 = AZH[0];
      W4 = -AZH[1];
      AZH = csz1(C, HAC4);
      const W5 = AZH[0], W6 = -AZH[1];
      let RIN = 60. * ((1. + libm.cos(HAC2)) * (GAMA + libm.log(HAC2) - W33) - 0.5 * libm.cos(HAC2)
        * (GAMA + libm.log(HAC4) - W5) + libm.sin(HAC2) * (.5 * W6 - W4));
      if (EL1 - 0.4 < 0) RIN = 800. * EL1 * EL1 * RINFR / 128.;
      const FMULT = 4. - XINTR * (SIGMA - 0.0001);
      RIN = 128. * FMULT * RIN / RINFR;
      L.RIN = RIN;
      RAIN = 120. * (ETETA1 * ETETA1 + ETETA2 * ETETA2) / RIN;
      lab = 615; break;
    }
    case 6: {
      lab = mufes6(C, L, { BETA, PHI, EL1, EX, WAVE, X, KAS, DIF, Q, SB, CB, QPER, QPAR, DELTA });
      RAIN = L.RAIN6;
      break;
    }
    case 7: case 9: {
      let HT = EX[1] / WAVE;
      if (EX[1] < 0.0) HT = Math.abs(EX[1]);
      const DELTAP = KOP === 7 ? libm.asin((HT - X) / EL1) : libm.asin((HT - X) / (2.0 * EL1));
      const CDELP = libm.cos(DELTAP);
      RHI = libm.asin(SR / CDELP);
      CR = libm.cos(RHI);
      SR = libm.sin(RHI);
      const CD = CB * CR + SB * SR, CS = CB * CR - SB * SR;
      const SS = SB * CR + CB * SR, SD = SB * CR - CB * SR;
      const SCP = T * CDELP, CCP = Q * CDELP;
      const SDELP = libm.sin(DELTAP);
      const SSP = T * SDELP, CSP = Q * SDELP;
      const U1 = 1.0 - (CSP + SCP * CD), U2 = 1.0 - (CSP + SCP * CS);
      const U3 = 1.0 - (-CSP + SCP * CD), U4 = 1.0 - (-CSP + SCP * CS);
      const CP5 = SSP + CCP * CD, CP6 = SSP + CCP * CS, CP7 = -SSP + CCP * CD, CP8 = -SSP + CCP * CS;
      const W1 = libm.cos(PSIH - HQWAVE), W2 = libm.sin(PSIH - HQWAVE);
      const W3 = libm.cos(PSIV - HQWAVE), W4 = libm.sin(PSIV - HQWAVE);
      const FU1 = FAC2 * U1, FU2 = FAC2 * U2, FU3 = FAC2 * U3, FU4 = FAC2 * U4;
      const V1 = libm.sin(FU1), V2 = libm.sin(FU2), V3 = libm.sin(FU3), V4 = libm.sin(FU4);
      let Z1 = libm.cos(FU1), Z2 = libm.cos(FU2), Z3 = libm.cos(FU3), Z4 = libm.cos(FU4);
      if (KOP === 9) {
        const A1 = 1.0 + Z1 * Z2 - V1 * V2 - Z1 - Z2;
        const B1 = -V1 * Z2 - Z1 * V2 + V1 + V2;
        const A2 = 1.0 + Z3 * Z4 - V3 * V4 - Z3 - Z4;
        const B2 = -V3 * Z4 - Z3 * V4 + V3 + V4;
        const CM = CP8 / U2 - CP7 / U1;
        const CN = (CP5 / U3 - CP6 / U4) * CV;
        const CMP = SD / U1 - SS / U2;
        const CNP = (SD / U3 - SS / U4) * CH;
        const AM = CM * A1 + CN * (A2 * W3 - B2 * W4);
        const AN = CM * B1 + CN * (A2 * W4 + B2 * W3);
        const PAM = CMP * A1 + CNP * (A2 * W1 - B2 * W2);
        const PAN = CMP * B1 + CNP * (A2 * W2 + B2 * W1);
        RAIN = 0.05 * (AM * AM + AN * AN + CDELP * CDELP * (PAM * PAM + PAN * PAN));
        EFF = -1.7;
        lab = 615; break;
      }
      Z1 = Z1 - 1.0; Z2 = Z2 - 1.0; Z3 = Z3 - 1.0; Z4 = Z4 - 1.0;
      const Y1 = U1 * SS, Y3 = U3 * SS, Y2 = U2 * SD, Y4 = U4 * SD;
      const U12 = U1 * U2, U34 = U3 * U4;
      let A1, B1, C1, D1;
      if (U12 === 0.0) {
        A1 = 0.0; B1 = 0.0; C1 = 0.0; D1 = 0.0;
        if (U34 === 0.0) { RAIN = 0; lab = 615; break; }      // RAIN unset in Fortran here (sic)
      } else {
        A1 = (U2 * CP7 * Z1 - U1 * Z2 * CP8) / U12;
        B1 = (U1 * V2 * CP8 - U2 * V1 * CP7) / U12;
        C1 = (Y1 * Z2 - Y2 * Z1) / U12;
        D1 = (Y2 * V1 - Y1 * V2) / U12;
      }
      if (U34 !== 0.0) {
        const A2 = U3 * Z4 * CP6 - U4 * Z3 * CP5;
        const B2 = U3 * V4 * CP6 - U4 * V3 * CP5;
        A1 = A1 + CV * (W3 * A2 + W4 * B2) / U34;
        B1 = B1 + CV * (-B2 * W3 + W4 * A2) / U34;
        const AA2 = Y3 * Z4 - Y4 * Z3, BB2 = Y4 * V3 - Y3 * V4;
        C1 = C1 + CH * (W1 * AA2 - W2 * BB2) / U34;
        D1 = D1 + CH * (W1 * BB2 + W2 * AA2) / U34;
      }
      RAIN = 0.05 * (A1 * A1 + B1 * B1 + CDELP * CDELP * (C1 * C1 + D1 * D1));
      EFF = -1.7;
      lab = 615; break;
    }
    case 8: {
      const SPH = SB, CPH = CB;
      SB = Q; CB = T;
      const XL = EL, XH = H, EPS = ER, SIG = SIGMA, F = FREQ;
      const WK = PI2 / WAVE;
      const PSIG = -18000. * SIG / F;
      const WK2 = cmulr(csqrt(cx(EPS, PSIG)), WK);
      const WKOK2 = rdiv(WK, WK2);
      const WK2OK = cdivr(WK2, WK);
      let WL = WK * XL;
      if (XL < 0.0) WL = PI2 * Math.abs(XL);
      let WH = WK * XH;
      if (XH < 0.0) WH = PI2 * Math.abs(XH);
      const WLH = WL + WH;
      const SWL = libm.sin(WL), CWL = libm.cos(WL);
      const SWLH = libm.sin(WLH);
      const SWLH2 = SWLH * SWLH; void SWLH2;
      const CWLH = libm.cos(WLH);
      const RC = csqrt(rsub(1., csq(cmulr(WKOK2, CB))));
      const RV = cdiv(rsub(SB, cmul(WKOK2, RC)), radd(SB, cmul(WKOK2, RC)));
      const RH = cdiv(rsub(SB, cmul(WK2OK, RC)), radd(SB, cmul(WK2OK, RC)));
      const RVAB = cabs(RV), RHAB = cabs(RH);
      PSIV = cang(C, RV);
      PSIH = cang(C, RH);
      const CPSIPH = CB * SPH;
      const PSIPH = libm.acos(CPSIPH);
      const SPSIPH = libm.sin(PSIPH);
      const SPSIPH2 = SPSIPH * SPSIPH;
      const WB = WH * SB;
      const SWB = libm.sin(WB), CWB = libm.cos(WB);
      const A4 = CWL * CWB - SB * SWL * SWB - CWLH;
      const B4 = SB * SWL * CWB + CWL * SWB - SB * SWLH;
      const AB4 = Math.sqrt(A4 * A4 + B4 * B4);
      const BP = AB4 !== 0.0 ? libm.atan2(B4, A4) : 0.0;
      const WC = WL * CPSIPH;
      const SWC = libm.sin(WC), CWC = libm.cos(WC);
      const A5 = CWC - CWL, B5 = SWC - CPSIPH * SWL;
      const AB5 = Math.sqrt(A5 * A5 + B5 * B5);
      const BPP = AB5 !== 0.0 ? libm.atan2(B5, A5) : 0.0;
      const PARV = BPP + PSIV - 2. * WH * SB;
      const PARH = BPP + PSIH - 2. * WH * SB;
      let F2, F11, G2, G11;
      if (SPSIPH2 === 0.0) { F2 = 0.0; F11 = 0.0; G2 = 0.0; G11 = 0.0; }
      else {
        const DAB5 = AB5 * SPH * SB / SPSIPH2;
        F11 = DAB5 * (libm.cos(BPP) - RVAB * libm.cos(PARV));
        G11 = DAB5 * (libm.sin(BPP) - RVAB * libm.sin(PARV));
        const HAB5 = AB5 * CPH / SPSIPH2;
        F2 = HAB5 * (libm.cos(BPP) + RHAB * libm.cos(PARH));
        G2 = HAB5 * (libm.sin(BPP) + RHAB * libm.sin(PARH));
      }
      let F12, G12;
      if (CB === 0.0) { F12 = 0.0; G12 = 0.0; }
      else {
        const DAB4 = AB4 / CB;
        F12 = -DAB4 * (libm.cos(BP) + RVAB * libm.cos(PSIV - BP));
        G12 = -DAB4 * (libm.sin(BP) + RVAB * libm.sin(PSIV - BP));
      }
      const F1 = F11 + F12, G1 = G11 + G12;
      const G = 30. * (F1 * F1 + G1 * G1 + F2 * F2 + G2 * G2);
      const W2H = 2. * WH, W4H = 2. * W2H;
      const CI2 = csz1(C, W2H)[0], CI4 = csz1(C, W4H)[0];
      const CIN2 = GAMA + libm.log(W2H) - CI2;
      const CIN4 = GAMA + libm.log(W4H) - CI4;
      const SI2 = -csz1(C, W2H)[1], SI4 = -csz1(C, W4H)[1];
      const CW2H = libm.cos(W2H), SW2H = libm.sin(W2H);
      const VRT = 30. * ((1 + CW2H) * CIN2 - 0.5 * CW2H * CIN4 - SW2H * (SI2 - 0.5 * SI4));
      let RIN = VRT;
      if (!(X >= 0.2)) RIN = 400. * X * X * RINTW / 16.;
      const FMULT = 4. - 3. * (SIGMA - .0001) / (5. - .0001);
      RIN = 16. * FMULT * RIN / RINTW;
      L.RIN = RIN;
      RAIN = G / RIN;
      if (!(X > 0.20)) EFF = 20.0 * libm.log10(X * (6.335 + X * (67.95 - X * (693.0 - X * 1600.0))));
      lab = 615; break;
    }
    case 10:
      throw new FortranStop('Antenna type 10 not used for HFMUFES GAIN.');
    case 11: {
      const CFAC2 = libm.cos(FAC2), SFAC2 = libm.sin(FAC2);
      L.CFAC2 = CFAC2; L.SFAC2 = SFAC2;
      const W1 = libm.cos(PSIH - HQWAVE), W2 = libm.sin(PSIH - HQWAVE);
      const W3 = libm.cos(PSIV - HQWAVE);
      let W4 = libm.sin(PSIV - HQWAVE);
      const CRB = CR * CB * Q, SRT = SR * T, CBS = CR * SB, SRQ = Q * SR;
      const CPHI = SRQ + T * CR * CB;
      const SPHI2 = 1.0 - CPHI * CPHI;
      const CPHIP = -SRQ + T * CR * CB;
      const SPHIP2 = 1.0 - CPHIP * CPHIP;
      RAIN = 0.0;
      if (SPHI2 === 0.0 && SPHIP2 === 0.0) { lab = 615; break; }
      let ETHET1, ETHET2, EPHI1, EPHI2;
      if (SPHI2 === 0.0) { ETHET1 = 0.0; ETHET2 = 0.0; EPHI1 = 0.0; EPHI2 = 0.0; }
      else {
        const CIG = (libm.cos(FAC2 * CPHI) - CFAC2) / SPHI2;
        EPHI1 = -CBS * CIG;
        ETHET1 = (CRB - SRT) * CIG;
        const SIG = (libm.sin(FAC2 * CPHI) - CPHI * SFAC2) / SPHI2;
        ETHET2 = (CRB - SRT) * SIG;
        EPHI2 = -CBS * SIG;
      }
      if (SPHIP2 !== 0.0) {
        const CIGP = (libm.cos(FAC2 * CPHIP) - CFAC2) / SPHIP2;
        const SIGP = (libm.sin(FAC2 * CPHIP) - CPHIP * SFAC2) / SPHIP2;
        ETHET1 = ETHET1 - (CRB + SRT) * CV * (W3 * CIGP - W4 * SIGP);
        ETHET2 = ETHET2 - (CRB + SRT) * CV * (W4 * CIGP + W3 * SIGP);
        EPHI1 = EPHI1 - CBS * CH * (W1 * CIGP - W2 * SIGP);
        EPHI2 = EPHI2 - CBS * CH * (W2 * CIGP + W1 * SIGP);
      }
      if (KAS <= 1) {
        let AZH = csz1(C, 2.0 * FAC4);
        const W5 = AZH[0], W6 = AZH[1];
        AZH = csz1(C, FAC4);
        const W33 = AZH[0];
        W4 = AZH[1];
        L.FLOG = libm.log(FAC2) + GAMA;
        L.RIN = 30. * (0.5 * (L.FLOG - W5) + 0.6931471806 + CFAC2 * (CFAC2 * (L.FLOG - 2.0 * W33 + W5)
          - SFAC2 * (W6 - 2.0 * W4)));
      }
      RAIN = 30. * (ETHET1 * ETHET1 + ETHET2 * ETHET2 + EPHI1 * EPHI1 + EPHI2 * EPHI2) / L.RIN;
      lab = 615; break;
    }
    case 13: {
      lab = mufes13(C, L, { EX, FAC, KAS, HWAVE, CR, DIF, T, SB, CB, Q, SR, CH, CV, PSIH, PSIV, HQWAVE });
      RAIN = L.RAIN13;
      break;
    }
    case 14: {
      const CFAC = libm.cos(FAC);
      MU.CFAC = CFAC;
      const W1 = libm.cos(PSIH - HQWAVE), W2 = libm.sin(PSIH - HQWAVE);
      const W3 = libm.cos(PSIV - HQWAVE), W4 = libm.sin(PSIV - HQWAVE);
      const TIP = 0.5 * EL1 * SR;
      if (TIP > X) throw new FortranStop(' TIP > X in HUMUFES GAIN calculations.');
      const CSB = CR * SB;
      const CPHI = Q * SR + T * CSB;
      const SPHI2 = 1.0 - CPHI * CPHI;
      const CPHIP = -Q * SR + T * CSB;
      const SPHIP2 = 1.0 - CPHIP * CPHIP;
      let ETHETA1, EPHI1, ETHETA2, EPHI2;
      if (SPHI2 === 0.0) { ETHETA1 = 0; EPHI1 = 0; }
      else {
        const GI = (libm.cos(FAC * CPHI) - CFAC) / SPHI2;
        ETHETA1 = (CSB * Q - SR * T) * GI;
        EPHI1 = CR * CB * GI;
      }
      if (SPHIP2 !== 0.0) {
        const DI = (libm.cos(FAC * CPHIP) - CFAC) / SPHIP2;
        ETHETA1 = ETHETA1 - ((CSB * Q + SR * T) * DI * CV * W3);
        EPHI1 = EPHI1 + DI * CH * W1 * CR * CB;
        ETHETA2 = -(CSB * Q + SR * T) * DI * CV * W4;
        EPHI2 = CR * CB * DI * CH * W2;
      } else { ETHETA2 = 0; EPHI2 = 0; }
      if (!(KAS > 1)) {
        MU.Y0 = RATIO * EL1;
        MU.H2 = 0.5 * EL1;
        MU.RHI2 = 0.0;
        MU.Z0 = 0.0;
        mutual(C);
        const R11 = MU.R21;
        MU.Y0 = 2.0 * X * CR;
        MU.Z0 = 2.0 * X * SR;
        MU.RHI2 = 2.0 * RHI;
        mutual(C);
        let ZM = cx(MU.R21, MU.X21);
        if (MU.RHI2 > PIO2) ZM = cmulr(ZM, -1);
        const SQRD = csqrt(DIF);
        const t1 = cmulr(cdiv(rsub(1.0, SQRD), radd(1.0, SQRD)), CR);
        const t2 = cmulr(cmul(cx(0.0, 1.0), cdiv(csub(DIF, SQRD), cadd(DIF, SQRD))), SR);
        const CXC = cmul(cmul(ZM, cadd(t1, t2)), cx(CR, -SR))[0];
        L.RIN = R11 + CXC;
      }
      RAIN = 120.0 * (ETHETA1 * ETHETA1 + ETHETA2 * ETHETA2 + EPHI1 * EPHI1 + EPHI2 * EPHI2) / L.RIN;
      lab = 615; break;
    }
    case 15: {
      const W1 = libm.cos(PSIH), W2 = libm.sin(PSIH), W3 = libm.cos(PSIV), W4 = libm.sin(PSIV);
      const TT = Q * SR;
      const TS = 1.0 - T * CR * CB;
      const TT2 = TS + TT;
      const TS2 = FAC2 * TT2;
      const STS4 = libm.sin(TS2) / TT2;
      const CTS4 = (1.0 - libm.cos(TS2)) / TT2;
      const TT1 = TS - TT;
      const TS1 = FAC2 * TT1;
      const STS1 = libm.sin(TS1), CTS1 = libm.cos(TS1);
      const R1 = (1.0 - CTS1) / TT1;
      const FI1 = STS1 / TT1;
      const R4 = (1.0 - CTS1) * libm.cos(FAC4 * SR * Q) + STS1 * libm.sin(FAC4 * SR * Q);
      const FI4 = STS1 * libm.cos(FAC4 * SR * Q) - libm.sin(FAC4 * SR * Q) * (1.0 - CTS1);
      const R2 = CTS4 * CTS1 + STS4 * STS1;
      const FI2 = CTS1 * STS4 - CTS4 * STS1;
      const F4C = (FI4 * CTS1 - R4 * STS1) / TT1;
      const R4C = (R4 * CTS1 + FI4 * STS1) / TT1;
      const RB = R1 + R2 - ((CTS4 + R4C) * W3 - (STS4 + F4C) * W4) * CV;
      const BI = FI1 + FI2 - ((CTS4 + R4C) * W4 + (STS4 + F4C) * W3) * CV;
      const RC = -R1 + R2 + ((-CTS4 + R4C) * W3 - (-STS4 + F4C) * W4) * CV;
      const CC = -FI1 + FI2 + ((-CTS4 + R4C) * W4 + (-STS4 + F4C) * W3) * CV;
      const RA = R1 + R2 + ((CTS4 + R4C) * W1 - (STS4 + F4C) * W2) * CH;
      const AI = FI1 + FI2 + ((CTS4 + R4C) * W2 + (STS4 + F4C) * W1) * CH;
      const EM1 = sq(CR * CB * Q * RB + SR * T * RC) + sq(CR * CB * Q * BI + SR * T * CC);
      const ENN1 = sq(CR * SB * RA) + sq(CR * SB * AI);
      RAIN = 0.1 * (ENN1 + EM1);
      L.RIN = 300.0;
      EFF = -1.7;
      lab = 615; break;
    }
    case 16: {
      RAIN = mufes16({ EX, WAVE, X, EL1, CH, CV, PSIH, PSIV, HQWAVE, D2R, SB, CB, CR, SR, Q, T, FAC2, FAC4, PI2 });
      EFF = -1.7;
      lab = 615; break;
    }
    default: throw new Error('MUFESGAN bad KOP ' + KOP);
  }
  if (lab === 615) {
    if (RAIN <= rain_min) RAIN = rain_min;
    RAIN = 10.0 * libm.log10(RAIN);
    if (KOP === 2) RAIN = RAIN + H;
    if (KOP === 3 || KOP === 5) RAIN = RAIN + PHI;
    if (RAIN < floor) RAIN = floor;
    let RAINE = RAIN + EFF;
    if (!(RAINE >= floor)) RAINE = floor;
    RAIN = RAINE;
  }
  return [RAIN, EFF];
}

// KOP 17: vertical with radial ground screen (continues KOP 2 setup in L)
function mufes17(C, L, p) {
  const K0 = C.S.CON, { PI, PI2, PIO2 } = K0;
  const { KAS, PHI, WAVE, FREQ, SIGMA, ER, EL1, EX, XI, HH, T, CV, PSIV, FAC2 } = p;
  if (KAS <= 1) {
    let AA = PHI / WAVE;
    if (PHI < 0.0) AA = Math.abs(PHI);
    L.CAYA = PI2 * AA;
    L.ETA = csqrt(cdiv(cx(0., 8. * (PI * PI) * FREQ * .1), cx(SIGMA, FREQ * ER * .001 / 18.)));
    L.ALPHA = cang(C, L.ETA) + PIO2;
    const RZ = Math.sqrt(AA * AA + EL1 * EL1);
    const R1 = AA + RZ;
    const ZTR = cx(0.0, PIO2);
    const f = (x) => cadd(csz1(C, x), ZTR);
    const { C2KEL, S2KEL, CFAC2, SFAC2 } = L;
    let DELZ = cmul(f(2.0 * PI2 * (RZ + EL1)), cx(C2KEL, S2KEL));
    DELZ = cadd(DELZ, cmul(f(2.0 * PI2 * (RZ - EL1)), cx(C2KEL, -S2KEL)));
    DELZ = cadd(DELZ, cmulr(cmulr(f(2.0 * L.CAYA), 2.0), CFAC2 * CFAC2));
    DELZ = cadd(DELZ, cmulr(cmulr(f(PI2 * R1), 4.0), CFAC2));
    DELZ = csub(DELZ, cmul(cmulr(cmulr(f(PI2 * (R1 - EL1)), 4.0), CFAC2), cx(CFAC2, -SFAC2)));
    DELZ = csub(DELZ, cmul(cmulr(cmulr(f(PI2 * (R1 + EL1)), 4.0), CFAC2), cx(CFAC2, SFAC2)));
    const DELR1 = cdivr(cmul(DELZ, L.ETA), 2.0 * PI2)[0];
    const ETA1 = L.ETA[0], ETA2 = L.ETA[1];
    let DELR2 = 0.0;
    const DP = AA / 2.0;
    const QU = 240.0 * (PI * PI) / EX[2];
    const CW = WAVE * 1000.0 / (EX[1] * EX[2]);
    for (let J = 1; J <= 48; J++) {
      const P = DP * (XI[J] + 1.0);
      const RQ = PI2 * Math.sqrt(P * P + EL1 * EL1);
      const PLOG = libm.log(P * CW);
      const QQ = QU * P * PLOG;
      const EQ = ETA2 + QQ;
      const TA = libm.atan2(EQ, ETA1);
      DELR2 = DELR2 + (libm.cos(L.ALPHA - TA - 2. * RQ) + CFAC2 * CFAC2 * libm.cos(L.ALPHA - TA - 4. * PI * P)
        - 2. * CFAC2 * libm.cos(L.ALPHA - TA - PI2 * P - RQ)) / Math.sqrt(ETA1 * ETA1 + EQ * EQ) * PLOG * DP * HH[J];
    }
    DELR2 = -120.0 * PI * cabs(L.ETA) / EX[2] * DELR2;
    L.RIN = L.RZERO + DELR1 + DELR2;
  }
  let HRATIO = cx(0.0, 0.0);
  for (let J = 1; J <= 48; J++) {
    const XX = L.CAYA / 2.0 * (XI[J] + 1.0);
    const TD = Math.sqrt(XX * XX + FAC2 * FAC2);
    const TS = onej(C, XX * T);
    HRATIO = cadd(HRATIO, cmulr(cx(libm.cos(TD) - libm.cos(XX) * L.CFAC2, -libm.sin(TD) + libm.sin(XX) * L.CFAC2), HH[J] * TS));
  }
  HRATIO = rsub(1.0, cdivr(cmulr(cmul(cmulr(HRATIO, L.CAYA), L.ETA), T), 120.0 * PI2 * L.A));
  L.RAIN17 = 0.0;
  if (!(Math.abs(HRATIO[0]) > 2. || Math.abs(HRATIO[1]) > 1.)) {
    const BP = libm.atan2(L.AS, L.A);
    const CAYVH = 1. + CV * CV + 2. * CV * libm.cos(PSIV - 2. * BP);
    const TB = L.A / (T * libm.cos(BP));
    const s = 30. / L.RIN * (TB * TB) * CAYVH;
    L.RAIN17 = cmul(cmulr(HRATIO, s), conjg(HRATIO))[0];
  }
  L.EFF17 = 0;
  if (!(EL1 >= 0.35)) L.EFF17 = -((((6416.702 * EL1 - 6091.33) * EL1 + 2179.89) * EL1 - 364.817) * EL1 + 25.646);
  return 615;
}

// KOP 6: curtain array with screen
function mufes6(C, L, p) {
  const S = C.S, K0 = S.CON, U = S.CUR, { PI, PI2, D2R } = K0;
  const { BETA, PHI, EL1, EX, WAVE, X, KAS, DIF, Q, SB, CB, QPER, QPAR, DELTA } = p;
  if (!(BETA < 90. || BETA > 270.)) { L.RAIN6 = 0.05; return 615; }
  const THETAZ = 90.0, DELTAP = 0.0;
  U.EIL = 0.5 * EL1;
  const NB = ftrunc(Math.abs(PHI));
  let NBB = ftrunc(Math.abs(100.0 * (Math.abs(PHI) - NB)) + 0.5);
  let CBAY = +1.0;
  if (NBB !== 0) CBAY = -1.0;
  if (NBB === 0) NBB = 1;
  const NE = ftrunc(Math.abs(EX[1]));
  let NEE = ftrunc(Math.abs(100.0 * (Math.abs(EX[1]) - NE)) + 0.5);
  let CELE = +1.0;
  if (NEE !== 0) CELE = -1.0;
  if (NEE === 0) NEE = 1;
  let DY = EX[2] / WAVE; if (EX[2] < 0.0) DY = Math.abs(EX[2]);
  let DZ = EX[3] / WAVE; if (EX[3] < 0.0) DZ = Math.abs(EX[3]);
  let DX = EX[4] / WAVE; if (EX[4] < 0.0) DX = Math.abs(EX[4]);
  if (!(KAS > 1)) {
    U.DIJ = 0.01767766952 * U.EIL;
    U.HIJ = U.EIL;
    U.KODE = 1;
    L.RZZ = zmut(C);
    let skip = false;
    if (!(L.RZZ[0] < 3631.53)) {
      L.RZZ = cx(3631.53, -2356.47);
      U.KODE = -1;
      L.RIN = (NB * NE) * 3631.53;
      skip = true;
    }
    if (!skip) {
      U.DIJ = 2.0 * DX;
      L.RPZZ = zmut(C);
      for (let I = 1; I <= NE; I++) {
        const CI = I;
        const TT = (CI - 1.0) * DZ + X;
        U.DIJ = 2.0 * TT;
        L.RDZZ[I] = zmut(C);
        U.DIJ = 2.0 * Math.sqrt(DX * DX + TT * TT);
        L.RTZZ[I] = zmut(C);
      }
      const TS = (2.0 * DX) * (2.0 * DX);
      const IJEND = NE - 1;
      for (let IJ = 1; IJ <= IJEND; IJ++) {
        const CIJ = IJ;
        U.DIJ = CIJ * DZ;
        L.RZB[IJ] = zmut(C);
        U.DIJ = Math.sqrt(TS + (CIJ * CIJ) * (DZ * DZ));
        L.RPZB[IJ] = zmut(C);
      }
      const IPJEND = 2 * NE;
      for (let IPJ = 2; IPJ <= IPJEND; IPJ++) {
        const CIPJ = IPJ;
        const TT = (CIPJ - 2.0) * DZ + 2.0 * X;
        U.DIJ = TT;
        L.RDZB[IPJ] = zmut(C);
        U.DIJ = Math.sqrt(TS + TT * TT);
        L.RTZB[IPJ] = zmut(C);
      }
      const r55 = (a, b) => a + 5 * (b - 1), r510 = (a, b) => a + 5 * (b - 1);
      for (let MN = 1; MN <= NB - 1; MN++) {
        const CMN = MN;
        U.HIJ = CMN * DY - U.EIL;
        L.RZE[MN] = coll(C);
        U.DIJ = 2. * DX;
        L.RPZE[MN] = ech(C);
        for (let I = 1; I <= NE; I++) {
          const CI = I;
          const TT = 2.0 * ((CI - 1.0) * DZ + X);
          U.DIJ = TT;
          L.RDZE[r55(MN, I)] = ech(C);
          U.DIJ = Math.sqrt(TS + TT * TT);
          L.RTZE[r55(MN, I)] = ech(C);
        }
        for (let IJ = 1; IJ <= IJEND; IJ++) {
          const CIJ = IJ;
          U.DIJ = CIJ * DZ;
          L.R[r55(MN, IJ)] = ech(C);
          U.DIJ = Math.sqrt(TS + (CIJ * CIJ) * (DZ * DZ));
          L.RP[r55(MN, IJ)] = ech(C);
        }
        for (let IPJ = 2; IPJ <= IPJEND; IPJ++) {
          const CIPJ = IPJ;
          const TT = (CIPJ - 2.0) * DZ + 2.0 * X;
          U.DIJ = TT;
          L.RDZ[r510(MN, IPJ)] = ech(C);
          U.DIJ = Math.sqrt(TS + TT * TT);
          L.RT[r510(MN, IPJ)] = ech(C);
        }
      }
      let Z1 = cx(0, 0), Z2 = cx(0, 0), Z3 = cx(0, 0), Z4 = cx(0, 0);
      for (let M = 1; M <= NB; M++) for (let I = 1; I <= NE; I++) for (let N = 1; N <= NB; N++) for (let J = 1; J <= NE; J++) {
        let T1, T2, T3, T4;
        if (!(M !== N || I !== J)) { T1 = L.RZZ; T2 = L.RPZZ; T3 = L.RDZZ[I]; T4 = L.RTZZ[I]; }
        else if (M === N) {
          const IJ = Math.abs(I - J);
          T1 = L.RZB[IJ]; T2 = L.RPZB[IJ]; T3 = L.RDZB[I + J]; T4 = L.RTZB[I + J];
        } else if (I === J) {
          const MN = Math.abs(M - N);
          T1 = L.RZE[MN]; T2 = L.RPZE[MN]; T3 = L.RDZE[r55(MN, I)]; T4 = L.RTZE[r55(MN, I)];
        } else {
          const MN = Math.abs(M - N), IJ = Math.abs(I - J);
          T1 = L.R[r55(MN, IJ)]; T2 = L.RP[r55(MN, IJ)]; T3 = L.RDZ[r510(MN, I + J)]; T4 = L.RT[r510(MN, I + J)];
        }
        Z1 = cadd(Z1, T1); Z2 = cadd(Z2, T2); Z3 = cadd(Z3, T3); Z4 = cadd(Z4, T4);
      }
      const SQRD = csqrt(DIF);
      const RHCP = cdiv(rsub(1.0, SQRD), radd(1.0, SQRD));
      L.RIN = cadd(csub(Z1, Z2), cmul(RHCP, csub(Z3, Z4)))[0];
    }
  }
  // label 355
  const STHETA = libm.cos(DELTA);
  const CPSI = STHETA * SB;
  let AZV = cx(0, 0), AZH = cx(0, 0);
  const CTHETAZ = libm.cos(THETAZ * D2R);
  const SBZ = libm.sin(DELTAP * D2R);
  let FACTOR = CELE;
  for (let M = 1; M <= NE; M++) {
    const EM = M;
    const ZM = X + (EM - 1.0) * DZ;
    if (M % NEE === 1 || NEE === 1) FACTOR = FACTOR * CELE;
    let TT = PI2 * ZM * (Q - CTHETAZ);
    L.ZT = cx(libm.cos(TT), libm.sin(TT));
    TT = 2.0 * PI2 * ZM * Q;
    const ZTR = cx(libm.cos(TT), -libm.sin(TT));
    AZV = cadd(AZV, cmulr(cmul(L.ZT, rsub(1., cmul(QPER, ZTR))), FACTOR));
    AZH = cadd(AZH, cmulr(cmul(L.ZT, radd(1., cmul(QPAR, ZTR))), FACTOR));
  }
  let AF = cx(1.0, 0.0);
  if (!(NB <= 1)) {
    AF = cx(0, 0);
    FACTOR = CBAY;
    for (let N = 1; N <= NB; N++) {
      const EN = N;
      if (N % NBB === 1 || NBB === 1) FACTOR = FACTOR * CBAY;
      const TT = PI2 * DY * (EN - 1.0);
      const TS = CPSI - STHETA * SBZ;
      L.ZT = cx(libm.cos(TT * TS), libm.sin(TT * TS));
      AF = cadd(AF, cmulr(L.ZT, FACTOR));
    }
  }
  let TT = libm.sin(PI2 * DX * STHETA * CB);
  L.ZT = cmulr(cadd(cmul(cmulr(AZV, (SB * SB) * (Q * Q)), conjg(AZV)), cmul(cmulr(AZH, CB * CB), conjg(AZH))), TT * TT);
  const SPSI2 = 1.0 - CPSI * CPSI;
  L.RAIN6 = 0.0;
  if (SPSI2 === 0.0) return 615;
  TT = (libm.cos(PI2 * U.EIL * CPSI) - libm.cos(PI2 * U.EIL)) / SPSI2;
  const TRAIN = cdivr(cmulr(cmul(cmul(L.ZT, AF), conjg(AF)), TT * TT), L.RIN)[0];
  if (!(U.KODE < 0)) {
    L.RAIN6 = 480.0 * sq(1.0 / libm.sin(PI2 * U.EIL)) * TRAIN;
    return 615;
  }
  const CTU = cx(-0.0419290, +0.0461374), CTD = cx(-0.0184019, +0.0612938);
  const CURNT = cadd(cadd(cx(libm.sin(PI2 * U.EIL), 0), cmulr(CTU, 1.0 - libm.cos(PI2 * U.EIL))),
    cmulr(CTD, 1.0 - libm.cos(PI * U.EIL)));
  L.RAIN6 = rdiv(480.0 * TRAIN, cmul(CURNT, conjg(CURNT)))[0];
  return 615;
}

// KOP 13: general horizontal log-periodic
function mufes13(C, L, p) {
  const S = C.S, K0 = S.CON, O = S.HFMUFES_ONE, { PI2, D2R } = K0;
  const { EX, FAC, KAS, HWAVE, CR, DIF, T, SB, CB, Q, SR, CH, CV, PSIH, PSIV, HQWAVE } = p;
  const ELL = O.ELL, XK = L.XK;
  if (!(KAS > 1)) {
    const YZ = 1. / EX[1];
    L.N = ftrunc(EX[4]);
    const N = L.N;
    ELL[N] = FAC;
    XK[N] = ELL[N] * (1.0 / libm.tan(EX[2] * D2R));
    O.NMX = N - 1;
    for (let II = 1; II <= O.NMX; II++) {
      const NII = N - II, NIP = NII + 1;
      ELL[NII] = ELL[NIP] * EX[3];
      XK[NII] = XK[NIP] * EX[3];
    }
    L.TX.fill(0); L.TY.fill(0); L.YR.fill(0); L.YI.fill(0);
    const { TX, TY, YR, YI } = L;
    for (let I = 1; I <= O.NMX; I++) {
      const MID = I + 1;
      if (I !== 1) YI[m2(I, I)] = -YZ * (1. / libm.tan(XK[MID] - XK[I]) + 1. / libm.tan(XK[I] - XK[I - 1]));
      YI[m2(I, MID)] = -YZ / libm.sin(XK[MID] - XK[I]);
      YI[m2(MID, I)] = YI[m2(I, MID)];
    }
    YI[m2(1, 1)] = -YZ * (1.0 / libm.tan(XK[2] - XK[1]));
    const COT = 1.0 / (YZ * (1.0 / libm.tan(ELL[N] / 2.0)));
    const ZTS = 0.0;
    const TA = ZTS * ZTS + COT * COT;
    const YRN = ZTS / TA;
    YI[m2(N, N)] = -(COT / TA + YZ * (1.0 / libm.tan(XK[N] - XK[O.NMX])));
    const CONST = 1.41421356237 / 177.0;
    for (let I = 1; I <= N; I++) {
      const JEND = I;
      O.NO = JEND;
      O.NMX = JEND;
      O.D1D[JEND] = ELL[JEND] * CONST;
      const JEN = JEND - 1;
      for (let JL = 1; JL <= JEN; JL++) O.D1D[JL] = Math.abs(XK[JEND] - XK[JL]);
      sim(C);
      for (let JK = 1; JK <= JEND; JK++) {
        L.Z[m2(JK, JEND)] = [O.ZS_RE[JK], O.ZS_IM[JK]];
        if (JK !== JEND) L.Z[m2(JEND, JK)] = [O.ZS_RE[JK], O.ZS_IM[JK]];
      }
    }
    for (let J = 1; J <= N; J++) for (let I = 1; I <= N; I++) for (let K = 1; K <= N; K++) {
      TX[m2(I, J)] = TX[m2(I, J)] - YI[m2(K, I)] * L.Z[m2(K, J)][1];
      TY[m2(I, J)] = TY[m2(I, J)] + YI[m2(K, I)] * L.Z[m2(K, J)][0];
      if (I !== N || K !== N) continue;
      TX[m2(N, J)] = TX[m2(N, J)] + YRN * L.Z[m2(N, J)][0];
      TY[m2(N, J)] = TY[m2(N, J)] + YRN * L.Z[m2(N, J)][1];
    }
    for (let I = 1; I <= N; I++) TX[m2(I, I)] = TX[m2(I, I)] + 1.0;
    cmpinv(C, TX, TY, YR, YI, N);
    let SUM0 = 0.0;
    let I;
    for (I = 1; I <= N; I++) {
      L.CIX[I] = YR[m2(I, 1)];
      L.CIY[I] = YI[m2(I, 1)];
      SUM0 = SUM0 + YR[m2(I, 1)] * L.Z[m2(I, 1)][0] - YI[m2(I, 1)] * L.Z[m2(I, 1)][1];
    }
    // after DO 535 the index I = N+1
    let SUMD = 0.0;
    O.D1D[1] = 2.0 * HWAVE;
    const TH = O.D1D[1] * O.D1D[1];
    const TXS = 4.0 * HWAVE * CR;
    for (let NJ = 2; NJ <= N; NJ++) {
      SUMD = SUMD + XK[NJ] - XK[NJ - 1];
      O.D1D[NJ] = Math.sqrt(TH + SUMD * SUMD + TXS * SUMD);
    }
    O.NMX = 1;
    O.NO = N;
    sim(C);
    let V = cx(0.0, 0.0);
    // (sic) DO 545 J = 1, N uses the stale index I (= N+1), not J
    for (let J = 1; J <= N; J++) V = cadd(V, cmul(cx(YR[m2(I, 1)], YI[m2(I, 1)]), [O.ZS_RE[I], O.ZS_IM[I]]));
    const SQRD = csqrt(DIF);
    const SUM2 = cdiv(cmul(V, rsub(1.0, SQRD)), radd(1.0, SQRD))[0];
    L.RIN = SUM0 + SUM2;
  }
  const CPSI = T * SB;
  const SPSI2 = 1.0 - CPSI * CPSI;
  L.RAIN13 = 0.0;
  if (SPSI2 === 0.0) return 615;
  let ETR = 0.0, ETI = 0.0, EPR = 0.0, EPI = 0.0;
  let CQ2 = CR * Q;
  const CBETA = CQ2 - T * CB * SR;
  CQ2 = 2.0 * CQ2;
  for (let J = 1; J <= L.N; J++) {
    const ARG5 = CQ2 * XK[J];
    const CR5 = libm.cos(ARG5), SR5 = libm.sin(ARG5);
    const CCB = libm.cos(XK[J] * CBETA) / libm.sin(ELL[J]);
    const SCB = libm.sin(XK[J] * CBETA) / libm.sin(ELL[J]);
    const TT = libm.cos(ELL[J] * CPSI) - libm.cos(ELL[J]);
    const A = (L.CIX[J] * CCB - L.CIY[J] * SCB) * TT;
    const BB = (L.CIY[J] * CCB + L.CIX[J] * SCB) * TT;
    const W1 = CH * libm.cos(PSIH - HQWAVE), W2 = CH * libm.sin(PSIH - HQWAVE);
    const W3 = CV * libm.cos(PSIV - HQWAVE), W4 = CV * libm.sin(PSIV - HQWAVE);
    const Cc = 1.0 - (W3 * CR5 + W4 * SR5);
    const DD = W4 * CR5 - W3 * SR5;
    ETR = ETR + A * Cc + BB * DD;
    ETI = ETI + BB * Cc - A * DD;
    const CC = 1.0 + (W1 * CR5 + W2 * SR5);
    const DC = W2 * CR5 - W1 * SR5;
    EPR = EPR + A * CC - BB * DC;
    EPI = EPI + BB * CC + A * DC;
  }
  const ETMAG = (ETR * ETR + ETI * ETI) * sq(Q * SB / SPSI2);
  const EPMAG = (EPR * EPR + EPI * EPI) * sq(CB / SPSI2);
  L.RAIN13 = 120.0 * (ETMAG + EPMAG) / L.RIN;
  return 615;
}

// KOP 16: sloping double rhomboid
function mufes16(p) {
  const { EX, WAVE, X, EL1, CH, CV, PSIH, PSIV, HQWAVE, D2R, SB, CB, CR, SR, Q, T, FAC2, FAC4, PI2 } = p;
  let EL2 = EX[3] / WAVE;
  if (EX[3] < 0.0) EL2 = Math.abs(EX[3]);
  const FAK = PI2 * EL2;
  let HT = EX[4] / WAVE;
  if (EX[4] < 0.0) HT = Math.abs(EX[4]);
  const DEL = libm.asin((HT - X) / (EL1 + EL2));
  const W1 = CH * libm.cos(PSIH - HQWAVE), W2 = CH * libm.sin(PSIH - HQWAVE);
  const W3 = CV * libm.cos(PSIV - HQWAVE), W4 = CV * libm.sin(PSIV - HQWAVE);
  const CDEL = libm.cos(DEL), SDEL = libm.sin(DEL);
  const SX1 = libm.sin(EX[1] * D2R);
  const BP1 = libm.asin(SX1 / CDEL);
  const CP1 = libm.cos(BP1), SP1 = libm.sin(BP1);
  const SX2 = libm.sin(EX[2] * D2R);
  const BP2 = libm.asin(SX2 / CDEL);
  const CP2 = libm.cos(BP2), SP2 = libm.sin(BP2);
  const RP1M = ((CB * CP1 - SB * SP1) * CR + (SB * CP1 + CB * SP1) * SR) * CDEL;
  const RP2P = ((CB * CP2 - SB * SP2) * CR - (SB * CP2 + CB * SP2) * SR) * CDEL;
  const RM2M = ((CB * CP2 + SB * SP2) * CR + (SB * CP2 - CB * SP2) * SR) * CDEL;
  const RM1P = ((CB * CP1 + SB * SP1) * CR - (SB * CP1 - CB * SP1) * SR) * CDEL;
  const ARGL1 = FAC4 * SDEL * Q;
  const SL1 = libm.sin(ARGL1);
  const CL1 = Math.sqrt(1.0 - SL1 * SL1);
  const W1H1 = W1 * CL1 + W2 * SL1, W2H1 = W2 * CL1 - W1 * SL1;
  const W3H1 = W3 * CL1 + W4 * SL1, W4H1 = W4 * CL1 - W3 * SL1;
  const ARGL2 = 2.0 * FAK * SDEL * Q;
  const SL2 = libm.sin(ARGL2);
  const CL2 = Math.sqrt(1.0 - SL2 * SL2);
  const W1H2 = W1 * CL2 + W2 * SL2, W2H2 = W2 * CL2 - W1 * SL2;
  const W3H2 = W3 * CL2 + W4 * SL2, W4H2 = W4 * CL2 - W3 * SL2;
  const U1 = 1.0 - (Q * SDEL + T * RP1M), U2 = 1.0 - (Q * SDEL + T * RP2P);
  const U3 = 1.0 - (Q * SDEL + T * RM2M), U4 = 1.0 - (Q * SDEL + T * RM1P);
  const C11 = libm.cos(FAC2 * U1), S11 = libm.sin(FAC2 * U1);
  const C22 = libm.cos(FAK * U2), S22 = libm.sin(FAK * U2);
  const C23 = libm.cos(FAK * U3), S23 = libm.sin(FAK * U3);
  const C14 = libm.cos(FAC2 * U4), S14 = libm.sin(FAC2 * U4);
  const U1G = 1.0 / (1.0 + Q * SDEL - T * RP1M), U2G = 1.0 / (1.0 + Q * SDEL - T * RP2P);
  const U3G = 1.0 / (1.0 + Q * SDEL - T * RM2M), U4G = 1.0 / (1.0 + Q * SDEL - T * RM1P);
  const VR1 = (1.0 - C11) / U1, VI1 = S11 / U1, VR2 = (1.0 - C22) / U2, VI2 = S22 / U2;
  const VR3 = (1.0 - C23) / U3, VI3 = S23 / U3, VR4 = (1.0 - C14) / U4, VI4 = S14 / U4;
  const gr = (a, b, c, s, u) => (a * (1.0 - c) - b * s) * u;
  const gi = (a, b, c, s, u) => (a * s + b * (1.0 - c)) * u;
  const VR1G = gr(W3, W4, C11, S11, U1G), VR2G = gr(W3, W4, C22, S22, U2G);
  const VR3G = gr(W3, W4, C23, S23, U3G), VR4G = gr(W3, W4, C14, S14, U4G);
  const VR5G = gr(W3H2, W4H2, C11, S11, U1G), VR6G = gr(W3H1, W4H1, C22, S22, U2G);
  const VR7G = gr(W3H1, W4H1, C23, S23, U3G), VR8G = gr(W3H2, W4H2, C14, S14, U4G);
  const VI1G = gi(W3, W4, C11, S11, U1G), VI2G = gi(W3, W4, C22, S22, U2G);
  const VI3G = gi(W3, W4, C23, S23, U3G), VI4G = gi(W3, W4, C14, S14, U4G);
  const VI5G = gi(W3H2, W4H2, C11, S11, U1G), VI6G = gi(W3H1, W4H1, C22, S22, U2G);
  const VI7G = gi(W3H1, W4H1, C23, S23, U3G), VI8G = gi(W3H2, W4H2, C14, S14, U4G);
  const VR1H = gr(W1, W2, C11, S11, U1G), VR2H = gr(W1, W2, C22, S22, U2G);
  const VR3H = gr(W1, W2, C23, S23, U3G), VR4H = gr(W1, W2, C14, S14, U4G);
  const VR5H = gr(W1H2, W2H2, C11, S11, U1G), VR6H = gr(W1H1, W2H1, C22, S22, U2G);
  const VR7H = gr(W1H1, W2H1, C23, S23, U3G), VR8H = gr(W1H2, W2H2, C14, S14, U4G);
  const VI1H = gi(W1, W2, C11, S11, U1G), VI2H = gi(W1, W2, C22, S22, U2G);
  const VI3H = gi(W1, W2, C23, S23, U3G), VI4H = gi(W1, W2, C14, S14, U4G);
  const VI5H = gi(W1H2, W2H2, C11, S11, U1G), VI6H = gi(W1H1, W2H1, C22, S22, U2G);
  const VI7H = gi(W1H1, W2H1, C23, S23, U3G), VI8H = gi(W1H2, W2H2, C14, S14, U4G);
  const E1R = (VR1 - VR1G) * Q * RP1M - (VR1 + VR1G) * SDEL * T;
  const E1I = (VI1 - VI1G) * Q * RP1M - (VI1 + VI1G) * SDEL * T;
  const E2R = (VR2 - VR2G) * Q * RP2P - (VR2 + VR2G) * SDEL * T;
  const E2I = (VI2 - VI2G) * Q * RP2P - (VI2 + VI2G) * SDEL * T;
  const E3R = -(VR3 - VR3G) * Q * RM2M + (VR3 + VR3G) * SDEL * T;
  const E3I = -(VI3 - VI3G) * Q * RM2M + (VI3 + VI3G) * SDEL * T;
  const E4R = -(VR4 - VR4G) * Q * RM1P + (VR4 + VR4G) * SDEL * T;
  const E4I = -(VI4 - VI4G) * Q * RM1P + (VI4 + VI4G) * SDEL * T;
  let E5R = -C23 * ((VR1 - VR5G) * Q * RP1M - (VR1 + VR5G) * SDEL * T);
  E5R = E5R - S23 * ((VI1 - VI5G) * Q * RP1M - (VI1 + VI5G) * SDEL * T);
  let E5I = -C23 * ((VI1 - VI5G) * Q * RP1M - (VI1 + VI5G) * SDEL * T);
  E5I = E5I + S23 * ((VR1 - VR5G) * Q * RP1M - (VR1 + VR5G) * SDEL * T);
  let E6R = -C14 * ((VR2 - VR6G) * Q * RP2P - (VR2 + VR6G) * SDEL * T);
  E6R = E6R - S14 * ((VI2 - VI6G) * Q * RP2P - (VI2 + VI6G) * SDEL * T);
  let E6I = -C14 * ((VI2 - VI6G) * Q * RP2P - (VI2 + VI6G) * SDEL * T);
  E6I = E6I + S14 * ((VR2 - VR6G) * Q * RP2P - (VR2 + VR6G) * SDEL * T);
  let E7R = C11 * ((VR3 - VR7G) * Q * RM2M - (VR3 + VR7G) * SDEL * T);
  E7R = E7R + S11 * ((VI3 - VI7G) * Q * RM2M - (VI3 + VI7G) * SDEL * T);
  let E7I = C11 * ((VI3 - VI7G) * Q * RM2M - (VI3 + VI7G) * SDEL * T);
  E7I = E7I - S11 * ((VR3 - VR7G) * Q * RM2M - (VR3 + VR7G) * SDEL * T);
  let E8R = C22 * ((VR4 - VR8G) * Q * RM1P - (VR4 + VR8G) * SDEL * T);
  E8R = E8R + S22 * ((VI4 - VI8G) * Q * RM1P - (VI4 + VI8G) * SDEL * T);
  let E8I = C22 * ((VI4 - VI8G) * Q * RM1P - (VI4 + VI8G) * SDEL * T);
  E8I = E8I - S22 * ((VR4 - VR8G) * Q * RM1P - (VR4 + VR8G) * SDEL * T);
  const ETHR = E1R + E2R + E3R + E4R + E5R + E6R + E7R + E8R;
  const ETHI = E1I + E2I + E3I + E4I + E5I + E6I + E7I + E8I;
  const SP1M = (SB * CP1 + CB * SP1) * CR - (CB * CP1 - SB * SP1) * SR;
  const SP2P = (SB * CP2 + CB * SP2) * CR + (CB * CP2 - SB * SP2) * SR;
  const SM2M = (SB * CP2 - CB * SP2) * CR - (CB * CP2 + SB * SP2) * SR;
  const SM1P = (SB * CP1 - CB * SP1) * CR + (CB * CP1 + SB * SP1) * SR;
  const P1R = -(VR1 + VR1H) * SP1M, P1I = -(VI1 + VI1H) * SP1M;
  const P2R = -(VR2 + VR2H) * SP2P, P2I = -(VI2 + VI2H) * SP2P;
  const P3R = (VR3 + VR3H) * SM2M, P3I = (VI3 + VI3H) * SM2M;
  const P4R = (VR4 + VR4H) * SM1P, P4I = (VI4 + VI4H) * SM1P;
  const P5R = ((VR1 + VR5H) * C23 + (VI1 + VI5H) * S23) * SP1M;
  const P5I = ((VI1 + VI5H) * C23 - (VR1 + VR5H) * S23) * SP1M;
  const P6R = ((VR2 + VR6H) * C14 + (VI2 + VI6H) * S14) * SP2P;
  const P6I = ((VI2 + VI6H) * C14 - (VR2 + VR6H) * S14) * SP2P;
  const P7R = -((VR3 + VR7H) * C11 + (VI3 + VI7H) * S11) * SM2M;
  const P7I = -((VI3 + VI7H) * C11 - (VR3 + VR7H) * S11) * SM2M;
  const P8R = -((VR4 + VR8H) * C22 + (VI4 + VI8H) * S22) * SM1P;
  const P8I = -((VI4 + VI8H) * C22 - (VR4 + VR8H) * S22) * SM1P;
  const EPHR = (P1R + P2R + P3R + P4R + P5R + P6R + P7R + P8R) * CDEL;
  const EPHI = (P1I + P2I + P3I + P4I + P5I + P6I + P7I + P8I) * CDEL;
  return 0.0296 * (ETHR * ETHR + ETHI * ETHI + EPHR * EPHR + EPHI * EPHI);
}
