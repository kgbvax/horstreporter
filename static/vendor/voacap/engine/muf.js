// Layer MUFs and electron density profile.
// Ports of voacapw/{curmuf (CURMUF_orig), lecden, gethp, bendy, pen, f2dis, xlin}.for
import { ftrunc, ipow, fmax, fmin, aif } from './fortran.js';
import * as libm from './libm.js';

// ------------------------------------------------------------------ LECDEN
// Electron density profile for sample area K -> HTR(1:50,1), FNSQ(1:50,1)
export function lecden(C, K) {
  const S = C.S, R = S.RON, M = S.MFAC;
  for (let i = 1; i <= 3; i++) if (S.CONTRL.IELECT[i] > 0) return;
  const FI = R.FI, YI = R.YI, HI = R.HI, HTR = R.HTR, FNSQ = R.FNSQ;
  const o = 3 * (K - 1);
  const XLOW = .8516;
  const HZ = HI[1 + o] - YI[1 + o];
  const XUP = 0.98 * FI[1 + o] / FI[3 + o];
  const HLOW = HZ + YI[1 + o] * (1. + Math.sqrt(1. - XLOW * XLOW));
  const HTE = HI[1 + o] + YI[1 + o];
  let HB2 = HI[3 + o] - YI[3 + o];
  const FCE = FI[1 + o] * FI[1 + o];
  const FC2 = FI[3 + o] * FI[3 + o];
  const HUP = HB2 + YI[3 + o] * (1. - Math.sqrt(1. - XUP * XUP));
  const FUP = XUP * XUP * FC2;
  const FLOW = XLOW * XLOW * FCE;
  let ASP = 0.;
  if (aif(HUP - HLOW) > 0) ASP = (FUP - FLOW) / (HUP - HLOW);
  let FC1, HB1, HT1, LIN, S1;
  if (FI[2 + o] > 0) {
    FC1 = FI[2 + o] * FI[2 + o];
    HB1 = HI[2 + o] - YI[2 + o];
    HT1 = HI[2 + o] + YI[2 + o];
    const HTW = HB2 + YI[3 + o] * (1. - Math.sqrt(1. - FC1 / FC2));
    let to205 = HTW > HI[2 + o] + .001;
    if (!to205) {
      // label 190: force F1 at critical frequency
      let YS = HTW - HB1;
      YS = fmax(1., YS);
      S1 = FC1 / YS;
      HI[2 + o] = HTW;
      YI[2 + o] = YS;
      if (HB2 - HB1 < 0) {
        YI[2 + o] = HI[2 + o] - HB2;
        to205 = true;
      } else {
        LIN = 1;
        M.FSECV[K] = Math.sqrt(FLOW);
        const RT = FI[1 + o] / FI[2 + o];
        let DENOM = 1. - RT * RT;
        DENOM = fmax(.17, DENOM);
        const YB = (HI[2 + o] - HI[1 + o]) / DENOM;
        if (YS - YB >= 0) {
          YS = YB;
          YI[2 + o] = YS;
          S1 = FC1 / YS;
          HB1 = HI[1 + o];
        }
        HT1 = HTW;
      }
    }
    if (to205) {
      LIN = 0;
      YI[2 + o] = fmin(YI[2 + o], (HI[2 + o] - HI[1 + o] + 1.));
      M.FSECV[K] = -1.;
    }
  }
  // label 215: D-region
  const HD = 70.;
  const XTAIL = .85;
  const HEX = HI[1 + o] - XTAIL * YI[1 + o];
  const FNX = 1. - XTAIL * XTAIL;
  const ALP = 2. * (HI[1 + o] - HEX) / (FNX * YI[1 + o] * YI[1 + o]);
  const FSQ = FNX * libm.exp(-ALP * (HEX - HD));
  HTR[1] = HD;
  HTR[5] = HEX;
  let HDIF = (HTR[5] - HTR[1]) * .25;
  HDIF = fmax(0., HDIF);
  HTR[4] = HTR[5] - fmin(1.0, HDIF);
  HTR[2] = HTR[1] + HDIF;
  HTR[3] = (HTR[2] + HTR[4]) * 0.5;
  HTR[11] = HI[1 + o];
  HDIF = (HTR[11] - HTR[5]) / 6.;
  for (let IH = 6; IH <= 10; IH++) HTR[IH] = HTR[IH - 1] + HDIF;
  HTR[17] = HI[1 + o] + YI[1 + o];
  HDIF = (HTR[17] - HTR[11]) / 6.;
  for (let IH = 12; IH <= 16; IH++) HTR[IH] = HTR[IH - 1] + HDIF;
  HTR[11] = 0.5 * (HTR[10] + HTR[12]);
  HTR[50] = HI[3 + o];
  let noF1 = !(FI[2 + o] > 0);
  if (!noF1) {
    HB2 = HI[3 + o] - YI[3 + o];
    HB1 = HI[2 + o] - YI[2 + o] + .00001;
    if (HB2 - HB1 <= 0) noF1 = true;
  }
  if (noF1) {
    HTR[18] = HI[3 + o] - YI[3 + o];
    HDIF = (HTR[50] - HTR[18]) / 32.;
    for (let IH = 19; IH <= 49; IH++) HTR[IH] = HTR[IH - 1] + HDIF;
  } else {
    HTR[18] = HI[2 + o] - YI[2 + o];
    HTR[18] = fmax(HTR[18], HTR[17] + 1.);
    HTR[28] = HI[2 + o];
    HDIF = (HTR[28] - HTR[18]) / 10.;
    for (let IH = 19; IH <= 27; IH++) HTR[IH] = HTR[IH - 1] + HDIF;
    HDIF = (HTR[50] - HTR[28]) / 22.;
    for (let IH = 29; IH <= 49; IH++) HTR[IH] = HTR[IH - 1] + HDIF;
  }
  // label 155
  HB1 = fmax(HI[1 + o], (HI[2 + o] - YI[2 + o]));
  for (let IH = 1; IH <= 50; IH++) {
    let FND = 0., FNE = 0., FN1 = 0., FN2 = 0., FNVAL = 0.;
    const H = HTR[IH];
    if (aif(H - HLOW) > 0 && aif(H - HUP) < 0) FNVAL = FUP + ASP * (H - HUP);
    // label 245
    let lab;
    if (H - HEX < 0) lab = 275;
    else if (H - HTE <= 0) {
      const Z = (H - HI[1 + o]) / YI[1 + o];
      FNE = FCE * (1. - Z * Z);
      lab = H - HEX < 0 ? 275 : 285;
    } else lab = 285;
    if (lab === 275) FND = FCE * FSQ * libm.exp(ALP * (H - HD));
    // label 285
    if (FI[2 + o] > 0 && HB1 - H <= 0 && H - HT1 <= 0) {
      if (LIN <= 0) {
        const Z = (H - HI[2 + o]) / YI[2 + o];
        FN1 = FC1 * (1.0 - Z * Z);
      } else {
        FN1 = S1 * (H - (HI[2 + o] - YI[2 + o]));
      }
    }
    // label 345
    if (HB2 - H <= 0) {
      const Z = (H - HI[3 + o]) / YI[3 + o];
      FN2 = FC2 * (1.0 - Z * Z);
    }
    FNSQ[IH] = fmax(FND, FNE, FNVAL, FN1, FN2);
  }
}

