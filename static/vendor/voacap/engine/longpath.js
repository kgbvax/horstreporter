// Long-path model (paths > 10000 km and METHOD 30 smoothing).
// Ports of voacapw/{gmloss, settxr (SETTXR_orig), seltxr (SELTXR_orig),
// lngpat, convh, gettop, tabs, babs}.for
import { fmt, ftrunc, fmax, fmin, aif } from './fortran.js';
import { gain, pwrdb, prbmuf } from './noise.js';
import * as libm from './libm.js';

const x3 = (j, k) => j + 3 * (k - 1);
const x45 = (i, k) => i + 45 * (k - 1);
const xfob = (a, h, k) => a + 40 * (h - 1) + 1200 * (k - 1);

// ------------------------------------------------------------------ GMLOSS
export function gmloss(C) {
  const S = C.S, Z = S.ZON, X = S.REFLX, L = S.LOSX, LP = S.LPATH, D = S.DON;
  for (let IM = 1; IM <= 7; IM++) {
    Z.OBF[IM] = 1000.; Z.ADV[IM] = 1000.; Z.FSLOS[IM] = 1000.; Z.TLOSS[IM] = 1000.;
    Z.ABPS[IM] = 1000.; Z.EFF[IM] = 0.0; Z.GRLOS[IM] = 1000.0; Z.RGAIN[IM] = 0.0;
    Z.TGAIN[IM] = 0.0; Z.HN[IM] = -1.; Z.PROB[IM] = 0.001; Z.CREL[IM] = 0.001;
    Z.RELY[IM] = 0.001; Z.SPRO[IM] = 0.001; Z.FLDST[IM] = -1000.0; Z.SIGPOW[IM] = -1000.;
    Z.SN[IM] = -1000.; Z.TIMED[IM] = -1.; Z.HP[IM] = -1.; Z.B[IM] = -1.; Z.NMODE[IM] = 5;
  }
  settxr(C);
  for (let JJ = 1; JJ <= 2; JJ++) {
    const K = S.FRQ.ITXRCP[JJ];
    for (let IA = 1; IA <= L.IAFTXR[K]; IA++) {
      if (X.HPFLX[x45(IA, K)] - 70. < 0) continue;
      if (X.DELFX[x45(IA, K)] - D.AMIND < 0) continue;
      LP.TXRGML[IA + 45 * (JJ - 1)] = L.TGAINX[x45(IA, K)] - (L.ANDVX[x45(IA, K)] + L.ADVX[x45(IA, K)]);
    }
  }
}

