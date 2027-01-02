// Reliability, service probability, multipath.
// Ports of voacapw/{relbil, serprb, mpath}.for
import { ftrunc, fmax, fmin } from './fortran.js';
import { fnorml, pwrdb } from './noise.js';
import * as libm from './libm.js';

const TME = [0, 0.0, 0.1257, 0.2533, 0.3853, 0.5244, 0.6745, 0.8416, 1.0364, 1.2815, 1.6449];

// ------------------------------------------------------------------ RELBIL
export function relbil(C, IF, freq) {
  const S = C.S, AM = S.ALLMODE, D = S.DON, A = S.ANOIS, O = S.SON;
  const XEPS = 0.05;
  const INUM = AM.NMMOD;
  if (INUM <= 0) return;
  const DU2 = A.DU * A.DU;
  const DL2 = A.DL * A.DL;
  for (let IM = 1; IM <= INUM; IM++) {
    if (AM.HP[IM] <= 70.) { AM.CREL[IM] = 0.001; AM.RELY[IM] = 0.001; continue; }
    const DSLF = AM.TLLOW[IM];
    const DSUF = AM.TLHGH[IM];
    S.SIGD.DSLF = DSLF;
    S.SIGD.DSUF = DSUF;
    D.D10R = Math.sqrt(DU2 + DSLF * DSLF);
    D.D50R = AM.SN[IM];
    D.D90R = Math.sqrt(DL2 + DSUF * DSUF);
    let Z = D.RSN - D.D50R;
    Z = Z <= 0. ? Z / (D.D10R / 1.28) : Z / (D.D90R / 1.28);
    AM.RELY[IM] = 1. - fnorml(Z);
    AM.CREL[IM] = 1000.;
  }
  let IRmax = 1;
  for (let im = 2; im <= INUM; im++) if (AM.RELY[im] > AM.RELY[IRmax]) IRmax = im;
  let IR = IRmax;
  let XREL = AM.RELY[IR], XHN = AM.HN[IR], XSN = AM.SN[IR];
  for (let IM = 1; IM <= INUM; IM++) {
    if (IM === IRmax) continue;
    if (XREL < .00000001) XREL = .00000001;
    const RELtest = Math.abs(AM.RELY[IM] - XREL);
    if (RELtest >= XEPS) continue;
    let better = false;
    if (Math.abs(XHN - AM.HN[IM]) <= XEPS) { if (XSN < AM.SN[IM]) better = true; }
    else if (XHN > AM.HN[IM]) better = true;
    if (better) { IR = IM; XHN = AM.HN[IM]; XSN = AM.SN[IM]; XREL = AM.RELY[IM]; }
  }
  AM.NREL = IR;
  const IS = AM.NMODE[IR];
  if (INUM === 1) {
    O.RELIAB[IF] = AM.RELY[IR];
    O.DBLOSL[IF] = AM.TLLOW[IR];
    O.DBLOSU[IF] = AM.TLHGH[IR];
    O.DBU[IF] = AM.FLDST[IR];
    O.SNDB[IF] = AM.SN[IR];
    O.DBW[IF] = AM.SIGPOW[IR];
  } else {
    let XDSLW = 0.0, XSIGS = 0.0, XDSUP = 0.0, XFLD = 0.;
    let DXSIGS = -1000., DXFLD = -1000., DXDSLW = -1000., DXDSUP = -1000.;
    for (let IV = 1; IV <= INUM; IV++) {
      DXSIGS = fmax(DXSIGS, AM.SIGPOW[IV]);
      DXFLD = fmax(DXFLD, AM.FLDST[IV]);
      DXDSLW = fmax(DXDSLW, AM.SIGPOW[IV] - AM.TLLOW[IV]);
      DXDSUP = fmax(DXDSUP, AM.SIGPOW[IV] + AM.TLHGH[IV]);
    }
    for (let IM = 1; IM <= INUM; IM++) {
      let ZEXP = .1 * (AM.SIGPOW[IM] - AM.TLLOW[IM] - DXDSLW);
      if (ZEXP > -10.) XDSLW = XDSLW + libm.pow(10., ZEXP);
      ZEXP = .1 * (AM.SIGPOW[IM] - DXSIGS);
      if (ZEXP > -10.) XSIGS = XSIGS + libm.pow(10., ZEXP);
      ZEXP = .1 * (AM.SIGPOW[IM] + AM.TLHGH[IM] - DXDSUP);
      if (ZEXP > -10.) XDSUP = XDSUP + libm.pow(10., ZEXP);
      ZEXP = .1 * (AM.FLDST[IM] - DXFLD);
      if (ZEXP > -10.) XFLD = XFLD + libm.pow(10., ZEXP);
    }
    let SIGMED = -500.;
    if (XSIGS > 0.) SIGMED = DXSIGS + 10. * libm.log10(XSIGS);
    O.DBLOSL[IF] = XDSLW > 0. ? Math.abs(SIGMED - 10. * libm.log10(XDSLW) - DXDSLW) : 0.;
    if (O.DBLOSL[IF] < .2) O.DBLOSL[IF] = .2;
    if (O.DBLOSL[IF] > 30.) O.DBLOSL[IF] = 30.;
    O.DBLOSU[IF] = XDSUP > 0. ? Math.abs(DXDSUP + 10. * libm.log10(XDSUP) - SIGMED) : 0.;
    if (O.DBLOSU[IF] < .2) O.DBLOSU[IF] = .2;
    if (O.DBLOSU[IF] > 30.) O.DBLOSU[IF] = 30.;
    O.DBW[IF] = SIGMED;
    const DELSIG = SIGMED - AM.SIGPOW[IR];
    O.DBU[IF] = XFLD > 0. ? DXFLD + 10. * libm.log10(XFLD) : -500.;
    O.SNDB[IF] = AM.SN[IR] + DELSIG;
    D.D10R = Math.sqrt(DU2 + O.DBLOSL[IF] * O.DBLOSL[IF]);
    D.D50R = O.SNDB[IF];
    D.D90R = Math.sqrt(DL2 + O.DBLOSU[IF] * O.DBLOSU[IF]);
    if (D.D10R < .2) D.D10R = .2;
    if (D.D90R > 30.) D.D90R = 30.;
    let Z = D.RSN - D.D50R;
    Z = Z <= 0. ? Z / (D.D10R / 1.28) : Z / (D.D90R / 1.28);
    O.RELIAB[IF] = 1. - fnorml(Z);
  }
  S.CGAINS.GAINT[IF] = AM.TGAIN[IR];
  S.CGAINS.GAINR[IF] = AM.RGAIN[IR];
  O.SNRLW[IF] = D.D10R;
  O.SNRUP[IF] = D.D90R;
  O.ANGLE[IF] = AM.B[IR];
  O.VHIGH[IF] = AM.HP[IR];
  O.DELAY[IF] = AM.TIMED[IR];
  O.DBLOS[IF] = AM.TLOSS[IR];
  O.DBLOS[IF] = pwrdb(C, freq) - O.DBW[IF];
  O.CPROB[IF] = AM.PROB[IR];
  S.ALPHA.MODE[IF] = S.OUTLAB.LAYTYP[IS];
  O.NHP[IF] = AM.HN[IR];
  O.XNYNOIS[IF] = A.RCNSE;
  S.DUDL_NOIS.DU_NOIS[IF] = A.DU;
  S.DUDL_NOIS.DL_NOIS[IF] = A.DL;
  O.RNEFF[IF] = AM.EFF[IR];
  const LUFP = S.ION.LUFP;
  let ITM = ftrunc(Math.abs(LUFP - 50) / 5) + 1;
  ITM = fmin(ITM, 10);
  const TMX = TME[ITM] / TME[9];
  if (LUFP < 50) O.SNPR[IF] = -(D.D50R + TMX * D.D90R) + D.RSN;
  else O.SNPR[IF] = -(D.D50R - TMX * D.D10R) + D.RSN;
  S.SNCOM.SNXX[IF] = D.RSN - O.SNPR[IF];
  if ((S.INFORM.INFO & 1) > 0) C.w99('(29X,A,I4,A2)', 'MOST RELIABLE MODE', O.NHP[IF], S.ALPHA.MODE[IF]);
}