// ------------------------------------------------------------------ GETHP
// Virtual (HPX) and true (HTX) height of reflection at frequency FXX
export function gethp(C, FXX) {
  // literal label translation: every arithmetic IF goes through aif() so
  // NaN takes the Fortran (third-label) branch
  const S = C.S, DT = S.DATR, HTR = S.RON.HTR, FNSQ = S.RON.FNSQ;
  const FR = FXX * FXX;
  if (aif(FR - FNSQ[1]) <= 0) return [HTR[1], HTR[1]];   // 435: [HPX, HTX]
  let HT;
  found: {
    for (let IH = 1; IH <= 49; IH++) {
      const a = FNSQ[IH], b = FNSQ[IH + 1];
      let lab;
      const s0 = aif(a - b);
      if (s0 < 0) lab = 465; else if (s0 === 0) lab = 455; else lab = 480;
      if (lab === 455) {
        const t = aif(FR - a);
        if (t === 0) { HT = HTR[IH]; break found; }        // 460
        continue;                                          // 490
      }
      if (lab === 465) lab = aif(a - FR) <= 0 ? 470 : 475;
      if (lab === 470) { if (aif(FR - b) < 0) lab = 475; else continue; }
      if (lab === 480) { if (aif(a - FR) < 0) continue; lab = 485; }
      if (lab === 485) { if (aif(FR - b) <= 0) continue; lab = 475; }
      // 475
      HT = HTR[IH] + (FR - a) * (HTR[IH + 1] - HTR[IH]) / (b - a);
      break found;
    }
    HT = HTR[50];
  }
  let HP = 0;
  HT = HT - HTR[1];
  const HRMZ = HT * DT.TWDIV * DT.XNPL;
  const NPL = DT.NPL;
  const interpY = (ZI) => {                                // labels 535-615
    if (aif(ZI - HTR[1]) <= 0) return FNSQ[1];
    for (let IH = 1; IH <= 49; IH++) {
      const a = HTR[IH], b = HTR[IH + 1];
      let lab;
      const s0 = aif(a - b);
      if (s0 < 0) lab = 585; else if (s0 === 0) lab = 565; else lab = 605;
      if (lab === 565) {
        if (aif(ZI - a) === 0) return FNSQ[IH];            // 575
        continue;
      }
      if (lab === 585) lab = aif(a - ZI) <= 0 ? 595 : 600;
      if (lab === 595) { if (aif(ZI - b) < 0) lab = 600; else continue; }
      if (lab === 605) { if (aif(a - ZI) < 0) continue; lab = 610; }
      if (lab === 610) { if (aif(ZI - b) <= 0) continue; lab = 600; }
      // 600
      return FNSQ[IH] + (ZI - a) * (FNSQ[IH + 1] - FNSQ[IH]) / (b - a);
    }
    return FNSQ[50];
  };
  for (let IG = 1; IG <= DT.NT; IG++) {
    let ZG = 1.0 - DT.XT[IG];
    let ZI = HT * (1. - DT.TWDIV * (ipow(ZG, NPL))) + HTR[1];
    let YSQ = interpY(ZI) / FR;
    YSQ = fmin(YSQ, 0.9999);
    let YMUP = 1. / Math.sqrt(1. - YSQ);
    YMUP = YMUP * (ipow(ZG, NPL - 1));
    ZG = 1. + DT.XT[IG];
    ZI = HT * (1. - DT.TWDIV * (ipow(ZG, NPL))) + HTR[1];
    YSQ = interpY(ZI) / FR;
    YSQ = fmin(YSQ, 0.9999);
    let ZMUP = 1. / Math.sqrt(1. - YSQ);
    ZMUP = ZMUP * (ipow(ZG, NPL - 1));
    HP = HP + DT.WT[IG] * (YMUP + ZMUP);
  }
  return [HTR[1] + HRMZ * HP, HTR[1] + HT];
}

