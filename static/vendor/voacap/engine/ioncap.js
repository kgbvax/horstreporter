// IONCAP antenna models (types 21-30): wp10dwin/{ioninit, iongain, cisi}.for
// IONGAIN2 has a blanket SAVE: X survives between calls and is read on the
// DELTA<=0 path (efficiency polynomial for monopoles), so it is kept in the
// per-run context (C.ionX), starting at 0 like Fortran static storage.
import { nint, powc, ftrunc, fmax, fmin } from './fortran.js';
import * as libm from './libm.js';

export function ioninit(index, parm) {
  const r = { asig: parm[4], aeps: parm[3], and: 0, anl: 0, anh: 0, aex: [0, 0, 0, 0, 0] };
  switch (index) {
    case 1: r.and = parm[6]; r.anl = parm[7]; r.anh = parm[8]; break;
    case 2: r.anl = parm[6]; r.anh = parm[7]; r.and = 0.; break;
    case 3: case 4: r.anl = parm[6]; r.anh = parm[7]; r.and = 0.; r.aex[1] = parm[8]; break;
    case 5: r.anl = -.25; r.and = 0.; r.anh = 0.; r.aex[1] = parm[6]; break;
    case 6:
      r.and = parm[6]; r.anl = parm[7]; r.anh = parm[8];
      r.aex[1] = parm[9]; r.aex[2] = parm[10]; r.aex[3] = parm[11]; r.aex[4] = parm[12];
      break;
    case 7: r.and = parm[6]; r.anl = parm[7]; r.anh = parm[8]; r.aex[1] = parm[9]; break;
    case 8: r.anl = parm[6]; r.anh = parm[7]; r.and = 0.; break;
    case 9: r.and = parm[6]; r.anl = parm[7]; r.anh = parm[8]; r.aex[1] = parm[9]; break;
    case 10: r.and = parm[6]; r.anl = parm[7]; r.anh = parm[8]; r.aex[1] = parm[9]; r.aex[2] = parm[10]; break;
    default: break;
  }
  return r;
}

// CISI(X) -> [CI, SI]
export function cisi(X) {
  let CI, SI;
  if (X - 1. < 0) {
    const SQ = X * X;
    CI = .5772156649 + libm.log(X);
    let TERM = -1. * SQ / 4.;
    let G = 4.;
    for (;;) {
      CI = CI + TERM;
      TERM = -1. * TERM * SQ * (G - 2.) / ((G - 1.) * G * G);
      G = G + 2.;
      if (Math.abs(TERM) - .00005 <= 0) break;
    }
    SI = 0.;
    TERM = X;
    G = 3.;
    for (;;) {
      SI = SI + TERM;
      TERM = -1. * TERM * SQ * (G - 2.) / ((G - 1.) * G * G);
      G = G + 2.;
      if (Math.abs(TERM) - .00005 <= 0) break;
    }
    return [CI, SI];
  }
  const X2 = X * X;
  const T = libm.cos(X), S = libm.sin(X);
  let G = ((((X2 + 48.196927) * X2 + 482.485984) * X2 + 1114.978885) * X2 + 449.690326) * X2;
  G = ((((X2 + 42.252855) * X2 + 302.757865) * X2 + 352.018498) * X2 + 21.821899) / G;
  let F = ((((X2 + 40.021433) * X2 + 322.624911) * X2 + 570.236280) * X2 + 157.105423) * X;
  F = ((((X2 + 38.027264) * X2 + 265.187033) * X2 + 335.677320) * X2 + 38.102495) / F;
  SI = 1.5708 - F * T - G * S;
  CI = F * S - G * T;
  return [CI, SI];
}

// ionGAIN (wrapper: blends type 3/4 toward the 90-degree value) -> [RAIN, EFF]
export function iongain(C, kop, toaz, ysig, yeps, ynd, ynl, ynh, tex, DELTA, FMC) {
  let [RAIN, EFF] = iongain2(C, kop, toaz, ysig, yeps, ynd, ynl, ynh, tex, DELTA, FMC);
  if (kop === 3 || kop === 4) {
    const [RAIN_90] = iongain2(C, kop, 0., ysig, yeps, ynd, ynl, ynh, tex, 1.570796, FMC);
    const gmorph = powc(libm.sin(DELTA), 4);
    RAIN = RAIN_90 * gmorph + RAIN * (1. - gmorph);
  }
  return [RAIN, EFF];
}