// ------------------------------------------------------------------ SETTXR (original)
const LX5 = [0, 1, 3, 5];
// SETTXR -> SETTXR_orig, or SETTXR_alex for absorption mode 'A'/'a'
export function settxr(C) {
  const alex = C.versn[7] === 'A' || C.versn[7] === 'a';
  const S = C.S, X = S.REFLX, L = S.LOSX, U = S.MUFS, R = S.RON, G = S.GEOG;
  const SD = S.SIGD, E = S.ES, Y = S.RAYS, AM = S.ALLMODE, K0 = S.CON, D = S.DON;
  const FREQ = S.FRQ.FREQ;
  const DEND = fmin(4000., D.GCDKM);
  for (let JJ = 1; JJ <= 2; JJ++) {
    const K = S.FRQ.ITXRCP[JJ];
    for (let IA = 1; IA <= 45; IA++) { X.GML[x45(IA, K)] = -999.; X.FHP[x45(IA, K)] = 999.; }
    let haveGood = false;
    if (alex) {
      // SETTXR_alex: mark every bad mode with HPFLX = 0 (a COMMON write)
      for (let IA = 1; IA <= 45; IA++) {
        const a = x45(IA, K);
        const bad = IA > L.IAFTXR[K] || X.HPFLX[a] < 70 || X.DELFX[a] < D.AMIND || (DEND / X.GDFLX[a] - 0.9) < 0;
        if (bad) X.HPFLX[a] = 0;
        else haveGood = true;
      }
    } else {
      for (let IA = 1; IA <= 45; IA++) {
        if (X.HPFLX[x45(IA, K)] - 70. < 0) break;              // -> 90 (insert over-the-MUF)
        const XHPM = DEND / X.GDFLX[x45(IA, K)];
        if (XHPM - 0.9 < 0) continue;
        if (X.DELFX[x45(IA, K)] - D.AMIND < 0) continue;
        haveGood = true;                                        // -> 95
        break;
      }
    }
    if (!haveGood) {
      const IM = U.MODMUF;
      X.DELFX[x45(1, K)] = U.DELMUF[IM];
      X.HPFLX[x45(1, K)] = U.HPMUF[IM];
      X.HTFLX[x45(1, K)] = U.HTMUF[IM];
      X.FVFLX[x45(1, K)] = U.FVMUF[IM];
      X.AFFLX[x45(1, K)] = U.AFMUF[IM];
      const XHOP = U.NHOPMF[IM];
      X.GDFLX[x45(1, K)] = D.GCDKM / XHOP;
      X.IMODE[x45(1, K)] = U.MODMUF;
    }
    const GYZK = G.GYZ[alex ? LX5[K] : K];             // Alex: GYZ(LX(K)), LX = 1,3,5
    const BC = libm.pow(FREQ + GYZK, 1.98);
    const AC = 677.2 * G.ABIY[K];
    for (let IA = 1; IA <= 45; IA++) {
      const a = x45(IA, K);
      L.TGAINX[a] = -10.;
      L.ANDVX[a] = 1000.;
      L.ADVX[a] = 1000.;
      L.GRLOSX[a] = 0.0;
      if (X.HPFLX[a] < 70.) continue;
      if (!alex && X.DELFX[a] < D.AMIND) continue;      // removed in SETTXR_alex
      const DEL = X.DELFX[a] * K0.D2R;
      const CDEL = libm.cos(DEL);
      if (!(R.FI[x3(1, K)] < X.FVFLX[a])) {
        let XNSQ;
        if (SD.HTLOSS <= X.HTFLX[a]) XNSQ = 10.2;
        else {
          const HNUX = 61. + 3. * (X.HTFLX[a] - 70.) / 18.;
          XNSQ = SD.XNUZ * libm.exp(-2. * (HNUX - 60.) / SD.HNU);
        }
        const HEFF = fmin(100., X.HTFLX[a]);
        let SINP = K0.RZ * CDEL / (K0.RZ + HEFF);
        let SECP = 1. / Math.sqrt(1. - SINP * SINP);
        L.ANDVX[a] = SECP * AC / (BC + XNSQ);
        const XV = fmax(X.FVFLX[a] / R.FI[x3(1, K)], SD.XVE);
        const ADX = SD.AFE + SD.BFE * libm.log(XV);
        SINP = K0.RZ * CDEL / (K0.RZ + X.HPFLX[a]);
        SECP = 1. / Math.sqrt(1. - SINP * SINP);
        L.ADVX[a] = SECP * X.AFFLX[a] * (libm.pow(X.FVFLX[a] + GYZK, 1.98) + XNSQ) / (BC + XNSQ) + ADX;
        L.AOFX[a] = 0.0;
      } else {
        const XNSQ = 10.2;
        let SINP = K0.RZ * CDEL / (K0.RZ + 100.);
        let SECP = 1. / Math.sqrt(1. - SINP * SINP);
        L.ANDVX[a] = SECP * AC / (BC + XNSQ);
        SINP = K0.RZ * CDEL / (K0.RZ + X.HPFLX[a]);
        SECP = 1. / Math.sqrt(1. - SINP * SINP);
        L.ADVX[a] = SECP * X.AFFLX[a] * (libm.pow(X.FVFLX[a] + GYZK, 1.98) + XNSQ) / (BC + XNSQ);
        L.AOFX[a] = 0.0;
        if (E.FS[x3(2, K)] > 0.) {
          let FSDEAD = Y.IFOB[xfob(1, 3, K)];
          FSDEAD = FSDEAD / 1000.;
          const FMHZ = fmax(FREQ, FSDEAD);
          const SINS = K0.RZ * CDEL / (K0.RZ + E.HS[K]);
          const SECS = 1. / Math.sqrt(1. - SINS * SINS);
          const ESD = E.FS[x3(2, K)] * SECS;
          let P = prbmuf(C, FMHZ, ESD, U.YMUF[4], 4);
          P = fmax(.1, P);
          P = fmin(.9, P);
          L.AOFX[a] = -10. * libm.log10(1. - P);
        }
      }
      let Yg = 0.0;
      for (let IG = 1; IG <= R.KM; IG++) Yg = Yg + gain(C, -IG, DEL, FREQ)[0];
      L.GRLOSX[a] = Yg / R.KM;
      const [Ya, TEFF] = gain(C, JJ, DEL, FREQ);
      L.TGAINX[a] = Ya;
      if (JJ === 2) L.EFFLP[IA] = TEFF;
      const SPHET = K0.RZ * CDEL / (K0.RZ + X.HTFLX[a]);
      let CPHET = 1. - SPHET * SPHET;
      CPHET = fmax(0.00000001, CPHET);
      CPHET = Math.sqrt(CPHET);
      const IS = U.MODMUF;
      const PROS = prbmuf(C, FREQ, U.YMUF[IS], U.YMUF[IS], IS);
      const XLS = -10. * libm.log10(PROS) / CPHET;
      if ((S.INFORM.INFO & 2) > 0) {
        C.w99('(2(A,I2),A,2F7.2,A,2F7.2)', ' "SETTXR" LAY=', IS, '  IA=', IA, '  FRQ,YMUF=', FREQ, U.YMUF[IS],
          '   MD OTMs,OTM=', XLS, XLS * CPHET);
      }
      L.ANDVX[a] = L.ANDVX[a] + XLS;
      AM.PROB[JJ] = PROS;
    }
  }
}