// ------------------------------------------------------------------ BENDY / PEN
export function bendy(C, I, K, F) {
  const R = C.S.RON, j = I + 3 * (K - 1);
  let X = F / R.FI[j];
  X = fmin(X, 0.999);
  return 0.5 * X * R.YI[j] * libm.log((1. + X) / (1. - X));
}
export function pen(C, I, K, F) {
  const R = C.S.RON, j = I + 3 * (K - 1);
  let X = F / R.FI[j];
  X = fmax(X, 1.001);
  return R.YI[j] * libm.log((1. + X) / (X - 1.)) * X;
}

// ------------------------------------------------------------------ F2DIS
export function f2dis(C, FMUF, SSN, CLAT, FREQ, ABB) {
  const F2D = C.S.TWO.F2D;
  let SIG;
  if (F2D[1] <= 0) {
    SIG = 0.15 * FMUF / 1.28155;
    return fmax(SIG, 0.001);
  }
  const CL = CLAT * 57.29577;
  let ICC = ftrunc(ABB / 4.0 + 1.55);
  if (ICC > 6) ICC = 1;
  const I = FREQ <= FMUF ? 8 : 0;
  let ICL = ftrunc(9.5 - Math.abs(CL) / 10.);
  if (ICL < 1) ICL = 1;
  if (ICL > 8) ICL = 8;
  const IZ = ICL + I;
  let J = 2;
  if (SSN <= 50.) J = 1;
  if (SSN > 100.) J = 3;
  if (CL <= 0.) J = J + 3;
  SIG = Math.abs(FMUF - F2D[IZ + 16 * (J - 1) + 96 * (ICC - 1)] * FMUF) / 1.28;
  if (SIG <= 0.001) SIG = 0.001;
  return SIG;
}

