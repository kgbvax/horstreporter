// System performance: LUFFY (short/long path, METHOD 30 smoothing),
// FRQCOM, SETLUF.  Ports of voacapw/{luffy, frqcom, setluf}.for
import { outall } from './output2.js';
import { ftrunc, fmax, fmin } from './fortran.js';
import { lecden } from './muf.js';
import { anois1, genois, pwrdb } from './noise.js';
import {
  selmod, genion, fobby, alosfv, setlng, sigdis, findf, fdist, inmuf, esmod, esreg, allmodes,
} from './modes.js';
import { gmloss, seltxr, lngpat } from './longpath.js';
import { relbil, serprb, mpath } from './relbil.js';
import * as libm from './libm.js';

// ------------------------------------------------------------------ FRQCOM
// FREA is whichever array the caller passes (FREL from HFMUFS, FREA from LUFFY)
export function frqcom(C, FREA, IFREQ) {
  const S = C.S, M = S.MUFS, IT = S.TIME.IT;
  const FLOW = 2., FHIGH = 40.;
  FREA[12] = M.ALLMUF[IT];
  if (IFREQ + 10 === 0) { FREA[1] = M.FOT[IT]; return; }
  let XFL = fmin(M.EMUF[IT], M.F2MUF[IT]);
  let XFH = M.HPF[IT];
  XFL = fmax(FLOW, XFL);
  XFH = fmin(XFH, FHIGH);
  if (XFH - FLOW <= 0) {
    FREA[1] = FLOW;
    for (let IF = 2; IF <= 11; IF++) FREA[IF] = FREA[IF - 1] + 2.;
    return;
  }
  if (XFL - FLOW <= 0) {
    const DELF = (XFH - FLOW) / 11.;
    FREA[1] = FLOW;
    for (let IF = 2; IF <= 11; IF++) FREA[IF] = FREA[IF - 1] + DELF;
    FREA[13] = 0.0;
    return;
  }
  if (XFH - (FLOW + 20.) <= 0) {
    const DELF = (XFH - FLOW) / 9.;
    let NE = ftrunc((XFL - FLOW) / DELF);
    NE = NE + 2;
    FREA[1] = FLOW;
    for (let IF = 2; IF <= NE; IF++) FREA[IF] = FREA[IF - 1] + DELF;
    FREA[NE] = XFL;
    FREA[NE + 1] = FREA[NE - 1] + DELF;
    NE = NE + 2;
    NE = fmin(NE, 11);
    for (let IF = NE; IF <= 11; IF++) FREA[IF] = FREA[IF - 1] + DELF;
    FREA[13] = 0.0;
    return;
  }
  if (XFL - (FLOW + 2.) <= 0) {
    const DELF = (XFH - (FLOW + 2.)) / 9.;
    FREA[1] = FLOW;
    FREA[2] = XFL;
    FREA[3] = FLOW + 2.;
    for (let IF = 4; IF <= 11; IF++) FREA[IF] = FREA[IF - 1] + DELF;
    FREA[13] = 0.0;
    return;
  }
  if ((FHIGH - 2.) - FLOW > 0) {
    let NE = ftrunc((XFL - FLOW) / 2.);
    NE = fmin(NE, 7);
    let XNE = NE;
    let DELF = (XFL - FLOW) / XNE;
    FREA[1] = FLOW;
    for (let IF = 2; IF <= NE; IF++) FREA[IF] = FREA[IF - 1] + DELF;
    XNE = NE;
    DELF = (XFH - FREA[NE]) / (12.0 - XNE - 1.0);
    NE = NE + 1;
    for (let IF = NE; IF <= 11; IF++) FREA[IF] = FREA[IF - 1] + DELF;
    FREA[13] = 0.0;
    return;
  }
  const DELF = ((FHIGH - 2.) - FLOW) / 9.;
  FREA[1] = FLOW;
  for (let IF = 2; IF <= 10; IF++) FREA[IF] = FREA[IF - 1] + DELF;
  FREA[11] = XFL;
  FREA[13] = 0.0;
}

// ------------------------------------------------------------------ SETLUF
export function setluf(C) {
  const S = C.S, F = S.FRQ, O = S.SON, M = S.MUFS, IT = S.TIME.IT;
  let RF = F.FREL[1];
  let REL = O.RELIAB[1];
  let PLUF = S.ION.LUFP;
  PLUF = 0.01 * PLUF;
  for (let IF = 1; IF <= 11; IF++) {
    if (F.FREL[IF] <= 0) continue;
    if (O.RELIAB[IF] - PLUF >= 0) {
      M.XLUF[IT] = F.FREL[IF];
      F.FREL[13] = F.FREL[IF];
      return;
    }
    if (O.RELIAB[IF] - REL > 0) { REL = O.RELIAB[IF]; RF = F.FREL[IF]; }
  }
  M.XLUF[IT] = -RF;
  F.FREL[13] = RF;
}