// ------------------------------------------------------------------ SELTXR (original)
// SELTXR -> SELTXR_orig, or SELTXR_alex for absorption mode 'A'/'a'
export function seltxr(C) {
  const alex = C.versn[7] === 'A' || C.versn[7] === 'a';
  const S = C.S, X = S.REFLX, L = S.LOSX, LP = S.LPATH, D = S.DON;
  for (let JJ = 1; JJ <= 2; JJ++) {
    const K = S.FRQ.ITXRCP[JJ];
    const DEND = fmin(D.GCDKM, 4000.);
    let XHPM, IHOP, bail = false;
    if (alex) {
      // SELTXR_alex: the first mode with HPFLX >= 70 (SETTXR_alex zeroed the
      // bad ones); if there is none LTXRGM(JJ) keeps its previous value (sic)
      for (let IA = 1; IA <= 45; IA++) if (X.HPFLX[x45(IA, K)] >= 70.) { LP.LTXRGM[JJ] = IA; break; }
      XHPM = DEND / X.GDFLX[x45(LP.LTXRGM[JJ], K)];
      IHOP = ftrunc(XHPM);
    } else {
    LP.LTXRGM[JJ] = 1;
    // label 105
    XHPM = DEND / X.GDFLX[x45(LP.LTXRGM[JJ], K)];
    IHOP = ftrunc(XHPM);
    if (XHPM - 0.9 < 0) {
      for (;;) {                                    // label 110
        LP.LTXRGM[JJ] = LP.LTXRGM[JJ] + 1;
        if (X.HPFLX[x45(LP.LTXRGM[JJ], K)] <= 70.) { bail = true; break; }
        if (LP.LTXRGM[JJ] - L.IAFTXR[K] > 0) { bail = true; break; }
        if (X.DELFX[x45(LP.LTXRGM[JJ], K)] - D.AMIND < 0) continue;
        break;                                       // -> 115 (XHPM/IHOP of mode 1, sic)
      }
    }
    }
    if (bail) {                                                   // label 95
      LP.LTXRGM[JJ] = LP.LTXRGM[JJ] - 1;
      if ((S.INFORM.INFO & 8) > 0 && LP.LTXRGM[JJ] > 1) {
        C.w99('(13h "SELTXR" JJ=,I1,27h  CHANGE IN MODE INDEX FROM,9h "1" TO ",I2,25H" USING "LTXRGM-1" VICE 1)', JJ, LP.LTXRGM[JJ]);
      }
      continue;
    }
    // label 115
    const HOPX = IHOP;
    let YHPM = XHPM - HOPX;
    const IST = (S.INFORM.INFO & 4) > 0 ? 1 : 2;
    let LSAV = 0;
    const IDNXS = LP.LTXRGM[JJ];
    for (let IDF = IST; IDF <= 2; IDF++) {
      let XFRACT;
      if (IDF === 2) { XFRACT = 0.5; LP.LTXRGM[JJ] = IDNXS; } else XFRACT = .05;
      if (aif(YHPM - XFRACT) > 0) YHPM = 1. - YHPM;
      const l0 = x45(LP.LTXRGM[JJ], K);
      let GMAX = L.TGAINX[l0] - XHPM * (L.ANDVX[l0] + L.ADVX[l0]);
      let DELMAX = Math.abs(X.DELFX[l0] - LP.DELOPT);
      const LS = LP.LTXRGM[JJ];
      for (let IA = LS; IA <= L.IAFTXR[K]; IA++) {
        const a = x45(IA, K);
        if (X.HPFLX[a] - 70. <= 0) continue;
        const XHOP = DEND / X.GDFLX[a];
        IHOP = ftrunc(XHOP);
        if (!alex && XHOP - 0.9 < 0) continue;            // removed in SELTXR_alex
        const HOPX2 = IHOP;
        let YHOP = XHOP - HOPX2;
        if (aif(YHOP - 0.5) > 0) YHOP = 1. - YHOP;
        const GNOW = L.TGAINX[a] - XHOP * (L.ANDVX[a] + L.ADVX[a]);
        X.GML[a] = GNOW;
        X.FHP[a] = YHOP;
        const DELNOW = Math.abs(X.DELFX[a] - LP.DELOPT);
        let take;
        if (Math.abs(GNOW - GMAX) - LP.GMIN <= 0) {
          if (Math.abs(YHOP - YHPM) - LP.YMIN <= 0) take = DELNOW - DELMAX < 0;
          else take = YHOP - YHPM < 0;
        } else take = aif(GNOW - GMAX) > 0;
        if (take) {
          LP.LTXRGM[JJ] = IA;
          XHPM = XHOP;
          GMAX = GNOW;
          DELMAX = DELNOW;
          YHPM = YHOP;
        }
      }
      // label 165
      if (IST === 1) {
        if (IDF === 1) LSAV = LP.LTXRGM[JJ];
        else if (LP.LTXRGM[JJ] !== LSAV) {
          C.w99('(A,I2,A,A,I3,A,I3)', ' "SELTXR" JJ= ', JJ, '  CHANG', 'ING FROM 0.05 TO 0.5 CHANGED SELECT MODE FROM ',
            LSAV, ' TO', LP.LTXRGM[JJ]);
        }
      }
    }
  }
}

