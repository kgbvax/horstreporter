// Distance and time plots: HFMUFS2 (voacapw/hfmufs2.for), DISTXY, DAZEL,
// OUTBOD3/OUTBOD4.  voacapl runs these when the output file is named
// voacapd.out (51 points from the receiver back to the transmitter) or
// voacapt.out (time).  Besides the normal printed output they write an index
// file (unit 48, voacapd.idx / voacapt.idx) and a direct-access binary file of
// fixed-size records (unit 49, voacapd.dst / voacapt.dst).
import { fmt, ftrunc, sign, fmax } from './fortran.js';
import * as I from './ionos.js';
import * as MU from './muf.js';
import * as LF from './luffy.js';
import * as libm from './libm.js';

// ------------------------------------------------------------------ DAZEL
// DAZEL(MODE) on COMMON /AZEL/ (voacapw/dazel.for).  Mode 1 shares the
// elevation code with mode 0, so its ARG floor is 0, not DAZEL1's 0.0001.
export function dazel(C, MODE) {
  const Z = C.S.AZEL;
  const PI = 3.141592653589793238462643, RERTH = 6370.0, DTOR = 0.01745329252, RTOD = 57.29577951;
  let D, GC, DELHT, THTS, RHTS;
  if (MODE !== 1) {
    let TLATS = Z.ZTLAT, RLATS = Z.ZRLAT;
    const TLONS = Z.ZTLON, RLONS = Z.ZRLON;
    THTS = Z.ZTHT * 1.0E-3;
    RHTS = Z.ZRHT * 1.0E-3;
    if (TLATS <= -90.0) TLATS = -89.9;
    if (TLATS >= 90.0) TLATS = 89.9;
    if (RLATS <= -90.0) RLATS = -89.9;
    if (RLATS >= 90.0) RLATS = 89.9;
    const DELAT = RLATS - TLATS;
    const ADLAT = Math.abs(DELAT);
    let DELON = RLONS - TLONS;
    if (DELON - (-180.0) < 0) { do DELON = DELON + 360.0; while (DELON - (-180.0) < 0); }
    else { while (DELON - 180.0 > 0) DELON = DELON - 360.0; }
    const ADLON = Math.abs(DELON);
    DELHT = RHTS - THTS;
    if (ADLON - 1.0E-5 <= 0) {
      if (ADLAT - 1.0E-5 <= 0) {
        Z.ZTAZ = 0.0; Z.ZRAZ = 0.0;
        if (DELHT < 0) { Z.ZTELV = -90.0; Z.ZRELV = 90.0; Z.ZD = -DELHT; }
        else if (DELHT === 0) { Z.ZTELV = 0.0; Z.ZRELV = 0.0; Z.ZD = 0.0; }
        else { Z.ZTELV = 90.0; Z.ZRELV = -90.0; Z.ZD = DELHT; }
        Z.ZDGC = 0.0;
        return;
      }
      if (DELAT - 0.0 <= 0) { Z.ZTAZ = 180.0; Z.ZRAZ = 0.0; } else { Z.ZTAZ = 0.0; Z.ZRAZ = 180.0; }
      GC = ADLAT * DTOR;
      const SGC = libm.sin(0.5 * GC);
      D = Math.sqrt(DELHT * DELHT + 4.0 * (RERTH + THTS) * (RERTH + RHTS) * SGC * SGC);
      Z.ZD = D;
    } else {
      let WLAT, ELAT;
      if (DELON - 0.0 <= 0) { WLAT = RLATS * DTOR; ELAT = TLATS * DTOR; }
      else { WLAT = TLATS * DTOR; ELAT = RLATS * DTOR; }
      let SDLAT = libm.sin(0.5 * ADLAT * DTOR);
      const SDLON = libm.sin(0.5 * ADLON * DTOR);
      const SADLN = libm.sin(ADLON * DTOR);
      const CWLAT = libm.cos(WLAT), CELAT = libm.cos(ELAT);
      const P = 2.0 * (SDLAT * SDLAT + SDLON * SDLON * CWLAT * CELAT);
      const SGC = Math.sqrt(P * (2.0 - P));
      SDLAT = libm.sin(ELAT - WLAT);
      const CWAZ = (2.0 * CELAT * libm.sin(WLAT) * SDLON * SDLON + SDLAT) / SGC;
      const SWAZ = SADLN * CELAT / SGC;
      const WAZ = libm.atan2(SWAZ, CWAZ) * RTOD;
      const CEAZ = (2.0 * CWLAT * libm.sin(ELAT) * SDLON * SDLON - SDLAT) / SGC;
      const SEAZ = SADLN * CWLAT / SGC;
      let EAZ = libm.atan2(SEAZ, CEAZ) * RTOD;
      EAZ = 360.0 - EAZ;
      if (DELON <= 0.0) { Z.ZTAZ = EAZ; Z.ZRAZ = WAZ; } else { Z.ZTAZ = WAZ; Z.ZRAZ = EAZ; }
      D = Math.sqrt(DELHT * DELHT + 2.0 * (RERTH + THTS) * (RERTH + RHTS) * P);
      Z.ZD = D;
      const CGC = 1.0 - P;
      GC = libm.atan2(SGC, CGC);
    }
    Z.ZDGC = GC * RERTH;                                   // label 140
  } else {
    const TLATR = Z.ZTLAT * DTOR, TAZR = Z.ZTAZ * DTOR;
    GC = Z.ZDGC / RERTH;
    const COLAT = PI / 2.0 - TLATR;
    const COSCO = libm.cos(COLAT), SINCO = libm.sin(COLAT);
    const COSGC = libm.cos(GC), SINGC = libm.sin(GC);
    const COSB = COSCO * COSGC + SINCO * SINGC * libm.cos(TAZR);
    let ARG = fmax(0.0, (1.0 - COSB * COSB));
    const B = libm.atan2(Math.sqrt(ARG), COSB);
    const ARC = (COSGC - COSCO * COSB) / (SINCO * libm.sin(B));
    ARG = fmax(0.0, (1.0 - ARC * ARC));
    const RDLON = libm.atan2(Math.sqrt(ARG), ARC);
    Z.ZRLAT = (PI / 2.0 - Math.abs(B)) * RTOD;
    const DRLAT = Z.ZRLAT;
    Z.ZRLAT = sign(DRLAT, COSB);
    Z.ZRLON = Z.ZTLON + (Math.abs(RDLON) * RTOD);
    if (Z.ZTAZ > 180) Z.ZRLON = Z.ZTLON - (Math.abs(RDLON) * RTOD);
    THTS = Z.ZTHT * 1.0E-3;
    RHTS = Z.ZRHT * 1.0E-3;
    DELHT = RHTS - THTS;
    const SGC = libm.sin(0.5 * GC);
    D = Math.sqrt(DELHT * DELHT + 4.0 * (RERTH + THTS) * (RERTH + RHTS) * SGC * SGC);
  }
  // label 142: elevation and take-off angles (shared by both modes)
  let AHT, BHT;
  if (DELHT >= 0) { AHT = RHTS; BHT = THTS; } else { AHT = THTS; BHT = RHTS; }
  let SAELV = 0.5 * (D * D + Math.abs(DELHT) * (RERTH + AHT + RERTH + BHT)) / (D * (RERTH + AHT));
  let ARG = fmax(0.0, (1.0 - SAELV * SAELV));
  let AELV = libm.atan2(SAELV, Math.sqrt(ARG));
  const BELV = (AELV - GC) * RTOD;
  AELV = -AELV * RTOD;
  const R4THD = RERTH * 4.0 / 3.0;
  GC = 0.75 * GC;
  const SGC = libm.sin(0.5 * GC);
  const P = 2.0 * SGC * SGC;
  const AALT = R4THD + AHT, BALT = R4THD + BHT;
  const DA = Math.sqrt(DELHT * DELHT + 2.0 * AALT * BALT * P);
  SAELV = 0.5 * (DA * DA + Math.abs(DELHT) * (AALT + BALT)) / (DA * AALT);
  ARG = fmax(0.0, (1.0 - SAELV * SAELV));
  let ATAKOF = libm.atan(SAELV / Math.sqrt(ARG));
  const BTAKOF = (ATAKOF - GC) * RTOD;
  ATAKOF = -ATAKOF * RTOD;
  if (DELHT - 0.0 < 0) { Z.ZTELV = AELV; Z.ZRELV = BELV; Z.ZTAKOF = ATAKOF; Z.ZRAKOF = BTAKOF; }
  else { Z.ZTELV = BELV; Z.ZRELV = AELV; Z.ZTAKOF = BTAKOF; Z.ZRAKOF = ATAKOF; }
}