// ------------------------------------------------------------------ XLIN
// Linear interpolation in table XN/YN (1-based arrays, column K of NTAB)
export function xlin(X, XN, YN, NTAB, K) {
  // literal label translation (arithmetic IFs via aif: NaN -> third label)
  const ISMIN = NTAB * (K - 1);
  const ISMAX = NTAB * K;
  let IS = ISMIN + 1;
  if (aif(XN[IS] - X) > 0) return YN[IS];                // 2
  const NMIN1 = NTAB - 1;
  for (let J = 1; J <= NMIN1; J++) {
    IS = ISMIN + J;
    const a = XN[IS], b = XN[IS + 1];
    const s0 = aif(a - b);
    let interp = false;
    if (s0 < 0) {                                          // 8
      if (aif(a - X) <= 0) { if (aif(X - b) < 0) interp = true; }   // 9
      else interp = true;                                  // 10
    } else if (s0 === 0) {                                 // 5
      if (aif(X - a) === 0) return YN[IS];
    } else if (aif(a - X) >= 0 && aif(X - b) > 0) interp = true;   // 11, 12
    if (interp) {
      const A = YN[IS], B = X - a, Cc = YN[IS + 1] - YN[IS], D = b - a;
      return A + B * Cc / D;
    }
  }
  return YN[ISMAX];
}