// ------------------------------------------------------------------ CONVH
// returns [CH, PTOT]
export function convh(C, GD, PHE, DEL, HP, RAY) {
  const K0 = C.S.CON;
  const DENOM = fmax(Math.abs(libm.sin(GD)), .000001);
  const PSI = K0.PIO2 - DEL - PHE;
  let GM = GD - 2. * PSI;
  GM = fmax(GM, 0.001);
  const PTOT = 2. * RAY + (K0.RZ + HP) * GM;
  const SMALLC = (PTOT / K0.RZ) * libm.cos(DEL) / DENOM;
  let CH = 10. * libm.log10(SMALLC);
  CH = fmin(CH, 15.);
  return [CH, PTOT];
}

// ------------------------------------------------------------------ GETTOP
export function gettop(C, DIKM) {
  const S = C.S, R = S.RON, K0 = S.CON, FREQ = S.FRQ.FREQ;
  const DEL = S.LPATH.DELOPT * K0.D2R;
  const RCOSD = K0.RZ * libm.cos(DEL);
  const FPE = [0, 0, 0, 0];
  for (let JF = 1; JF <= 3; JF++) {
    const HT = R.HI[x3(1, JF)];
    const FV = R.FI[x3(1, JF)];
    let SPHE = RCOSD / (K0.RZ + HT);
    SPHE = SPHE * SPHE;
    SPHE = fmin(SPHE, 0.9999);
    FPE[JF] = FV / Math.sqrt(1. - SPHE);
  }
  const FP1 = fmax(FPE[1], FPE[3]);
  const FP2 = FPE[2];
  const FP3 = fmin(FPE[1], FPE[3]);
  if (FP1 - FP2 < 0 && FREQ - FP2 - .001 < 0 && aif(FREQ - FP1 + .001) > 0) {
    const GMKM = 0.5 * DIKM * (FP2 - FREQ) * (1. / (FP2 - FP1) + 1. / (FP2 - FP3));
    if (aif(GMKM - 1000.) > 0 && aif(DIKM - GMKM - 1000.) > 0) return GMKM;
  }
  return 0.;
}