const ITF = '\f';                     // ITF = CHAR(12)
function mufsLine(C, U) {
  const MFLG = ['', '   ', '   ', '   '];
  MFLG[U.MODMUF] = '(*)';
  const L = C.S.OUTLAB.LAYTYP, items = [];
  for (let IL = 1; IL <= 3; IL++) items.push(MFLG[IL], U.NHOPMF[IL], L[IL], U.YMUF[IL]);
  C.w99("(A,3(A3,I1,A2,1H=,F7.2,2X),/,1X,66(1H=))", '  CIRCUIT(*) MUFS   ', ...items);
}

// ------------------------------------------------------------------ LUFFY
export function luffy(C, IPFLAG) {
  const S = C.S, K0 = S.CONTRL, F = S.FRQ, O = S.SON, D = S.DON, R = S.RON, X = S.REFLX;
  const U = S.MUFS, AM = S.ALLMODE, A = S.ANOIS, IN = S.INFORM, AL = S.ALPHA;
  const G = S.GH_IPFG;
  G.IPFG = IPFLAG;
  const mspec_temp = K0.MSPEC;
  if (K0.MSPEC === 121 && D.GCDKM > 10000.) G.IPFG = 200;
  if (K0.MSPEC === 121 && D.GCDKM > 10000.) K0.MSPEC = 0;
  let PLUF = 0;
  if (G.IPFG > 200) {
    frqcom(C, F.FREA, 0);
    PLUF = S.ION.LUFP;
    PLUF = .01 * PLUF;
  }
  selmod(C);
  anois1(C);
  // local temporaries (13,2)
  const T2 = () => [new Float64Array(14), new Float64Array(14), new Float64Array(14)];
  const xdbu = T2(), xreliab = T2(), xsndb = T2(), xsnpr = T2(), xsnrlw = T2(), xsnrup = T2();
  const xsprob = T2(), yANGLE = T2(), yCPROB = T2(), yDBLOS = T2(), yDBLOSL = T2(), yDBLOSU = T2();
  const yDELAY = T2(), xprobmp = T2(), yDBW = T2(), yVHIGH = T2(), yrgain = T2(), ytgain = T2();
  const iNHP = [null, new Int32Array(14), new Int32Array(14)];
  const ymode = [null, Array(14).fill('  '), Array(14).fill('  ')];
  const zdu = new Float64Array(14), zdl = new Float64Array(14), zangler = new Float64Array(14);
  const INMODE = new Int32Array(14);
  const zmoder = Array(14).fill('  ');
  let K = 0;

  for (;;) {                          // label 83 (re-entered for the long-path pass)
    let XMDL;
    let skipTo87 = false;
    if (G.IPFG === 100 || G.IPFG === 300) {
      K0.JLONG = -1;
      XMDL = 'S';
      K = F.JMODE;
    } else {
      K0.JLONG = 1;
      XMDL = 'L';
      K = 1;
      F.ITXRCP[1] = 1;
      if (K0.MSPEC === 121 && F.JMODE === K) skipTo87 = 'to85';
    }
    // labels 84/85 loop
    let lab = skipTo87 === 'to85' ? 85 : 84;
    while (lab !== 87) {
      if (lab === 84) {
        lecden(C, K);
        genion(C, K);
        fobby(C, K);
        alosfv(C, K);
        if (G.IPFG === 100 || K > 1) { lab = 87; break; }
        lab = 85;
      }
      if (lab === 85) {
        K = R.KFX;
        F.ITXRCP[2] = R.KFX;
        if (K0.MSPEC === 121 && F.JMODE === K) { lab = 87; break; }
        if (R.KFX === 1) { F.ITXRCP[2] = 2; lab = 87; break; }
        lab = 84;
      }
    }
    // label 87
    setlng(C);
    sigdis(C);
    let IHMIN = U.NHOPMF[1];
    if (U.NHOPMF[2] > 0 && U.NHOPMF[2] < IHMIN) IHMIN = U.NHOPMF[2];
    if (U.NHOPMF[3] < IHMIN) IHMIN = U.NHOPMF[3];
    let IHMX = U.NHOPMF[1];
    if (U.NHOPMF[2] > 0 && U.NHOPMF[2] > IHMX) IHMX = U.NHOPMF[2];
    if (U.NHOPMF[3] > IHMX) IHMX = U.NHOPMF[3];
    O.NHP[13] = -1;
    O.MDL[13] = XMDL;
    for (let IFX = 1; IFX <= 12; IFX++) O.MDL[IFX] = ' ';
    let lufFound = 0;
    for (let IFX = 1; IFX <= 12; IFX++) {
      G.IPFG = IPFLAG;
      if (G.IPFG < 300) {
        O.NHP[IFX] = -1;
        O.SPROB[IFX] = .000;
        O.PROBMP[IFX] = .000;
        if (F.FREL[IFX] <= 0.) continue;
        F.FREQ = F.FREL[IFX];
      } else {
        F.FREQ = F.FREA[IFX];
        O.RELIAB[IFX] = 0.0;
      }
      allmodes(C, 0, F.FREQ);
      genois(C);
      if (G.IPFG === 100 || G.IPFG === 300) {
        if (IN.IHSHR > 0 || (IN.INFO & 8) > 0) {
          if (IFX === 1) C.w99('(A1,/,10x,23hVCLS VERSION Short Path)');
          // (sic) one item too many: IMON(MONTH) meets F4.0 -> runtime error
          C.w99("(/,1X,A10,A7,1X,A3,6H  SSN ,F4.0,F6.0,5H UT  ,F7.0,5H KM  ,F8.3,4H MHZ)",
            ITF, AL.ITRAN[1], AL.ITRAN[2], AL.IMON[S.SSP.MONTH], D.SSN, S.TIME.GMT, D.GCDKM, F.FREQ);
          mufsLine(C, U);
        }
        findf(C, K);
        let IHSRT, IHSTP;
        if (X.DMAXKM[K] <= 0) {
          if (G.IPFG === 300) continue;
          IHSRT = IHMIN;
          IHSTP = IHMIN;
        } else {
          IHSRT = ftrunc(D.GCDKM / X.DMAXKM[K] + 1.);
          C.luffyIHMAX = ftrunc(D.GCDKM / X.DSKPKM[K]);
          if (IHSRT < IHMIN) IHSRT = IHMIN;
          if (C.luffyIHMAX < IHSRT) C.luffyIHMAX = IHSRT;
          IHSTP = fmin(C.luffyIHMAX, IHSRT + 2);
          if (IHSRT > IHMIN) IHSRT = fmax(IHMIN, IHSTP - 2);
        }
        if ((IN.INFO & 1) > 0) {
          // IHMAX is only set on the DMAXKM > 0 branch: otherwise stale
          C.w99('(A,4I3,3F8.2)', '  IHMIN,IHMAX,IHSRT,IHSTP,DMAX,DSKP,DKM', IHMIN, C.luffyIHMAX ?? 0, IHSRT, IHSTP,
            X.DMAXKM[K], X.DSKPKM[K], D.GCDKM);
        }
        for (let IHOP = IHSRT; IHOP <= IHSTP; IHOP++) {
          const HOP = IHOP;
          S.MODES.GHOP = D.GCD / HOP;
          fdist(C, IHOP, K);
          inmuf(C, IHOP);
          allmodes(C, G.IPFG, HOP);
          if (IN.IHSHR > 0) C.w99('(1x,66(1h-))');
        }
        esmod(C);
        esreg(C);
        if ((IN.INFO & 8) > 0) C.w99('(1x,66(1h-))');
        allmodes(C, 2, 999.);
      } else {
        if (IN.IHLNG > 0) {
          if (IFX === 1) C.w99('(A1,/,10x,22hVCLS VERSION LONG Path)', ITF);
          C.w99("(/,1X,A10,A7,1X,A3,6H  SSN ,F4.0,F6.0,5H UT  ,F7.0,5H KM  ,F8.3,4H MHZ)",
            AL.ITRAN[1], AL.ITRAN[2], AL.IMON[S.SSP.MONTH], D.SSN, S.TIME.GMT, D.GCDKM, F.FREQ);
          mufsLine(C, U);
        }
        findf(C, F.ITXRCP[1]);
        findf(C, F.ITXRCP[2]);
        gmloss(C);
        seltxr(C);
        lngpat(C);
        if (IN.IHLNG > 0) C.w99('(1x,66(1h-))');
      }
      genois(C);
      relbil(C, IFX, F.FREQ);
      if (G.IPFG < 300) {
        if (S.OUTPRT.LINBOT[14] > 0) serprb(C, IFX);
        if (G.IPFG === 100) mpath(C, IFX);
        else {
          const IS = AM.NMODE[2];               // /allMODE/, not /ZON/
          AL.MODER[IFX] = S.OUTLAB.LAYTYP[IS];
          O.ANGLER[IFX] = AM.B[2];
        }
        outall(C, IFX);
      } else if (O.RELIAB[IFX] >= PLUF) { lufFound = IFX; break; }
      if (K0.MSPEC === 121) {
        const idx = ftrunc((IPFLAG + 1) / 100);
        yANGLE[idx][IFX] = O.ANGLE[IFX];
        yCPROB[idx][IFX] = O.CPROB[IFX];
        yDBLOS[idx][IFX] = O.DBLOS[IFX];
        yDBLOSL[idx][IFX] = O.DBLOSL[IFX];
        yDBLOSU[idx][IFX] = O.DBLOSU[IFX];
        yDELAY[idx][IFX] = O.DELAY[IFX];
        yDBW[idx][IFX] = O.DBW[IFX];
        iNHP[idx][IFX] = O.NHP[IFX];
        yVHIGH[idx][IFX] = O.VHIGH[IFX];
        ymode[idx][IFX] = AL.MODE[IFX];
        xdbu[idx][IFX] = O.DBU[IFX];
        xreliab[idx][IFX] = O.RELIAB[IFX];
        xsndb[idx][IFX] = O.SNDB[IFX];
        xsnpr[idx][IFX] = O.SNPR[IFX];
        xsnrlw[idx][IFX] = O.SNRLW[IFX];
        xsnrup[idx][IFX] = O.SNRUP[IFX];
        xsprob[idx][IFX] = O.SPROB[IFX];
        xprobmp[idx][IFX] = O.PROBMP[IFX];
        ytgain[idx][IFX] = AM.TGAIN[1];
        yrgain[idx][IFX] = AM.RGAIN[1];
        if (IPFLAG === 200) {
          zdu[IFX] = A.DU;
          zdl[IFX] = A.DL;
          INMODE[IFX] = AM.NMODE[1];
          zangler[IFX] = O.ANGLER[IFX];
          zmoder[IFX] = AL.MODER[IFX];
        }
      }
    }
    // label 265: end of frequency loop
    if (lufFound) {
      // label 165
      const IF = lufFound;
      if (IF === 1) U.XLUF[S.TIME.IT] = F.FREQ;
      else {
        const FLOW = F.FREA[IF - 1], FHIGH = F.FREA[IF];
        const RLOW = O.RELIAB[IF - 1], RHIGH = O.RELIAB[IF];
        U.XLUF[S.TIME.IT] = FLOW + (FHIGH - FLOW) * (PLUF - RLOW) / (RHIGH - RLOW);
      }
      F.FREA[13] = U.XLUF[S.TIME.IT];
      break;
    }
    if (S.ION.METHOD === 25) break;
    if (G.IPFG >= 300) {
      // label 300: no LUF found
      let IG = 1;
      S.TON.REL = O.RELIAB[1];
      for (let IF = 2; IF <= 12; IF++) if (O.RELIAB[IF] > S.TON.REL) IG = IF;
      U.XLUF[S.TIME.IT] = -F.FREA[IG];
      F.FREA[13] = F.FREA[IG];
      break;
    }
    if (K0.MSPEC !== 121) break;
    if (D.GCDKM < 7000.) break;
    if (D.GCDKM > 10000.) break;
    if (IPFLAG === 100) {
      IPFLAG = 200;
      G.IPFG = 200;
      continue;                               // GO TO 83
    }
    // Long/short path smoothing (VOA memo 15 Jan 1991)
    O.MDL[13] = 'M';
    for (let IF = 1; IF <= 12; IF++) {
      O.MDL[IF] = ' ';
      const freq = F.FREL[IF];
      F.FREQ = freq;
      if (freq <= 0.) continue;
      const SLpld = yDBW[2][IF] - Math.abs(yDBLOSL[2][IF]);
      const SSpld = yDBW[1][IF] - Math.abs(yDBLOSL[1][IF]);
      const Delpow = SLpld - SSpld;
      let idx;
      if (Delpow < 0.) {
        idx = 1;
        O.MDL[IF] = 'S';
        AL.MODER[IF] = ymode[1][IF];
        O.ANGLER[IF] = yANGLE[1][IF];
        AM.TGAIN[IF] = ytgain[1][IF];
        AM.RGAIN[IF] = yrgain[1][IF];
        S.CGAINS.GAINT[IF] = AM.TGAIN[IF];
        S.CGAINS.GAINR[IF] = AM.RGAIN[IF];
        S.SNCOM.SNXX[IF] = D.RSN - xsnpr[1][IF];
      } else {
        idx = 2;
        O.MDL[IF] = 'L';
        AL.MODER[IF] = zmoder[IF];
        O.ANGLER[IF] = zangler[IF];
        A.DU = zdu[IF];
        A.DL = zdl[IF];
        AM.B[1] = yANGLE[2][IF];
        AM.TLLOW[1] = yDBLOSL[2][IF];
        AM.TLHGH[1] = yDBLOSU[2][IF];
        AM.TIMED[1] = yDELAY[2][IF];
        AM.HN[1] = iNHP[2][IF];
        AM.HP[1] = yVHIGH[2][IF];
        AM.PROB[1] = yCPROB[2][IF];
        AM.NMODE[1] = INMODE[IF];
        AM.TGAIN[1] = ytgain[2][IF];
        AM.RGAIN[1] = yrgain[2][IF];
        AM.EFF[1] = O.RNEFF[IF];
      }
      AL.MODE[IF] = ymode[idx][IF];
      O.ANGLE[IF] = yANGLE[idx][IF];
      O.CPROB[IF] = yCPROB[idx][IF];
      O.DBLOS[IF] = yDBLOS[idx][IF];
      O.DBLOSL[IF] = yDBLOSL[idx][IF];
      O.DBLOSU[IF] = yDBLOSU[idx][IF];
      O.DELAY[IF] = yDELAY[idx][IF];
      O.DBW[IF] = yDBW[idx][IF];
      O.NHP[IF] = iNHP[idx][IF];
      A.RCNSE = O.XNYNOIS[IF];
      O.VHIGH[IF] = yVHIGH[idx][IF];
      O.DBU[IF] = xdbu[idx][IF];
      O.RELIAB[IF] = xreliab[idx][IF];
      O.SNDB[IF] = xsndb[idx][IF];
      O.SNPR[IF] = xsnpr[idx][IF];
      O.SNRLW[IF] = xsnrlw[idx][IF];
      O.SNRUP[IF] = xsnrup[idx][IF];
      O.SPROB[IF] = xsprob[idx][IF];
      O.PROBMP[IF] = xprobmp[idx][IF];
      if (Delpow >= 0. && D.GCDKM < 10000.) {
        O.MDL[IF] = 'M';
        const disint = (D.GCDKM - 7000.) / 3000.;
        const delx = Delpow > 375. ? libm.pow(10., 37.5) : libm.pow(10., Delpow / 10.);
        const Smooth = SSpld + 10. * libm.log10(disint * (delx - 1.) + 1.);
        AM.SIGPOW[1] = Smooth + AM.TLLOW[1];
        AM.TLOSS[1] = pwrdb(C, freq) - AM.SIGPOW[1];
        AM.SN[1] = AM.SIGPOW[1] - A.RCNSE - AM.EFF[1];
        AM.FLDST[1] = 107.2 + pwrdb(C, freq) + 20. * libm.log10(freq) - AM.TLOSS[1] - AM.RGAIN[1];
        AM.NMMOD = 1;
        genois(C);
        relbil(C, IF, freq);
        if (S.OUTPRT.LINBOT[14] > 0) serprb(C, IF);
        C.luffySmooth = Smooth;
      }
      if ((IN.INFO & 16) > 0) {
        if (IF === 1) C.w99('(A1,/,10x,22hVCLS VERS L/S SMOOTHIN,1hG)', ITF);
        C.w99('(/,1x,66(1h=))');
        // SMOOTH is only set on the smoothed branch: otherwise stale
        C.w99(`(' "LUFFY"  FREQ=',F6.2,'   DIST=',F7.0,'   L/S PA','TH MODEL= "',A1,'"',/,7X,'Short Path SIG L-Decile=',F6.2,5X,'LONG Path SIG L-Decile=',F6.2,/,7X,'Short Path SIG  ','DBW=   ',F6.2,5X,'LONG Path SIG  DBW=    ',F6.2,/,7X,'Sm','oothed SIG L-Decile= ',F6.2,5X,'Smoothed SIGPOW','=     ','  ',F6.2)`,
          F.FREQ, D.GCDKM, O.MDL[IF], SSpld, SLpld, yDBW[1][IF], yDBW[2][IF], C.luffySmooth ?? 0, AM.SIGPOW[1]);
        C.w99('(1x,66(1h-))');
      }
    }
    break;
  }
  K0.MSPEC = mspec_temp;
}