// DISTXY: receiver position for distance point idistance of ndistance
function distxy(C, idistance, ndistance, tlat, tlon, rlat_dist, rlon_dist) {
  const Z = C.S.AZEL, R2D = C.S.CON.R2D;
  Z.ZTLAT = tlat * R2D;
  Z.ZTLON = tlon * R2D;
  Z.ZRLAT = rlat_dist * R2D;
  Z.ZRLON = rlon_dist * R2D;
  let rlatd, rlongd;
  if (idistance === 1) { rlatd = Z.ZRLAT; rlongd = Z.ZRLON; }
  else if (idistance === ndistance) { rlatd = Z.ZTLAT; rlongd = Z.ZTLON; }
  else {
    dazel(C, 0);
    Z.ZDGC = Z.ZDGC * (ndistance - idistance) / (ndistance - 1);
    dazel(C, 1);
    rlatd = Z.ZRLAT;
    rlongd = Z.ZRLON;
  }
  if (rlongd < 0.) rlongd = rlongd + 360.;
  if (rlongd > 360.) rlongd = rlongd - 360.;
  return [rlatd, rlongd];
}

// ------------------------------------------------------------------ HFMUFS2
// P = C.plot = { ndistance, ntime, idistance, ihr, nfreqs, idx: [], dst: [] }
export function hfmufs2(C, R, decred, listin, setvars, end) {
  const S = C.S, K = S.CONTRL, M = S.METSET, F = S.FRQ, ION = S.ION, D = S.DON, P = C.plot;
  const idx = (spec, ...items) => P.idx.push(...fmt(spec, ...items));
  S.FILES.LUI = S.FILES.LU5;
  S.FILES.LUO = S.FILES.LU6;
  setvars(S);
  listin(C);
  if (M.ITRUN <= 0) return end(C);
  for (let i = 1; i <= 12; i++) S.CDAILY.IDAILY[i] = 0;
  for (;;) {
    decred(C);
    if (M.ITRUN <= 0) return end(C);
    S.SSP.MONTH = K.MONTHS[1];
    D.SSN = K.SUNSP[1];
    I.redmap(C, D.SSN, S.SSP.MONTH);
    S.CDAY.IDAY = S.CDAILY.IDAILY[1];
    if (S.CDAY.IDAY !== 0) I.redaily(C, D.SSN, S.SSP.MONTH, S.CDAY.IDAY);
    I.geom(C);
    // (sic) counts into /cnfreqs/ NFREQS; /TON/ NF, which LUFFY reads, is left as it was
    let nfreqs;
    for (nfreqs = 1; nfreqs <= 11; nfreqs++) if (F.FREL[nfreqs] === 0.) break;
    nfreqs = nfreqs - 1;
    P.nfreqs = nfreqs;
    S.CNFREQS.NFREQS = nfreqs;
    let meth = ION.METHOD;
    if (K.MSPEC === 121) meth = 30;
    const fr = [];
    for (let i = 1; i <= nfreqs; i++) fr.push(F.FREL[i]);
    if (P.ndistance !== 1) {
      idx("(i5,' distances')", P.ndistance);
      idx('(i2,11f7.3)', nfreqs, ...fr);
      const hrs = [];
      for (let i = 1; i <= S.CHOURS.NHOURS; i++) hrs.push(S.CHOURS.IHOURS[i]);
      idx('(25i3)', S.CHOURS.NHOURS, ...hrs);
      idx(HEAD);
    }
    if (P.ntime !== 0) {
      idx('(i2,11f7.3)', nfreqs, ...fr);
      idx(HEAD);
    }
    const rlat_dist = D.RLAT, rlon_dist = D.RLONG;
    const D2R = S.CON.D2R;
    for (let ihr = 1; ihr <= S.CHOURS.NHOURS; ihr++) {
      P.ihr = ihr;
      const JT = S.CHOURS.IHOURS[ihr];
      for (let idistance = 1; idistance <= P.ndistance; idistance++) {
        P.idistance = idistance;
        if (idistance === 1) {
          D.RLATD = rlat_dist / D2R;
          D.RLONGD = rlon_dist / D2R;
        } else {
          [D.RLATD, D.RLONGD] = distxy(C, idistance, P.ndistance, D.TLAT, D.TLONG, rlat_dist, rlon_dist);
          let tlongdx = D.TLONGD;
          if (tlongdx < 0.) tlongdx = tlongdx + 360.;
          if (Math.abs(D.RLATD - D.TLATD) < .02 && Math.abs(D.RLONGD - tlongdx) <= .02) {
            D.RLONGD = tlongdx + .02;
            if (D.RLONGD >= 360.) D.RLONGD = D.RLONGD - 360.;
          }
          D.RLONG = D.RLONGD * D2R;
          D.RLAT = D.RLATD * D2R;
          if (Math.abs(D.RLATD) > 89.9) D.RLONG = 0.;
        }
        if (P.ndistance !== 1 || ihr === 1) {
          I.geom(C);
          I.sang(C);
          I.setout(C);
        }
        const IFREQ = F.FREL[14];
        S.TIME.JTX = ihr;
        I.geotim(C, JT);
        I.virtim(C);
        I.timvar(C);
        I.f2var(C);
        I.esind(C);
        I.ionset(C);
        MU.curmuf(C);
        if (IFREQ <= 0) LF.frqcom(C, F.FREL, IFREQ);
        else F.FREL[12] = S.MUFS.ALLMUF[S.TIME.IT];
        let IPFG;
        if (ION.METHOD === 22 || ION.METHOD === 25 || K.MSPEC === 125) IPFG = 100;
        else if (ION.METHOD === 21) IPFG = K.MSPEC === 121 ? 100 : 200;
        else {
          IPFG = 100;
          if (K.MSPEC !== 121 && D.GCDKM >= S.LPATH.GCDLNG) IPFG = 200;
        }
        if (meth === 30 && D.GCDKM >= S.LPATH.GCDLNG) IPFG = 200;
        if (D.GCDKM >= S.LPATH.GCDLNG) IPFG = 200;
        if (meth === 21) IPFG = 200;
        if (meth === 22) IPFG = 100;
        LF.luffy(C, IPFG);
        LF.setluf(C);
        R.outlin(C);
      }
    }
    ION.METHOD = meth;
  }
}
const HEAD = "(' 24 MODE  MUF   FOT   ANGLE DELAY VHITE MUFdayLOSS  ','DBU   SDBW  NDBW  SNR   RPWRG REL   MPROB SPRB  ','SIGLW SIGUP SNRLW SNRUP TGAIN RGAIN SNRxx DBM   ')";