// ------------------------------------------------------------------ TABS / BABS
export function tabs(C, DEL, HP, DM) {
  const S = C.S, K0 = S.CON, FREQ = S.FRQ.FREQ;
  if (DM <= 0 || HP - 70. <= 0) return 1000.;
  const XI = 0.1;
  const AB = 10.2 + libm.pow(FREQ + S.GEOG.GYZ[3], 1.98);
  let AM = 677.2 * XI / AB;
  const RCOSD = K0.RZ * libm.cos(DEL);
  let SPHE = RCOSD / (K0.RZ + HP);
  const PHE = libm.atan(SPHE / Math.sqrt(1. - SPHE * SPHE));
  const PSI = K0.PIO2 - PHE - DEL;
  const XMHOP = .5 * DM / PSI;
  SPHE = RCOSD / (K0.RZ + 100.);
  const SCPHE = 1. / Math.sqrt(1. - SPHE * SPHE);
  const PORT = XMHOP * SCPHE / (DM * K0.RZ);
  AM = AM * PORT;
  return AM;
}

export function babs(C, DEL, HP, DF) {
  const S = C.S, K0 = S.CON, FREQ = S.FRQ.FREQ;
  if (DF <= 0 || HP - 70. < 0) return 1000.;
  let AF = S.SIGD.ACAV;
  const AB = 10.2 + libm.pow(FREQ + S.GEOG.GYZ[3], 1.98);
  AF = 677.2 * AF / AB;
  const RCOSD = K0.RZ * libm.cos(DEL);
  let SPHE = RCOSD / (K0.RZ + HP);
  const PHE = libm.atan(SPHE / Math.sqrt(1. - SPHE * SPHE));
  const PSI = K0.PIO2 - PHE - DEL;
  const XMHOP = .5 * DF / PSI;
  SPHE = RCOSD / (K0.RZ + 100.);
  const SCPHE = 1. / Math.sqrt(1. - SPHE * SPHE);
  const PORT = XMHOP * SCPHE / (DF * K0.RZ);
  return AF * PORT;
}