const COT = (x) => 1. / libm.tan(x);

function iongain2(C, KOP, TOAZ, YSIG, YEPS, YND, YNL, YNH, TEX, DELTA, FMC) {
  const K = C.S.CON, PI = K.PI, PIO2 = K.PIO2;
  const RINTW = 18.06;
  let SOK = 0.0;
  let RAIN = 0.;
  let EFF = 0.0;
  const floor = -30.;
  const SIGMA = YSIG, ER = YEPS, BETA = TOAZ;
  let PHI = YND, EL = YNL, H = YNH;
  const EX = [0, TEX[1], TEX[2], TEX[3], TEX[4]];
  if (SIGMA <= 0.) throw new Error('In GAIN, SIGMA<=0.');
  SOK = 0.;
  let lab;
  if (DELTA <= 0.) { RAIN = floor; lab = 610; }
  else {
    const RELTA = DELTA;
    C.ionX = 18000. * SIGMA / FMC;
    const T = libm.cos(RELTA), Q = libm.sin(RELTA);
    const R = Q * Q, S = R * R;
    const ERT = ER - T * T;
    const RHO = Math.sqrt((ERT) * (ERT) + C.ionX * C.ionX);
    const RHO12 = Math.sqrt(RHO);
    const ALPHA = -libm.atan(C.ionX / ERT);
    let U = (ER * ER + C.ionX * C.ionX);
    const V = Math.sqrt(U);
    const ASXV = libm.asin(C.ionX / V);
    let CV = Math.sqrt(RHO * RHO + U * U * S - 2. * RHO * U * R * libm.cos(ALPHA + 2. * ASXV))
      / (RHO + U * R + 2. * RHO12 * V * Q * libm.cos(ALPHA * .5 + ASXV));
    RAIN = 0.;
    let A = 2. * RHO12 * Q * V * libm.sin(ALPHA * .5 + ASXV);
    const WAVE = 299.7925 / FMC;
    let B = RHO - U * R;
    let PSIV;
    if (B < 0) PSIV = libm.atan(A / B) + 3.141593;
    else if (B === 0) PSIV = A < 0 ? -1.570796 : A === 0 ? 0. : 1.570796;
    else PSIV = libm.atan(A / B);
    SOK = EX[1];
    const RETA = BETA * .017453293;
    let PSIH = libm.atan(2. * RHO12 * Q * libm.sin(ALPHA * .5) / (RHO - R));
    const SB = libm.sin(RETA), CB = libm.cos(RETA);
    C.ionX = 1.;
    let CH = Math.sqrt(RHO * RHO + S - 2. * RHO * R * libm.cos(ALPHA))
      / (RHO + R + 2. * RHO12 * Q * libm.cos(ALPHA * .5));
    if (Math.abs(CV - CH) <= .001) CV = CH;
    let EL1, FAC;
    if (EL < 0) { EL1 = Math.abs(EL); FAC = 3.1416 * EL1; }
    else { FAC = 3.1416 * EL / WAVE; EL1 = EL / WAVE; }
    let HWAVE, H1;
    if (H > 0) { HWAVE = 6.2832 * H / WAVE; H1 = H / WAVE; }
    else { H1 = Math.abs(H); HWAVE = 6.2832 * H1; }
    let RHI = PHI * .017453293;
    switch (KOP) {
      case 1: {
        const U1 = 1. - T * libm.sin(RHI + RETA);
        const U2 = 1. - T * libm.sin(RHI - RETA);
        RAIN = 3.2 * powc(libm.cos(RHI) * libm.sin(FAC * U1) * libm.sin(FAC * U2) / (U1 * U2), 2)
          * (powc(CB - libm.sin(RHI) * T, 2) * (CH * CH + 1. - 2. * CH * libm.cos(PSIH - 2. * HWAVE * Q))
            + SB * SB * (CV * CV + 1. - 2. * CV * libm.cos(PSIV - 2. * HWAVE * Q)) * R);
        lab = 385; break;
      }
      case 10: {
        const HT = EX[1];
        SOK = 0.;
        const SS = EX[2];
        const E = libm.sin(RHI), F = libm.cos(RHI);
        const D = Math.sqrt(SS * SS + HT * HT);
        const SG = HT / D, CG = SS / D;
        const HTWAVE = 6.283185308 * HT / WAVE;
        const YH = PSIH - 2. * HWAVE * Q;
        const YV = PSIV - 2. * HWAVE * Q;
        const U1 = 1. - T * libm.sin(RETA + RHI);
        const U2 = 1. - T * libm.sin(RHI - RETA);
        const ELFAC = F * libm.sin(FAC * U1) * libm.sin(FAC * U2) / (U1 * U2);
        const ELFAC2 = ELFAC * ELFAC;
        const Y = 6.283185308 / WAVE * (SS - D * (Q * SG + T * CG * CB));
        const Z = Y - 2. * HTWAVE * Q;
        const H1x = 1. + libm.cos(Y) - CH * (libm.cos(YH) * (1. + libm.cos(Z)) - libm.sin(YH) * libm.sin(Z));
        const H2 = -libm.sin(Y) - CH * (-libm.sin(YH) * (1. + libm.cos(Z)) - libm.cos(YH) * libm.sin(Z));
        const HK = H1x * H1x + H2 * H2;
        const BRK = CB - E * T;
        const HRAIN = ELFAC2 * BRK * BRK * HK;
        const V1 = 1. + libm.cos(Y) - CV * (libm.cos(YV) * (1. + libm.cos(Z)) - libm.sin(YV) * libm.sin(Z));
        const V2 = -libm.sin(Y) - CV * (-libm.sin(YV) * (1. + libm.cos(Z)) - libm.cos(YV) * libm.sin(Z));
        const VK = V1 * V1 + V2 * V2;
        const BRV = SB * SB * R;
        const VRAIN = ELFAC2 * BRV * VK;
        RAIN = (HRAIN + VRAIN) * 0.8;
        lab = 385; break;
      }
      case 8: {
        const FAC2 = FAC * 2.;
        const TWAVE = HWAVE * .15916;
        if (TWAVE - .20 < 0) {
          EFF = TWAVE * (6.335 + TWAVE * (67.95 - TWAVE * (693. - 1600. * TWAVE)));
          EFF = 20. * libm.log10(EFF);
        } else EFF = 0.0;
        const HAC2 = HWAVE + HWAVE;
        const HAC4 = HAC2 + HAC2;
        const [W5, W6] = cisi(HAC2);
        const [W7, W8] = cisi(HAC4);
        const CIN2 = .577215 + libm.log(HAC2) - W5;
        const CIN4 = .577215 + libm.log(HAC4) - W7;
        const RA = 30. * (-.5 * libm.cos(HAC2) * CIN4 + (1. + libm.cos(HAC2)) * CIN2
          + libm.sin(HAC2) * (.5 * W8 - W6));
        U = T * SB;
        const HK = 1. + CH * CH - 2. * CH * libm.cos(PSIH - 2. * HWAVE * Q);
        const Cc = 1. - libm.cos(FAC2 * U) * libm.cos(FAC2) - U * libm.sin(FAC2 * U)
          - 0.5 * libm.sin(FAC2) * libm.sin(FAC2) * (1. - U * U);
        const HQ = Q * HWAVE;
        const CHQ = libm.cos(HQ), SHQ = libm.sin(HQ);
        const CFAC2 = libm.cos(FAC2), SFAC2 = libm.sin(FAC2);
        A = CFAC2 * CHQ - Q * SFAC2 * SHQ - libm.cos(HWAVE + FAC2);
        B = Q * SFAC2 * CHQ + CFAC2 * SHQ - Q * libm.sin(HWAVE + FAC2);
        let BPRIM = 0.0;
        if (A !== 0.) BPRIM = libm.atan(B / A);
        const SPHIP = 1. - U * U;
        let G2 = 0.0;
        if (SPHIP !== 0.) G2 = HK * powc(2. * Cc * CB / SPHIP, 2);
        let F1 = 0.0;
        if (T !== 0.) F1 = (A * A + B * B) * (1. - 2. * CV * libm.cos(PSIV - 2. * BPRIM) + CV * CV) / (T * T);
        RAIN = 30. * (G2 + F1) / RA;
        C.ionX = 1.;
        lab = 385; break;
      }
      case 7: case 9: {
        let HT = EX[1];
        SOK = 0.;
        if (HT < 0.) HT = Math.abs(HT); else HT = HT / WAVE;
        let G = (HT - H1) / EL1;
        if (KOP === 9) G = 0.5 * G;
        const P = Math.sqrt(1. - G * G);
        const E = libm.sin(RHI);
        RHI = libm.asin(E / P);
        const SISUM = libm.sin(RHI + RETA), SIDIF = libm.sin(RETA - RHI);
        const COSUM = libm.cos(RHI + RETA), CODIF = libm.cos(RHI - RETA);
        const COPSI1 = Q * G + T * P * CODIF, COPSI2 = Q * G + T * P * COSUM;
        const COPSI3 = -Q * G + T * P * CODIF, COPSI4 = -Q * G + T * P * COSUM;
        const COPSI5 = T * G + Q * P * CODIF, COPSI6 = T * G + Q * P * COSUM;
        const COPSI7 = -T * G + Q * P * CODIF, COPSI8 = -T * G + Q * P * COSUM;
        const U1 = 1. - COPSI1, U2 = 1. - COPSI2, U3 = 1. - COPSI3, U4 = 1. - COPSI4;
        let W1 = libm.cos(PSIH - 2. * HWAVE * Q);
        let W2 = libm.sin(PSIH - 2. * HWAVE * Q);
        let W3 = libm.cos(PSIV - 2. * HWAVE * Q);
        let W4 = libm.sin(PSIV - 2. * HWAVE * Q);
        const FAC2 = FAC * 2.;
        if (KOP - 9 < 0) {
          const Y1 = U1 * SISUM, Y2 = U2 * SIDIF, Y3 = U3 * SISUM, Y4 = U4 * SIDIF;
          const Z1 = libm.cos(FAC2 * U1) - 1., Z2 = libm.cos(FAC2 * U2) - 1.;
          const Z3 = libm.cos(FAC2 * U3) - 1., Z4 = libm.cos(FAC2 * U4) - 1.;
          const V1 = libm.sin(FAC2 * U1), V2 = libm.sin(FAC2 * U2);
          const V3 = libm.sin(FAC2 * U3), V4 = libm.sin(FAC2 * U4);
          const UC27 = U2 * COPSI7, UC18 = U1 * COPSI8, UC45 = U4 * COPSI5, UC36 = U3 * COPSI6;
          RAIN = .025 * (P * P * (powc((Y2 * Z1 - Y1 * Z2) / (U1 * U2) - CH / (U3 * U4)
            * (Y4 * (W1 * Z3 + W2 * V3) - Y3 * (W1 * Z4 + W2 * V4)), 2)
            + powc((-Y2 * V1 + Y1 * V2) / (U1 * U2) - CH / (U3 * U4)
              * (Y4 * (W2 * Z3 - W1 * V3) - Y3 * (W2 * Z4 - W1 * V4)), 2))
            + powc((Z1 * UC27 - Z2 * UC18) / (U1 * U2) - CV / (U3 * U4)
              * (W3 * (Z3 * UC45 - Z4 * UC36) + W4 * (V3 * UC45 - V4 * UC36)), 2)
            + powc((-V1 * UC27 + V2 * UC18) / (U1 * U2) - CV / (U3 * U4)
              * (W3 * (-V3 * UC45 + V4 * UC36) + W4 * (Z3 * UC45 - Z4 * UC36)), 2));
          RAIN = 2. * RAIN;
          C.ionX = 1.;
        } else {
          const A6 = 1. + libm.cos(FAC2 * (U1 + U2)) - libm.cos(FAC2 * U1) - libm.cos(FAC2 * U2);
          const B6 = -libm.sin(FAC2 * (U1 + U2)) + libm.sin(FAC2 * U1) + libm.sin(FAC2 * U2);
          const A7 = 1. + libm.cos(FAC2 * (U3 + U4)) - libm.cos(FAC2 * U3) - libm.cos(FAC2 * U4);
          const B7 = -libm.sin(FAC2 * (U3 + U4)) + libm.sin(FAC2 * U3) + libm.sin(FAC2 * U4);
          const X7 = COPSI8 / U2 - COPSI7 / U1;
          const Y7 = COPSI5 / U3 - COPSI6 / U4;
          const X8 = SIDIF / U1 - SISUM / U2;
          const Y8 = SIDIF / U3 - SISUM / U4;
          PSIV = PSIV - PI;
          PSIH = PSIH + PI;
          W1 = libm.cos(PSIH - 2. * HWAVE * Q);
          W2 = libm.sin(PSIH - 2. * HWAVE * Q);
          W3 = libm.cos(PSIV - 2. * HWAVE * Q);
          W4 = libm.sin(PSIV - 2. * HWAVE * Q);
          const F7 = X7 * A6 + Y7 * CV * (A7 * W3 - B7 * W4);
          const G7 = X7 * B6 + Y7 * CV * (A7 * W4 + B7 * W3);
          const F8 = X8 * A6 + Y8 * CH * (A7 * W1 - B7 * W2);
          const G8 = X8 * B6 + Y8 * CH * (A7 * W2 + B7 * W1);
          RAIN = .05 * (F7 * F7 + G7 * G7 + P * P * (F8 * F8 + G8 * G8));
        }
        lab = 385; break;
      }
      case 6: {
        // (sic) Fortran: IF(abs(DELTA-PIO2).gt.0001) -- "0001" is the INTEGER 1,
        // not .0001: every elevation within 1 rad of vertical (> ~32.7 deg)
        // takes the "vertical" branch and gets floor + SOK.
        if (!(Math.abs(DELTA - PIO2) > 1)) { RAIN = floor; lab = 610; break; }
        SOK = 0.;
        let DY = EX[2] / WAVE; if (EX[2] <= 0.) DY = Math.abs(EX[2]);
        let DZ = EX[3] / WAVE; if (EX[3] <= 0.) DZ = Math.abs(EX[3]);
        let DX = EX[4] / WAVE; if (EX[4] <= 0.) DX = Math.abs(EX[4]);
        const CHI = CH, PSIHI = PSIH;
        CH = -CHI * libm.cos(PSIHI);
        PSIH = -CHI * libm.sin(PSIHI);
        let EP, NEP;
        if (PHI % 2. !== 0) { EP = 1.; NEP = 1; } else { EP = 0.; NEP = 0; }
        const NN = ftrunc((PHI - EP) / 2.);
        const M = ftrunc(EX[1]);
        const CVI = CV, PSIVI = PSIV;
        CV = -CVI * libm.cos(PSIVI);
        PSIV = -CVI * libm.sin(PSIVI);
        const FAC1 = FAC;
        const FAC3 = PI * DY;
        const DENOM = 1. - SB * SB * T * T;
        const SEL = libm.cos(FAC1 * SB * T) - libm.cos(FAC1);
        const SV = SB * Q;
        const SZ = libm.sin(2. * PI * DX * CB * T);
        let SX = EP;
        const FAC4 = T * SB;
        for (let I = 1; I <= NN; I++) {
          const FN = 2 * I - 1 + NEP;
          SX = SX + 2.0 * libm.cos(FN * FAC3 * FAC4);
        }
        const FAC6 = (SEL * SX * SZ) / DENOM;
        let HREAL = 0., HIMG = 0., VREAL = 0., VIMG = 0.;
        const CA = new Float64Array(11), SA = new Float64Array(11);
        for (let J = 1; J <= M; J++) {
          const FM = J - 1;
          const ARG = 2.0 * PI * Q * (H1 + FM * DZ);
          CA[J] = libm.cos(ARG);
          SA[J] = libm.sin(ARG);
        }
        for (let J = 1; J <= M; J++) {
          HREAL = HREAL + 1.0 * (CA[J] * (1. + CH) + PSIH * SA[J]);
          HIMG = HIMG + 1.0 * (SA[J] * (1. - CH) + PSIH * CA[J]);
        }
        const EH = FAC6 * CB * Math.sqrt(HREAL * HREAL + HIMG * HIMG);
        for (let J = 1; J <= M; J++) {
          VREAL = VREAL + 1.0 * (CA[J] * (1. + CV) + PSIV * SA[J]);
          VIMG = VIMG + 1.0 * (SA[J] * (1. - CV) + PSIV * CA[J]);
        }
        const EV = FAC6 * SV * Math.sqrt(VREAL * VREAL + VIMG * VIMG);
        const VALUE = Math.sqrt(EH * EH + EV * EV);
        if (VALUE <= .00001) { RAIN = floor; lab = 610; break; }
        RAIN = 20. * libm.log10(VALUE);
        SOK = 0.0;
        lab = 610; break;
      }
      case 3: case 4: {
        const [W, W1] = cisi(FAC * 4.);
        const [W2, W3] = cisi(FAC * 2.);
        const G = COT(FAC);
        const SS = SB * SB;
        const Cc = T * T;
        const ci_kl = W2, si_kl = W3, ci_2kl = W, si_2kl = W1;
        const cin_kl = .577 + libm.log(2. * FAC) - ci_kl;
        const cin_2kl = .577 + libm.log(4. * FAC) - ci_2kl;
        const sin2kl = 1.;
        const xR = 30. * ((1. - G * G) * cin_2kl + 4. * G * G * cin_kl + 2. * G * (si_2kl - 2. * si_kl)) / sin2kl;
        const xKv = CV * CV + 1. - 2. * CV * libm.cos(PSIV - 2. * HWAVE * Q);
        const xKh = CH * CH + 1. - 2. * CH * libm.cos(PSIH - 2. * HWAVE * Q);
        const xt1 = libm.cos(FAC * SB * T) - libm.cos(FAC);
        const xb1 = 1. - SS * Cc;
        const xt2 = (xKv * SS * R + xKh * CB * CB) / sin2kl;
        RAIN = 120. / xR * powc(xt1 / xb1, 2) * xt2;
        lab = 385; break;
      }
      case 5: case 2: {
        if (KOP === 5) SOK = EX[1]; else SOK = H;
        const TEMP = H;
        H = EL;
        EL = TEMP;
        let Aa;
        if (H > 0) { Aa = 6.283185 * H / WAVE; C.ionX = H / WAVE; }
        else { const H1b = Math.abs(H); Aa = H1b * 6.283185; C.ionX = H1b; }
        const D = 2. * Aa;
        const Z = 2. * D;
        const [W, W1] = cisi(Z);
        const [W2, W3] = cisi(D);
        HWAVE = 6.283 * C.ionX;
        let RA = 30. * (-.5 * libm.cos(D) * (.577215 + libm.log(Z) - W)
          + (1. + libm.cos(D)) * (.577215 + libm.log(D) - W2) + libm.sin(D) * (.5 * W1 - W3));
        if (EL1 - 0.2 < 0) RA = 400. * EL1 * EL1 * RINTW / 16.;
        let DENOM = libm.cos(HWAVE * Q) - libm.cos(HWAVE);
        if (DENOM === 0.) DENOM = 0.00000001;
        const BPRIM = libm.atan((libm.sin(HWAVE * Q) - Q * libm.sin(HWAVE)) / DENOM);
        RAIN = 30. * (powc((libm.cos(HWAVE * Q) - libm.cos(HWAVE)) / (T * libm.cos(BPRIM)), 2)
          * (CV * CV + 1. - 2. * CV * libm.cos(PSIV - 2. * BPRIM))) / RA;
        lab = 385; break;
      }
      default: throw new Error('IONGAIN bad KOP ' + KOP);
    }
  }
  if (lab === 385) {
    RAIN = fmax(RAIN, 0.00001);
    RAIN = 10. * libm.log10(RAIN);
  }
  // label 610: efficiency
  const k = [0, 620, 625, 615, 615, 625, 615, 620, 630, 620, 620, 615][KOP];
  let l = k;
  if (l === 625) {
    const X = C.ionX;
    if (X >= .35) l = 615;
    else {
      EFF = (((6416.702573 * X - 6091.33295) * X + 2179.890548) * X - 364.8173803) * X + 25.64620146;
      EFF = -EFF;
    }
  }
  if (l === 615) EFF = 0.0;
  else if (l === 620) EFF = -1.7;
  RAIN = RAIN + EFF + SOK;
  if (KOP !== 2 && RAIN <= floor) RAIN = floor + EFF;
  return [RAIN, EFF];
}

export { nint };