// ------------------------------------------------------------------ OUTBOD3 / OUTBOD4
function vals21(S, f) {
  const O = S.SON;
  return [O.ANGLE[f], O.DELAY[f], O.VHIGH[f], O.CPROB[f], O.DBLOS[f], O.DBU[f], O.DBW[f],
    O.XNYNOIS[f] + O.RNEFF[f], O.SNDB[f], O.SNPR[f], O.RELIAB[f], O.PROBMP[f], O.SPROB[f],
    O.DBLOSL[f], O.DBLOSU[f], O.SNRLW[f], O.SNRUP[f], S.CGAINS.GAINT[f], S.CGAINS.GAINR[f],
    S.SNCOM.SNXX[f], O.DBW[f] + 30.];
}
function xmode(S, f) {
  if (S.CONTRL.JLONG < 0) return fmt('(i2,a2)', Math.abs(S.SON.NHP[f]), S.ALPHA.MODE[f])[0];
  return fmt('(a2,a2)', S.ALPHA.MODE[f], S.ALPHA.MODER[f])[0];
}
export function outbod3(C) {
  const S = C.S, P = C.plot;
  if (P.idistance * P.ihr === 1) C.write("('**********')");
  for (let ifreq = 1; ifreq <= P.nfreqs; ifreq++) {
    const irec = ((P.ihr - 1) * P.ndistance + P.idistance - 1) * P.nfreqs + ifreq;
    const R2D = S.CON.R2D, IT = S.TIME.IT;
    P.dst[irec] = { mode: xmode(S, ifreq),
      nums: [S.DON.GCDKM, S.DON.RLAT * R2D, S.DON.RLONG * R2D], nums2: [S.MUFS.ALLMUF[IT], S.MUFS.FOT[IT], ...vals21(S, ifreq)] };
  }
}
export function outbod4(C) {
  const S = C.S, P = C.plot;
  if (P.ihr === 1) C.write("('**********')");
  for (let ifreq = 1; ifreq <= P.nfreqs; ifreq++) {
    const irec = (P.ihr - 1) * P.nfreqs + ifreq;
    const IT = S.TIME.IT;
    // (sic) OUTBOD4 writes NHP(ifreq) without IABS
    const m = S.CONTRL.JLONG < 0 ? fmt('(i2,a2)', S.SON.NHP[ifreq], S.ALPHA.MODE[ifreq])[0] : xmode(S, ifreq);
    P.dst[irec] = { mode: m, nums: [], nums2: [S.MUFS.ALLMUF[IT], S.MUFS.FOT[IT], ...vals21(S, ifreq)] };
  }
}

// the .dst file as gfortran writes it (REAL*8 build, record length recl bytes)
export function dstBytes(P, recl) {
  const n = P.dst.length - 1;
  const buf = new ArrayBuffer(Math.max(0, n) * recl);
  const dv = new DataView(buf);
  for (let r = 1; r <= n; r++) {
    const rec = P.dst[r];
    if (!rec) continue;
    let o = (r - 1) * recl;
    for (const v of rec.nums) { dv.setFloat64(o, v, true); o += 8; }
    for (let i = 0; i < 4; i++) dv.setUint8(o + i, (rec.mode.charCodeAt(i) || 32) & 255);
    o += 4;
    for (const v of rec.nums2) { dv.setFloat64(o, v, true); o += 8; }
  }
  return new Uint8Array(buf);
}