// ------------------------------------------------------------------ CURMUF (original)
// CURMUF -> CURMUF_orig, or CURMUF_alex for absorption mode 'A'/'a' (F2DIS
// then takes CLAT/CLCK of sample area LX(KS), LX = 2,3,4)
export function curmuf(C) {
  const alex = C.versn[7] === 'A' || C.versn[7] === 'a';
  const lx = (k) => (alex ? [0, 2, 3, 4][k] : k);
  const S = C.S, R = S.RON, M = S.MUFS, E = S.ES, D = S.DON, K = S.CON, IT = S.TIME.IT;
  const FI = R.FI, YI = R.YI, HI = R.HI;
  const { D2R, R2D, PIO2, RZ } = K;
  const FQDEL = 0.1, NFQ = 4, AE = 0.5, A1 = 0.5, A2 = 0.5, DZF = 2000., BEX = 9.5;
  const x = (j, k) => j + 3 * (k - 1);
  const KT = 1;
  const KR = R.KFX < 2 ? 1 : R.KFX === 2 ? 2 : 3;
  let KS;
  {
    let lab;
    if (KR - 2 < 0) lab = 125;
    else if (KR === 2) lab = 120;
    else {
      if (Math.abs(FI[x(3, KT)] - FI[x(3, KR)]) - .01 <= 0) lab = 120;
      else {
        const d = FI[x(3, KT)] - FI[x(3, KR)];
        lab = d < 0 ? 125 : d === 0 ? 120 : 135;
      }
    }
    if (lab === 120) lab = FI[x(1, KT)] - FI[x(1, KR)] <= 0 ? 125 : 135;
    KS = lab === 125 ? KT : KR;
  }
  lecden(C, KS);
  const XTE = 1.0 / Math.sqrt(1.0 + AE * YI[x(1, KS)] / HI[x(1, KS)]);
  const FXE = XTE * FI[x(1, KS)];
  let FX1 = 0.0;
  if (FI[x(2, KS)] > 0) {
    const XT1 = 1.0 / Math.sqrt(1.0 + A1 * YI[x(2, KS)] / HI[x(2, KS)]);
    FX1 = XT1 * FI[x(2, KS)];
  }
  let XT2 = 1.0 / Math.sqrt(1.0 + A2 * YI[x(3, KS)] / HI[x(3, KS)]);
  let FX2 = XT2 * FI[x(3, KS)];
  if (D.GCDKM - DZF < 0) {
    const A = -1. + 1. / XT2;
    const BETA = 1. + A * libm.exp(-BEX * D.GCDKM / DZF);
    FX2 = BETA * FX2;
    XT2 = XT2 * BETA;
  }
  // E layer MUF
  let HPE, HTE;
  if (S.MFAC.IEDP < 0) [HPE, HTE] = gethp(C, FXE);
  else { HTE = 104.25; HPE = 125.30; }
  let DELE = fmax(0.0, D.AMIND);
  let DEL = DELE * D2R;
  let PHE = libm.asin(RZ * libm.cos(DEL) / (RZ + HPE));
  let NHOPS = ftrunc(.5 * D.GCDKM / ((PIO2 - DEL - PHE) * RZ));
  let PSI = D.GCDKM / (2. * RZ);
  let XHOPS = NHOPS + 1;
  PSI = PSI / XHOPS;
  let CPSI = libm.cos(PSI);
  let SPSI = libm.sin(PSI);
  let TANP = SPSI / (1. - CPSI + HPE / RZ);
  PHE = libm.atan(TANP);
  DEL = PIO2 - PHE - PSI;
  let CDEL = libm.cos(DEL);
  let SPHE = RZ * CDEL / (RZ + HTE);
  let SECP = 1. / Math.sqrt(1. - SPHE * SPHE);
  M.EMUF[IT] = FXE * SECP;
  DELE = DEL * R2D;
  M.SIGL[1] = fmax(0.01, 0.1 * M.EMUF[IT]);
  M.SIGU[1] = M.SIGL[1];
  M.DELMUF[1] = DELE; M.HPMUF[1] = HPE; M.HTMUF[1] = HTE; M.FVMUF[1] = FXE; M.AFMUF[1] = 0.0;
  M.NHOPMF[1] = XHOPS;
  M.YFOT[1] = M.EMUF[IT] - 1.28 * M.SIGL[1];
  M.YHPF[1] = M.EMUF[IT] + 1.28 * M.SIGU[1];
  M.YMUF[1] = M.EMUF[IT];
  // F2 layer MUF
  let HP2, HT2;
  if (S.MFAC.IEDP < 0) [HP2, HT2] = gethp(C, FX2);
  else {
    HT2 = HI[x(3, KS)] - YI[x(3, KS)] + YI[x(3, KS)] * (1. - Math.sqrt(1. - XT2 * XT2));
    if (FI[x(2, KS)] <= 0) {
      HP2 = HI[x(3, KS)] - YI[x(3, KS)] + bendy(C, 3, KS, FX2) + (pen(C, 1, KS, FX2) - 2. * YI[x(1, KS)]);
    } else [HP2, HT2] = gethp(C, FX2);
  }
  let DEL2 = fmax(0.0, D.AMIND);
  DEL = DEL2 * D2R;
  PHE = libm.asin(RZ * libm.cos(DEL) / (RZ + HP2));
  NHOPS = ftrunc(.5 * D.GCDKM / ((PIO2 - DEL - PHE) * RZ));
  XHOPS = NHOPS + 1;
  PSI = D.GCDKM / ((2. * RZ) * XHOPS);
  CPSI = libm.cos(PSI);
  SPSI = libm.sin(PSI);
  TANP = SPSI / (1. - CPSI + HP2 / RZ);
  PHE = libm.atan(TANP);
  DEL = PIO2 - PHE - PSI;
  CDEL = libm.cos(DEL);
  SPHE = RZ * CDEL / (RZ + HT2);
  SECP = 1. / Math.sqrt(1. - SPHE * SPHE);
  let FOB1 = FX2 * SECP;
  let NTRY = 0;
  let FOB2 = FOB1;
  let XHP = (HP2 - HT2) / RZ;
  let HPX2;
  for (;;) {
    FOB1 = FOB2;
    const XMUT = SPHE * SPHE;
    const XFSQ = FOB1 * FOB1 / (FI[x(3, KS)] * FI[x(3, KS)]);
    const SPH = XFSQ * XMUT * XHP * (HT2 + 2. * (RZ + HT2) * XHP);
    HPX2 = HP2 + SPH;
    TANP = SPSI / (1. - CPSI + HPX2 / RZ);
    PHE = libm.atan(TANP);
    DEL = PIO2 - PHE - PSI;
    CDEL = libm.cos(DEL);
    SPHE = RZ * CDEL / (RZ + HT2);
    SECP = 1. / Math.sqrt(1. - SPHE * SPHE);
    FOB2 = FX2 * SECP;
    NTRY = NTRY + 1;
    if ((S.INFORM.INFO & 8) > 0) C.w99('(A,I2,3(A,F8.2))', ' "CURMUF"  F2-LAYER  NTRY=', NTRY, '  HP=', HP2, '  MARTYN CORR=', SPH, '  FOB=', FOB2);
    if (Math.abs(FOB2 - FOB1) - FQDEL <= 0) break;
    if (NFQ - NTRY < 0) break;
  }
  M.F2MUF[IT] = FOB2;
  DEL2 = DEL * R2D;
  let FREQ = .9 * M.F2MUF[IT];
  let SIG = f2dis(C, M.F2MUF[IT], D.SSN, R.CLAT[lx(KS)], FREQ, S.GEOG.CLCK[lx(KS)]);
  M.SIGL[3] = fmax(0.01, SIG);
  FREQ = 1.1 * M.F2MUF[IT];
  SIG = f2dis(C, M.F2MUF[IT], D.SSN, R.CLAT[lx(KS)], FREQ, S.GEOG.CLCK[lx(KS)]);
  M.SIGU[3] = fmax(0.01, SIG);
  M.DELMUF[3] = DEL2; M.HPMUF[3] = HPX2; M.HTMUF[3] = HT2; M.FVMUF[3] = FX2; M.AFMUF[3] = 0.0;
  M.NHOPMF[3] = XHOPS;
  M.YFOT[3] = M.F2MUF[IT] - 1.28 * M.SIGL[3];
  M.YMUF[3] = M.F2MUF[IT];
  M.YHPF[3] = M.F2MUF[IT] + 1.28 * M.SIGU[3];
  if (FI[x(2, KS)] <= 0) {
    M.F1MUF[IT] = M.EMUF[IT];
    M.SIGL[2] = +M.SIGL[1]; M.SIGU[2] = +M.SIGU[1];
    M.DELMUF[2] = M.DELMUF[1]; M.HPMUF[2] = M.HPMUF[1]; M.HTMUF[2] = M.HTMUF[1];
    M.FVMUF[2] = M.FVMUF[1]; M.AFMUF[2] = M.AFMUF[1]; M.NHOPMF[2] = M.NHOPMF[1];
    M.YFOT[2] = M.YFOT[1]; M.YMUF[2] = M.YMUF[1]; M.YHPF[2] = M.YHPF[1];
  } else {
    // F1 layer MUF
    const [HP1, HT1] = gethp(C, FX1);
    let DEL1 = fmax(0.0, D.AMIND);
    DEL = DEL1 * D2R;
    PHE = libm.asin(RZ * libm.cos(DEL) / (RZ + HP1));
    NHOPS = ftrunc(.5 * D.GCDKM / ((PIO2 - DEL - PHE) * RZ));
    PSI = D.GCDKM / (2. * RZ);
    XHOPS = NHOPS + 1;
    PSI = PSI / XHOPS;
    CPSI = libm.cos(PSI);
    SPSI = libm.sin(PSI);
    TANP = SPSI / (1. - CPSI + HP1 / RZ);
    PHE = libm.atan(TANP);
    DEL = PIO2 - PHE - PSI;
    CDEL = libm.cos(DEL);
    SPHE = RZ * CDEL / (RZ + HT1);
    SECP = 1. / Math.sqrt(1. - SPHE * SPHE);
    FOB1 = FX1 * SECP;
    NTRY = 0;
    FOB2 = FOB1;
    XHP = (HP1 - HT1) / RZ;
    let HPY2;
    for (;;) {
      FOB1 = FOB2;
      const XFSQ = FOB1 * FOB1 / (FI[x(2, KS)] * FI[x(2, KS)]);
      const XMUT = SPHE * SPHE;
      const SPH = XFSQ * XMUT * XHP * (HT1 + 2. * (RZ + HT1) * XHP);
      HPY2 = HP1 + SPH;
      TANP = SPSI / (1. - CPSI + HPY2 / RZ);
      PHE = libm.atan(TANP);
      DEL = PIO2 - PHE - PSI;
      CDEL = libm.cos(DEL);
      SPHE = RZ * CDEL / (RZ + HT1);
      SECP = 1. / Math.sqrt(1. - SPHE * SPHE);
      FOB2 = FX1 * SECP;
      NTRY = NTRY + 1;
      if ((S.INFORM.INFO & 8) > 0) C.w99('(A,I2,3(A,F8.2))', ' "CURMUF"  F1-LAYER  NTRY=', NTRY, '  HP=', HP1, '  MARTYN CORR=', SPH, '  FOB=', FOB2);
      if (Math.abs(FOB2 - FOB1) - FQDEL <= 0) break;
      if (NFQ - NTRY < 0) break;
    }
    M.F1MUF[IT] = FOB2;
    DEL1 = DEL * R2D;
    M.SIGL[2] = fmax(0.01, 0.1 * M.F1MUF[IT]);
    M.SIGU[2] = M.SIGL[2];
    M.DELMUF[2] = DEL1; M.HPMUF[2] = HPY2; M.HTMUF[2] = HT1; M.FVMUF[2] = FX1; M.AFMUF[2] = 0.0;
    M.NHOPMF[2] = XHOPS;
    M.YFOT[2] = M.F1MUF[IT] - 1.28 * M.SIGL[2];
    M.YMUF[2] = M.F1MUF[IT];
    M.YHPF[2] = M.F1MUF[IT] + 1.28 * M.SIGU[2];
  }
  // label 240: sporadic E MUF
  const DELS = fmax(0.0, D.AMIND);
  M.ESMUF[IT] = 1000.;
  let KSX = 0, TDELX = 0, SECPX = 0, HOP = 0;
  for (let k = 1; k <= R.KM; k++) {
    if (E.FS[x(2, k)] <= 0) continue;
    DEL = DELS * D2R;
    PHE = libm.asin(RZ * libm.cos(DEL) / (RZ + E.HS[k]));
    NHOPS = ftrunc(.5 * D.GCDKM / ((PIO2 - DEL - PHE) * RZ));
    HOP = NHOPS + 1;
    PSI = 0.5 * D.GCD / HOP;
    const TDEL = (libm.cos(PSI) - RZ / (RZ + E.HS[k])) / libm.sin(PSI);
    CDEL = 1. / Math.sqrt(1. + TDEL * TDEL);
    SPHE = RZ * CDEL / (RZ + E.HS[k]);
    SECP = 1. / Math.sqrt(1. - SPHE * SPHE);
    const ESD = E.FS[x(2, k)] * SECP;
    if (M.ESMUF[IT] - ESD > 0) {
      M.ESMUF[IT] = ESD;
      KSX = k;
      TDELX = TDEL;
      SECPX = SECP;
    }
  }
  if (M.ESMUF[IT] - 1000. >= 0) {
    M.DELMUF[4] = 0.0; M.HPMUF[4] = 0.0; M.HTMUF[4] = 0.0; M.FVMUF[4] = 0.0;
    M.AFMUF[4] = 0.0; M.NHOPMF[4] = 0; M.YFOT[4] = 0.0; M.YMUF[4] = 0.0;
    M.YHPF[4] = 0.0; M.SIGL[4] = 0.0; M.SIGU[4] = 0.0; M.ESMUF[IT] = 0.0;
  } else {
    M.DELMUF[4] = libm.atan(TDELX) * R2D;
    M.HPMUF[4] = E.HS[KSX];
    M.HTMUF[4] = M.HPMUF[4];
    M.FVMUF[4] = E.FS[x(2, KSX)];
    M.AFMUF[4] = 0.0;
    M.NHOPMF[4] = ftrunc(HOP);
    M.YMUF[4] = M.ESMUF[IT];
    const XES = FI[x(1, KS)] - E.FS[x(1, KSX)];
    const ZDIF = 0.1, FZERO = 0.1;
    M.SIGU[4] = (E.FS[x(3, KSX)] - E.FS[x(2, KSX)]) / 1.28;
    const SIGB = (E.FS[x(2, KSX)] - E.FS[x(1, KSX)]) / 1.28;
    const SIGZ = (E.FS[x(2, KSX)] - FZERO) / 3.1;
    if (XES + ZDIF < 0) M.SIGL[4] = SIGB;
    else if (XES - ZDIF < 0) M.SIGL[4] = SIGB + ((XES + ZDIF) / (2. * ZDIF)) * (M.SIGU[4] - SIGB);
    else M.SIGL[4] = M.SIGU[4];
    M.SIGL[4] = fmin(M.SIGL[4], SIGZ);
    E.FS[x(1, KSX)] = E.FS[x(2, KSX)] - 1.28 * M.SIGL[4];
    M.SIGL[4] = M.SIGL[4] * SECPX;
    M.SIGU[4] = M.SIGU[4] * SECPX;
    M.YFOT[4] = M.ESMUF[IT] - 1.28 * M.SIGL[4];
    M.YHPF[4] = M.ESMUF[IT] + 1.28 * M.SIGU[4];
  }
  // circuit MUF (no Es)
  M.FOT[IT] = fmax(M.YFOT[1], M.YFOT[2], M.YFOT[3]);
  M.ALLMUF[IT] = fmax(M.EMUF[IT], M.F1MUF[IT], M.F2MUF[IT]);
  M.HPF[IT] = fmax(M.YHPF[1], M.YHPF[2], M.YHPF[3]);
  if (aif(M.EMUF[IT] - M.ALLMUF[IT]) >= 0) { M.ANGMUF[IT] = M.DELMUF[1]; M.MODMUF = 1; }
  else if (aif(M.F1MUF[IT] - M.ALLMUF[IT]) >= 0) { M.ANGMUF[IT] = M.DELMUF[2]; M.MODMUF = 2; }
  else { M.ANGMUF[IT] = M.DELMUF[3]; M.MODMUF = 3; }
}
