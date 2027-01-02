// Printed output (voacapx.out): OUTLIN, OUTTOP, OUTBOD, OUTBOD2, FIXLIN,
// FLOLIN.  The Fortran builds FORMAT strings at run time and patches
// columns 8-15 of a shared buffer; this port does exactly the same and feeds
// the strings to the Fortran-format interpreter in fortran.js.
import { fmt, nint, fmax, fmin } from './fortran.js';
import { outbod3, outbod4 } from './plots.js';

const FF = '\f';   // DATA MFORM /'<FF>'/ in OUTTOP: a literal form feed

function put(C, spec, ...items) {
  C.units[C.S.FILES.LUO].lines.push(...fmt(spec, ...items));
}

// ------------------------------------------------------------------ OUTLIN
export function outlin(C) {
  const O = C.S.OUTPRT;
  const LINADD = O.LINBOT[26];
  if (!(LINADD + O.LINES < O.LINMAX)) {
    // (METHOD 23 with LINBYP < 0 would split the output over units 71-88, but
    // DECRED only ever sets LINBYP to 0 or 1: dead code in voacapl)
    outtop(C);
  }
  outbod(C);
}

// ------------------------------------------------------------------ OUTTOP
export function outtop(C) {
  const S = C.S, O = S.OUTPRT, D = S.DON, A = S.ALPHA, AN = S.CANTENNA, P = S.PANTENNA;
  // distance/time plots print one page header: first point of the first hour
  if (C.plot) {
    if (C.plot.ndistance !== 1 && (C.plot.idistance !== 1 || C.plot.ihr !== 1)) return;
    if (C.plot.ntime !== 0 && C.plot.ihr !== 1) return;
  }
  O.JOUT = S.FILES.LUO;
  let KNT = 0;
  O.LPAGES = O.LPAGES + 1;
  const ITOP = S.TIME.JTX !== 1 ? ' ' : '~';
  let meth = S.ION.METHOD;
  if (S.CONTRL.MSPEC === 121) meth = 30;
  const iday = S.CDAY.IDAY;
  const versn = C.versn;
  if (iday === 0) {
    put(C, "(a1,5x,a4,' Coefficients',8x,A1,'METHOD',I3,1X,a8,' L ',a8,'  PAGE',I4,/)",
      FF, S.CCOEFF.COEFF, ITOP, meth, S.CMODEL.MODEL, versn, O.LPAGES);
  } else {
    put(C, "(a1,5x,a4,' Coeff(Daily)',8x,A1,'METHOD',I3,1X,a8,' L ',a8,'  PAGE',I4,/)",
      FF, 'URSI', ITOP, meth, S.CMODEL.MODEL, versn, O.LPAGES);
  }
  const MONTH = S.SSP.MONTH;
  if (O.LINTOP[1] > 0 && MONTH > 0) {
    if (iday <= 0) {
      put(C, "(2X,A3,3X,A5,10X,'SSN = ',F4.0,16x,'Minimum Angle=',f6.3,' degrees')",
        A.IMON[MONTH], A.NYEAR, D.SSN, D.AMIND);
    } else {
      put(C, "(2X,A3,1h,,i2.2,A5,10X,'SSN = ',F4.0,16x,'Minimum Angle=',f6.3,' degrees')",
        A.IMON[MONTH], iday, A.NYEAR, D.SSN, D.AMIND);
    }
  }
  let path = '    ';
  if (S.ION.NPSL !== 0) path = '<Long>';
  path = path.padEnd(6);
  if (O.LINTOP[2] > 0) {
    put(C, "(2X,4A10,2X,'AZIMUTHS',2X,a6,2x,'N. MI.',6X,'KM')",
      A.ITRAN[1], A.ITRAN[2], A.IRCVR[1], A.IRCVR[2], path);
  }
  if (O.LINTOP[3] > 0) {
    const GCDNMI = D.GCDKM * 0.54;
    A.ITLAT = D.TLATD < 0. ? 'S' : 'N';
    A.ITLONG = D.TLONGD < 0. ? 'W' : 'E';
    A.IRLAT = D.RLATD < 0. ? 'S' : 'N';
    A.IRLONG = D.RLONGD < 0. ? 'W' : 'E';
    put(C, "(F7.2,1X,A1,F8.2,1X,A1,' - ',F5.2,1X,A1,F8.2,1X,A1,F10.2,F8.2,F10.1,F9.1)",
      Math.abs(D.TLATD), A.ITLAT, Math.abs(D.TLONGD), A.ITLONG,
      Math.abs(D.RLATD), A.IRLAT, Math.abs(D.RLONGD), A.IRLONG,
      D.BTRD, D.BRTD, GCDNMI, D.GCDKM);
  }
  const f1520 = "(2x,a4,i3,'-',i2,1x,a10,1h[,a21,'] Az=',f5.1,' OFFaz=',f5.1,f8.3,'kW')";
  if (O.LINTOP[4] > 0) {
    for (let i = 1; i <= AN.NUMANTS; i++) {
      if (AN.IATS[i] !== 1) continue;
      put(C, f1520, 'XMTR', nint(AN.XFQS[i]), nint(AN.XFQE[i]), AN.ANTTYPE[i],
        AN.ANTFILE[i].slice(0, 21), AN.BEAMMAIN[i], AN.OFFAZIM[i], P.PWRKW[i]);
      KNT = KNT + 1;
    }
  }
  if (O.LINTOP[5] > 0) {
    for (let i = 1; i <= AN.NUMANTS; i++) {
      if (AN.IATS[i] !== 2) continue;
      put(C, f1520, 'RCVR', nint(AN.XFQS[i]), nint(AN.XFQE[i]), AN.ANTTYPE[i],
        AN.ANTFILE[i].slice(0, 21), AN.BEAMMAIN[i], AN.OFFAZIM[i]);
      KNT = KNT + 1;
    }
  }
  if (O.LINTOP[6] > 0) {
    put(C, "(2X,'3 MHz NOISE = ',F6.1,' dBW     REQ. REL = ',I2,'%    REQ. SNR =',F5.1,' dB')",
      -S.TON.ZNOISE, S.ION.LUFP, D.RSN);
  }
  if (O.LINTOP[7] > 0) {
    put(C, "(2X,'MULTIPATH POWER TOLERANCE = ',F4.1,' dB   ','MULTIPATH DELAY TOLERANCE = ',F6.3,' ms')",
      D.PMP, D.DMP);
  }
  O.LINES = O.LINTOP[15] + KNT;
}