// ------------------------------------------------------------------ LNGPAT
export function lngpat(C) {
  const S = C.S, X = S.REFLX, L = S.LOSX, LP = S.LPATH, U = S.MUFS, D = S.DON;
  const AM = S.ALLMODE, SD = S.SIGD, A = S.ANOIS, K0 = S.CON;
  const FREQ = S.FRQ.FREQ;
  const L1 = LP.LTXRGM[1], L2 = LP.LTXRGM[2];
  if (L1 <= 0 || L2 <= 0) return;
  const R2 = S.FRQ.ITXRCP[2];
  const t = (i) => x45(i, 1), r = (i) => x45(i, R2);
  const DEL = .5 * K0.D2R * (X.DELFX[t(L1)] + X.DELFX[r(L2)]);
  const HPX = .5 * (X.HPFLX[t(L1)] + X.HPFLX[r(L2)]);
  const RCOSD = K0.RZ * libm.cos(DEL);
  const SPHE = RCOSD / (K0.RZ + HPX);
  const PHE = libm.atan(SPHE / Math.sqrt(1. - SPHE * SPHE));
  const DT = .5 * X.GDFLX[t(L1)] / K0.RZ;
  const DR = .5 * X.GDFLX[r(L2)] / K0.RZ;
  const RAY = K0.RZ * libm.cos(PHE + DEL) / SPHE;
  const [CH, PTOT] = convh(C, D.GCD, PHE, DEL, HPX, RAY);
  const FREE = 36.58 + 20. * libm.log10(.6214 * PTOT * FREQ) - CH;
  const DI = D.GCD - DT - DR;
  const DIKM = DI * K0.RZ;
  let DM, AMx, AF, DF;
  if (DIKM <= -1.) { DM = 0.; AMx = 0.; AF = 0.; DF = 0.; }
  else {
    const GMKM = gettop(C, DIKM);
    DM = GMKM / K0.RZ;
    DF = DI - DM;
    DF = fmax(DF, 0.0);
    AMx = tabs(C, DEL, HPX, DM);
    AF = babs(C, DEL, HPX, DF);
  }
  const XLM = AMx * DM * K0.RZ;
  const XLF = AF * DF * K0.RZ;
  const XLT = (L.ANDVX[t(L1)] + L.ADVX[t(L1)]) / 2.;
  const XLR = (L.ANDVX[r(L2)] + L.ADVX[r(L2)]) / 2.;
  const GLOSS = .5 * (L.GRLOSX[t(L1)] + L.GRLOSX[r(L2)]);
  let FHOP = DF / (DR + DT);
  FHOP = fmax(FHOP, 1.);
  AM.NMMOD = 1;
  const TLOSL = FREE + XLT + XLM + XLF + XLR + (FHOP - 1.) * GLOSS + SD.ASM
    - L.TGAINX[r(L2)] - L.TGAINX[t(L1)];
  AM.GRLOS[1] = GLOSS;
  AM.HN[1] = 0.5 * D.GCD / (DR + DT);
  AM.HN[1] = fmax(1.0, AM.HN[1]);
  AM.HP[1] = HPX;
  AM.RGAIN[1] = L.TGAINX[r(L2)];
  AM.TGAIN[1] = L.TGAINX[t(L1)];
  AM.EFF[1] = L.EFFLP[L2];
  AM.TIMED[1] = PTOT / K0.VOFL;
  AM.TLOSS[1] = TLOSL;
  AM.B[1] = X.DELFX[t(L1)];
  AM.B[2] = X.DELFX[r(L2)];
  AM.NMODE[1] = X.IMODE[t(L1)];
  AM.NMODE[2] = X.IMODE[r(L2)];
  AM.FSLOS[1] = FREE;
  AM.ADV[1] = (L.ADVX[t(L1)] + L.ADVX[r(L2)]) * .5;
  AM.ABPS[1] = (L.ANDVX[t(L1)] + L.ANDVX[r(L2)]) * .5;
  AM.OBF[1] = (L.AOFX[t(L1)] + L.AOFX[r(L2)]) * .5;
  AM.SIGPOW[1] = pwrdb(C, FREQ) - TLOSL;
  AM.FLDST[1] = 107.2 + pwrdb(C, FREQ) + 20. * libm.log10(FREQ) - TLOSL - AM.RGAIN[1];
  AM.SN[1] = AM.SIGPOW[1] - A.RCNSE - AM.EFF[1];
  let ITRY = 1;
  let IS = AM.NMODE[1];
  let DSLFF = 0, DSUFF = 0;
  for (;;) {
    let P = prbmuf(C, FREQ, U.YMUF[IS], U.YMUF[IS], IS);
    const ZLMUF = -10. * libm.log10(P);
    P = prbmuf(C, FREQ, U.YFOT[IS], U.YFOT[IS], IS);
    const ZLFOT = -10. * libm.log10(P);
    P = prbmuf(C, FREQ, U.YHPF[IS], U.YHPF[IS], IS);
    const ZLHPF = -10. * libm.log10(P);
    const CPR = U.FVMUF[IS] / U.YMUF[IS];
    SD.DSLF = (ZLFOT - ZLMUF) / CPR;
    SD.DSUF = (ZLMUF - ZLHPF) / CPR;
    if (ITRY - 1 <= 0) {
      if (IS - AM.NMODE[2] !== 0) {
        ITRY = 2;
        IS = AM.NMODE[2];
        DSLFF = SD.DSLF;
        DSUFF = SD.DSUF;
        continue;
      }
    } else {
      SD.DSUF = .5 * (SD.DSUF + DSUFF);
      SD.DSLF = .5 * (SD.DSLF + DSLFF);
    }
    break;
  }
  AM.TLLOW[1] = SD.DSL + AM.HN[1] * SD.DSLF;
  AM.TLHGH[1] = SD.DSU + AM.HN[1] * SD.DSUF;
  AM.TLLOW[1] = fmin(AM.TLLOW[1], 25.);
  AM.TLHGH[1] = fmin(AM.TLHGH[1], 25.);
  if ((S.INFORM.INFO & 128) > 0) {
    const X = S.REFLX, L = S.LOSX, LP = S.LPATH;
    for (let JJ = 1; JJ <= 2; JJ++) {
      C.w99('(A1,20X,20hCONTROL AREA NUMBER ,I2,3X,11HMOST RELIAB,3HLE ,I3,/,44H IDX    ABSORP   DEV LOS    OBSCUR    GR LOS,4X,31HA.GAIN   GN-LOS   F HOP  TO ANG,/)',
        '\f', S.FRQ.ITXRCP[JJ], LP.LTXRGM[JJ]);
      const K = S.FRQ.ITXRCP[JJ];
      for (let IA = 1; IA <= L.IAFTXR[K]; IA++) {
        const a = x45(IA, K);
        let OUTDAT;
        if ((X.GML[a] === -999. && X.FHP[a] === 999.) || (L.ANDVX[a] === 1000. && L.ADVX[a] === 1000.)) OUTDAT = ' '.repeat(25);
        else OUTDAT = fmt('(F9.2,F8.4,F8.3)', X.GML[a], X.FHP[a], X.DELFX[a])[0].padEnd(25);
        let MR = ' ';
        if (IA === LP.LTXRGM[JJ]) {
          OUTDAT = OUTDAT.slice(0, 9) + '*' + OUTDAT.slice(10, 17) + '*' + OUTDAT.slice(18);
          MR = '*';
        }
        C.w99('(I4,A1,5F10.2,A25)', IA, MR, L.ANDVX[a], L.ADVX[a], L.AOFX[a], L.GRLOSX[a], L.TGAINX[a], OUTDAT);
      }
    }
    const NHOPS = ftrunc(AM.HN[1] + .01);
    C.w99('(/,/,  14H  NUMBER HOPS ,I3,22H  MOST RELIABLE MODES:,8H   XMTR ,I3,8H   RCVR ,I3,/,11H  F.S.LOSS ,F8.2,3X,8H F-DAYS ,6H XMTR ,F5.2,6H RCVR ,F5.2)',
      NHOPS, S.LPATH.LTXRGM[1], S.LPATH.LTXRGM[2], FREE, AM.PROB[1], AM.PROB[2]);
  }
  AM.PROB[1] = fmin(AM.PROB[1], AM.PROB[2]);
}