// ------------------------------------------------------------------ SERPRB
export function serprb(C, IF) {
  const S = C.S, AM = S.ALLMODE, D = S.DON, A = S.ANOIS, T = S.TON, O = S.SON;
  const DR = 2., DCL = S.CON.DCL;
  T.SPR = 0.0;
  const LUFP = S.ION.LUFP;
  let ITM = ftrunc(Math.abs(LUFP - 50) / 5) + 1;
  ITM = fmin(ITM, 10);
  const TMX = TME[ITM];
  const d10sa = new Float64Array(21), d50sa = new Float64Array(21);
  for (let IM = 1; IM <= AM.NMMOD; IM++) {
    if (AM.HP[IM] <= 70.) { AM.SPRO[IM] = .001; d10sa[IM] = 0.; d50sa[IM] = 0.; continue; }
    let DN, DS, XLH, DSO, DNO;
    if (LUFP >= 50) {
      DN = TMX * A.DU / DCL; DS = TMX * AM.TLLOW[IM] / DCL; XLH = -1.;
      DSO = TMX * T.SUS; DNO = TMX * A.SXGU / DCL;
    } else {
      DN = TMX * A.DL / DCL; DS = TMX * AM.TLHGH[IM] / DCL; XLH = 1.;
      DSO = TMX * T.SLS; DNO = TMX * A.SXGL / DCL;
    }
    d50sa[IM] = Math.sqrt(DN * DN + DS * DS);
    d10sa[IM] = d50sa[IM] + Math.sqrt(A.SIGM * A.SIGM + T.ADS * T.ADS + DNO * DNO + DSO * DSO + DR * DR);
    d50sa[IM] = AM.SN[IM] + XLH * d50sa[IM];
    const Z = (D.RSN - d50sa[IM]) / d10sa[IM];
    AM.SPRO[IM] = 1. - fnorml(Z);
  }
  let imax = 1;
  for (let I = 1; I <= AM.NMMOD; I++) if (AM.SPRO[I] > AM.SPRO[imax]) imax = I;
  if (AM.NMMOD < 1) C.ub.add('SERPRB with NMMOD=0 reads uninitialised d10sa/d50sa (stack garbage)');
  O.SPROB[IF] = AM.SPRO[imax];
  D.D10S = d10sa[imax];
  D.D50S = d50sa[imax];
  D.D90S = D.D10S;
}

// ------------------------------------------------------------------ MPATH
export function mpath(C, IF) {
  const S = C.S, AM = S.ALLMODE, D = S.DON, O = S.SON;
  O.PROBMP[IF] = 0.001;
  if (D.DMP <= 0. || D.PMP <= 0.) return;
  if (S.ION.METHOD === 20 && S.CONTRL.MSPEC === 121 && D.GCDKM > 7000.) return;
  const sig_power = AM.SIGPOW[AM.NREL];
  const sig_power_limit = sig_power - D.PMP;
  const TTIM = AM.TIMED[AM.NREL];
  for (let IM = 1; IM <= AM.NMMOD; IM++) {
    if (IM === AM.NREL) continue;
    if (AM.HP[IM] <= 0.) continue;
    if (Math.abs(AM.TIMED[IM] - TTIM) <= D.DMP) continue;
    if (AM.SIGPOW[IM] < sig_power_limit) continue;
    O.PROBMP[IF] = fmax(O.PROBMP[IF], AM.RELY[IM]);
  }
}