// ------------------------------------------------------------------ OUTBOD
const ND = 11, IMUF = 12, NDASH = '  - ';
export function outbod(C) {
  const S = C.S, O = S.OUTPRT, K = S.CONTRL, F = S.FRQ, M = S.MUFS, SO = S.SON, A = S.ALPHA;
  let IFREQ = 1;
  if (C.plot && C.plot.ndistance !== 1) return outbod3(C);      // plots vs distance
  if (C.plot && C.plot.ntime !== 0) return outbod4(C);          // plots vs time
  const IT = S.TIME.IT;
  put(C, "(/,' ',1X,F4.1,12F5.1,' FREQ',4X,3(F4.1,1X))", S.TIME.GMT, M.ALLMUF[IT],
    ...Array.from({ length: ND }, (_, k) => F.FREL[k + 1]));
  if (M.ALLMUF[IT] > 30.) {
    SO.NHP[12] = 0; A.MODE[12] = 'NA'; A.MODER[12] = 'NA';
    SO.ANGLE[12] = 99.9; SO.DELAY[12] = 99.9; SO.VHIGH[12] = 1000; SO.DBLOS[12] = 1000;
    SO.DBU[12] = -999; SO.DBW[12] = -999; SO.SNDB[12] = -999; SO.SNPR[12] = -999;
    SO.RELIAB[12] = 0.; SO.PROBMP[12] = 0.; SO.SPROB[12] = 0.; S.SNCOM.SNXX[12] = -999;
  }
  for (let IFQ = 2; IFQ <= ND; IFQ++) if (F.FREL[IFQ] > 0) IFREQ = IFQ;
  K.JFREQ = -1;
  for (let IFQ = 1; IFQ <= IFREQ; IFQ++) if (SO.NHP[IFQ] > 0) K.JFREQ = IFQ;
  K.JFREQ = fmin(ND + 1, K.JFREQ);
  if (K.JFREQ <= 0) { O.LINES = O.LINES + 3; return; }
  let jfmt;
  if (K.JFREQ >= ND) {
    jfmt = '(6x,12(1x,i2,a2),1x,a6)';
    K.JDASH = -1;
  } else {
    K.JDASH = ND - K.JFREQ;
    jfmt = fmt("(4h(6x,,i2,11h(1x,i2,a2),,i2,14h(1x,a4),1x,a6))", K.JFREQ + 1, K.JDASH)[0];
  }
  const buf = { s: jfmt.padEnd(40) };
  if (S.ION.METHOD === 23 || O.LINBYP !== 0) {
    O.LINBOT[26] = 0;
    for (let i = 1; i <= 14; i++) {
      const lin = O.LINBD[i];
      if (lin > 0) { outbod2(C, lin, buf); O.LINBOT[26] = O.LINBOT[26] + 1; }
    }
  } else {
    for (let lin = 1; lin <= 22; lin++) if (O.LINBOT[lin] > 0) outbod2(C, lin, buf);
  }
  O.LINES = O.LINES + O.LINBOT[26] + 2;
  if (S.C_S_TO_I.I_S_TO_I !== 0) outSi(C);
}

// OUT_SI: the hour's S/I block on unit 18
function outSi(C) {
  const S = C.S, SO = S.SON, u = C.units[18].lines;
  const row = (name, f) => u.push(...fmt('(a6,12f10.4)', name, ...Array.from({ length: 12 }, (_, k) => f(k + 1))));
  u.push(...fmt("('Time =',i5)", S.TIME.IT));
  row('S DBW ', (i) => SO.DBW[i]);
  row('N DBW ', (i) => SO.XNYNOIS[i] + SO.RNEFF[i]);
  row('SNRxx ', (i) => S.SNCOM.SNXX[i]);
  row('N dl  ', (i) => S.DUDL_NOIS.DL_NOIS[i]);
  row('N du  ', (i) => S.DUDL_NOIS.DU_NOIS[i]);
  row('SIGLW ', (i) => SO.DBLOSL[i]);
  row('SIGUP ', (i) => SO.DBLOSU[i]);
}

const patch = (buf, s8) => { buf.s = buf.s.slice(0, 7) + s8 + buf.s.slice(15); };
const dashes = (C) => Array.from({ length: fmax(0, C.S.CONTRL.JDASH) }, () => NDASH);
const cols = (C, arr) => [arr[IMUF], ...Array.from({ length: C.S.CONTRL.JFREQ }, (_, k) => arr[k + 1])];

function fixlin(C, buf, IVAR, LIN) {
  if (LIN <= 0 || LIN > 30) return;
  patch(buf, 'i5      ');
  put(C, buf.s, ...cols(C, IVAR), ...dashes(C), C.S.OUTFMT.KLINE[LIN]);
}

const DECIMAL = ['', 'f5.0    ', 'f5.1    ', 'f5.2    '];
function flolin(C, buf, idecimal, VAR, LIN) {
  if (LIN <= 0 || LIN > 30) return;
  patch(buf, DECIMAL[idecimal + 1]);
  put(C, buf.s, ...cols(C, VAR), ...dashes(C), C.S.OUTFMT.KLINE[LIN]);
}

// ITMP(II) = anint(x), II = 1..13, exactly as gfortran -O2 compiles it on
// arm64: II = 1..12 are vectorised (frinta.2d + fcvtzs.2d to 64-bit, then
// uzp1 keeps the low 32 bits: +huge -> -1, -huge -> 0), II = 13 is the
// scalar epilogue (fcvtas: 32-bit saturating).  NaN -> 0 in both.
function vecAnint(x) {
  if (Number.isNaN(x)) return 0;
  const a = Math.abs(x), fl = Math.floor(a);
  const r = (a - fl >= 0.5 ? fl + 1 : fl) * (x < 0 ? -1 : 1);   // frinta: ties away (exact)
  let b;
  if (r >= 9223372036854775807) b = 9223372036854775807n;
  else if (r <= -9223372036854775808) b = -9223372036854775808n;
  else b = BigInt(r);
  return Number(BigInt.asIntN(32, b));
}
const anintArr = (f) => {
  const t = new Int32Array(14);
  for (let i = 1; i <= 12; i++) t[i] = vecAnint(f(i));
  t[13] = nint(f(13));
  return t;
};

function outbod2(C, lin, buf) {
  const S = C.S, SO = S.SON, A = S.ALPHA, K = S.CONTRL, KL = S.OUTFMT.KLINE;
  switch (lin) {
    case 1:
      if (K.JLONG < 0) {
        patch(buf, '1x,i2,a2');
        const items = [SO.NHP[IMUF], A.MODE[IMUF]];
        for (let i = 1; i <= K.JFREQ; i++) items.push(SO.NHP[i], A.MODE[i]);
        put(C, buf.s, ...items, ...dashes(C), KL[1]);
      } else {
        patch(buf, '1x,a2,a2');
        const items = [A.MODE[IMUF], A.MODER[IMUF]];
        for (let i = 1; i <= K.JFREQ; i++) items.push(A.MODE[i], A.MODER[i]);
        put(C, buf.s, ...items, ...dashes(C), KL[1]);
      }
      break;
    case 2:
      flolin(C, buf, 1, SO.ANGLE, 2);
      if (K.JLONG > 0) flolin(C, buf, 1, SO.ANGLER, 23);
      break;
    case 3: flolin(C, buf, 1, SO.DELAY, 3); break;
    case 4: fixlin(C, buf, anintArr((i) => SO.VHIGH[i]), 4); break;
    case 5: flolin(C, buf, 2, SO.CPROB, 5); break;
    case 6: fixlin(C, buf, anintArr((i) => SO.DBLOS[i]), 6); break;
    case 7: fixlin(C, buf, anintArr((i) => SO.DBU[i]), 7); break;
    case 8: fixlin(C, buf, anintArr((i) => SO.DBW[i]), 8); break;
    case 9: fixlin(C, buf, anintArr((i) => SO.XNYNOIS[i] + SO.RNEFF[i]), 9); break;
    case 10: fixlin(C, buf, anintArr((i) => SO.SNDB[i]), 10); break;
    case 11: fixlin(C, buf, anintArr((i) => SO.SNPR[i]), 11); break;
    case 12: flolin(C, buf, 2, SO.RELIAB, 12); break;
    case 13: flolin(C, buf, 2, SO.PROBMP, 13); break;
    case 14: flolin(C, buf, 2, SO.SPROB, 14); break;
    case 15: flolin(C, buf, 1, SO.DBLOSL, 15); break;
    case 16: flolin(C, buf, 1, SO.DBLOSU, 16); break;
    case 17:
      if (S.C_S_TO_I.I_S_TO_I === 0) flolin(C, buf, 1, SO.SNRLW, 17);
      else flolin(C, buf, 1, S.DUDL_NOIS.DL_NOIS, 24);
      break;
    case 18:
      if (S.C_S_TO_I.I_S_TO_I === 0) flolin(C, buf, 1, SO.SNRUP, 18);
      else flolin(C, buf, 1, S.DUDL_NOIS.DU_NOIS, 25);
      break;
    case 19: flolin(C, buf, 1, S.CGAINS.GAINT, 19); break;
    case 20: flolin(C, buf, 1, S.CGAINS.GAINR, 20); break;
    case 21: fixlin(C, buf, anintArr((i) => S.SNCOM.SNXX[i]), 21); break;
    case 22: fixlin(C, buf, anintArr((i) => SO.DBW[i] + 30.), 22); break;
    default: break;
  }
}
