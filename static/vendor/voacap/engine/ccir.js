// CCIR Rec. 705 antenna models (types 0-12) from wp10dwin/: antinit2,
// trigfun, setmaxga (setmaxgain, gainterp, gainterb), parmprec, refcof,
// surfim, bessel, logparm, curcal, parabol, gainorm, azmax, gainrel,
// ccirgain, curtain, pattrn0 (pattrn0, dbltrap, f2), antcal.
//
// REAL DO loops (DO 4030 U=0,90) are reproduced with a precomputed trip
// count and repeated addition, as Fortran defines them.
import { nint, ftrunc, sign, powc, fmax, fmin } from './fortran.js';
import * as libm from './libm.js';

// 0-based Fortran arrays live 1-based in state: A(i), lower bound 0 -> A[i+1]
const z1 = (i) => i + 1;
const ww = (i, j) => i + 91 * j + 1;              // WW*(0:90,0:30)

// real DO loop: for (v = a; trip-- > 0; v += step)
function* rdo(a, b, step) {
  let trip = fmax(ftrunc((b - a + step) / step), 0);
  let v = a;
  while (trip-- > 0) { yield v; v = v + step; }
}

// ------------------------------------------------------------------ TRIGFUN
function trigfun(S, uust) {
  const T = S.TRIG, q1 = S.GENERAL.Q1;
  for (const z of rdo(0, 90, uust)) {
    T.A[z1(ftrunc(z))] = libm.sin(z * q1);
    T.B[z1(ftrunc(z))] = libm.cos(z * q1);
  }
  T.A[z1(90)] = libm.sin(90.05 * q1);
  T.B[z1(90)] = libm.cos(90.105 * q1);
  T.B[z1(0)] = libm.cos(.005);
}

// ------------------------------------------------------------------ SETMAXGAIN & co
function gainterp1(g, off, Fr, iant) {   // g = GAINMAX (3,2), column offset
  const Frs = [0, .7, 1.0, 1.4, .85, 1.0, 1.2];
  const jant = iant !== 1 ? 2 : 1;
  let idx = 2;
  if (Fr < 1.) idx = 1;
  const f = (k) => Frs[k + 3 * (jant - 1)];
  return g[off + idx] + (g[off + idx + 1] - g[off + idx]) * (Fr - f(idx)) / (f(idx + 1) - f(idx));
}
function gainterp(g, freqoper, freqdesign, iant) {
  const Fr = freqoper / freqdesign;
  if (iant === 1 && (Fr < .7 || Fr > 1.4)) return -30.;
  if (iant !== 1 && (Fr < .85 || Fr > 1.2)) return -30.;
  const g1 = gainterp1(g, 0, Fr, iant);
  const g2 = gainterp1(g, 3, Fr, iant);
  return g1 + (g2 - g1) * (freqoper - 2.) / 28.;
}
function gainterb(gb, freqoper) {
  let idx = ftrunc(freqoper);
  if (idx === 30) idx = 29;
  const fact = freqoper - idx;
  return gb[idx] + (gb[idx + 1] - gb[idx]) * fact;
}
export function setmaxgain(C, freqoper) {
  const S = C.S, P = S.CCIRPARM;
  const iant = nint(P.PARM[2]);
  if (P.MODEGAIN === 0) P.GISO = P.PARM[1];
  else if (P.MODEGAIN === 1) {
    let foper = freqoper;
    if (foper < 2. || foper > 30.) foper = 10.;
    let fdesign = S.DESIGNFREQ.FREQDESIGN;
    if (fdesign >= .7 && fdesign <= 1.4) fdesign = foper / S.DESIGNFREQ.FREQDESIGN;
    if (fdesign < 2. || fdesign > 30.) fdesign = foper;
    P.PARM[5] = foper;
    P.PARM[8] = fdesign;
    if (iant === 8) P.PARM[6] = fdesign;
    P.GISO = gainterp(P.GAINMAX, foper, fdesign, iant);
  } else if (P.MODEGAIN === 2) {
    P.PARM[5] = freqoper;
    P.GISO = gainterb(P.GAINMAXB, freqoper);
  }
}

// ------------------------------------------------------------------ REFCOF / SURFIM / BESSEL
function refcof(a0, b0, d1, e1) {
  const c1 = e1 - b0 * b0;
  const c11 = Math.sqrt(c1 * c1 + d1 * d1);
  const e2 = Math.sqrt(Math.abs(c1 + c11) / 2.0);
  const f2 = Math.sqrt(Math.abs(-c1 + c11) / 2.0);
  const rk1 = e1 * a0 - e2;
  const rl1 = rk1 + e2 * 2;
  const rm1 = d1 * a0 - f2;
  const rn1 = rm1 + f2 * 2;
  const rl1n = rl1 * rl1 + rn1 * rn1;
  const t1 = (rk1 * rl1 + rm1 * rn1) / rl1n;
  const t2 = (rk1 * rn1 - rm1 * rl1) / rl1n;
  const g1 = a0 - e2;
  const h2 = a0 + e2;
  const hn = h2 * h2 + f2 * f2;
  const t3 = (g1 * h2 - f2 * f2) / hn;
  const t4 = (h2 * f2 + g1 * f2) / hn;
  return [t1, t2, t3, t4];
}
function surfim(S, yy) {
  const U = S.SURF;
  let detar, detai;
  if (U.RO <= 0) { detar = U.COSTH; detai = U.SINTH; }
  else {
    const srag1 = yy / U.RNUMB;
    const srag2 = libm.log(2 * yy / U.GAMMA);
    const srag = srag1 * srag2;
    const sraq = srag * srag;
    const dnm = U.EPQ + sraq + 2 * srag * U.SINTH;
    const etanr = sraq * U.COSTH;
    const etani = U.EPQ * srag + sraq * U.SINTH;
    detar = U.COSTH - etanr / dnm;
    detai = U.SINTH - etani / dnm;
  }
  return [Math.sqrt(powc(detar, 2) + powc(detai, 2)), libm.atan(detai / detar)];
}
function bessel(xx) {
  if (xx <= 3.0) {
    const x3 = xx / 3.0;
    const aa = .5 - .56249 * powc(x3, 2) + .21093 * powc(x3, 4) - .03954 * powc(x3, 6);
    const bb = .00443 * powc(x3, 8) - .00031 * powc(x3, 10) + .00001 * powc(x3, 12);
    return xx * (aa + bb);
  }
  const x3x = 3.0 / xx;
  const cc = .79788 + 1.56e-06 * x3x + .01659 * powc(x3x, 2) + .00017 * powc(x3x, 3);
  const dd = -.00249 * powc(x3x, 4) + .00113 * powc(x3x, 5) - .0002 * powc(x3x, 6);
  const ff = cc + dd;
  const qq = xx - 2.35619 + 0.12499 * x3x + .00005 * powc(x3x, 2) - .00637 * powc(x3x, 3);
  const zz = .00074 * powc(x3x, 4) + .00079 * powc(x3x, 5) - .00029 * powc(x3x, 6);
  const tt = qq + zz;
  return ff * libm.cos(tt) / Math.sqrt(xx);
}

// ------------------------------------------------------------------ PARABOL / CURCAL / LOGPARM
function parabol(x1, x2, x3, y1, y2, y3) {
  const dd = x1 * x1 * (x2 - x3) - x1 * (x2 * x2 - x3 * x3) + (x2 * x2 * x3 - x3 * x3 * x2);
  const da = y1 * (x2 - x3) - x1 * (y2 - y3) + (y2 * x3 - x2 * y3);
  const db = x1 * x1 * (y2 - y3) - y1 * (x2 * x2 - x3 * x3) + (x2 * x2 * y3 - x3 * x3 * y2);
  const dc = x1 * x1 * (x2 * y3 - y2 * x3) - x1 * (x2 * x2 * y3 - y2 * x3 * x3) + y1 * (x2 * x2 * x3 - x3 * x3 * x2);
  return [da / dd, db / dd, dc / dd];
}
function curcal(rl0, rllow, rlc, rlup) {
  const c = {};
  [c.aa1, c.bb1, c.cc1] = parabol(rllow, rllow + (rl0 - rllow) / 4.0, rllow + (rl0 - rllow) / 2.0, .316, .676, .876);
  [c.aa2, c.bb2, c.cc2] = parabol(rl0, rllow + 3 * (rl0 - rllow) / 4.0, rllow + (rl0 - rllow) / 2.0, 1, .976, .876);
  {
    const x1 = rl0, y1 = 1, x2 = rllow + 3 * (rl0 - rllow) / 4.0, y2 = .976;
    c.aa3 = (y2 - y1) / powc(x2 - x1, 2);
    c.bb3 = -2 * c.aa3 * x1;
    c.cc3 = y1 + x1 * x1 * c.aa3;
  }
  [c.aa4, c.bb4, c.cc4] = parabol(rl0, rl0 + (rlc - rl0) / 2.0, rlc, 1, .922, .707);
  [c.aa5, c.bb5, c.cc5] = parabol(rlc + (rlup - rlc) / 2.0, rlup, rlc, .501, .316, .707);
  return c;
}
function logparm(S, iant, nel, rlnel, rl1, hnel, h1, dc, z0) {
  const G = S.GENERAL, L = S.LOGP, U = S.SURF;
  const d = new Float64Array(31), ria = new Float64Array(31);
  L.RL[nel] = rlnel;
  L.RL[1] = rl1;
  L.H[nel] = hnel;
  L.H[1] = h1;
  const rlr = rl1 / rlnel;
  const exl = 1.0 / (nel - 1.0);
  const tau = libm.pow(rlr, exl);
  const rld = rlnel - rl1;
  U.SINTH = (hnel - h1) / dc;
  U.COSTH = Math.sqrt(1 - powc(U.SINTH, 2));
  let sigma;
  if (iant !== 5) {
    const dl1 = dc * rl1 / rld;
    const da1 = dl1 * U.COSTH;
    const db1 = dl1 * U.SINTH;
    const dc1 = db1 - rl1;
    const tg23 = U.SINTH / U.COSTH;
    const alfa23 = libm.atan(tg23);
    const tg3 = dc1 / da1;
    const alfa3 = libm.atan(tg3);
    const alfa2 = alfa23 - alfa3;
    sigma = (1 - tau) / (4 * (U.SINTH - tg3 * U.COSTH));
    const theta = libm.sin(alfa3) * U.COSTH / libm.sin(alfa2);
    L.H[nel] = L.RL[nel] * (1 + theta);
    const h0 = h1 - rl1 * (1 + theta);
    for (let i = nel - 1; i >= 1; i--) {
      L.RL[i] = L.RL[i + 1] * tau;
      d[i] = 4 * L.RL[i + 1] * sigma;
      L.H[i] = L.RL[i] * (1 + theta) + h0;
    }
    L.Y[1] = L.RL[1] / (tg23 * (1 - tg3 / tg23));
    for (let i = 2; i <= nel; i++) L.Y[i] = L.Y[i - 1] + d[i - 1] * U.COSTH;
  } else {
    const alftan = rld / dc;
    sigma = (1 - tau) / (4 * alftan);
    d[nel] = 4 * L.RL[nel] * sigma;
    for (let i = nel - 1; i >= 1; i--) {
      L.RL[i] = L.RL[i + 1] * tau;
      d[i] = 4 * L.RL[i + 1] * sigma;
    }
    L.X[1] = L.RL[1] / alftan * U.COSTH;
    for (let i = 2; i <= nel; i++) {
      L.X[i] = L.X[i - 1] + d[i - 1] * U.COSTH;
      L.H[i] = L.H[i - 1] + d[i - 1] * U.SINTH;
    }
  }
  const z0m = z0 / 1000;
  const shf = 1.098790227 - 1.055146365 * z0m + 3.208544524 * powc(z0m, 2)
    - 5.766460847 * powc(z0m, 3) + 4.054233788 * powc(z0m, 4);
  const rlc = G.RLAMBDA * shf / 4.0;
  const bar = 1.1 + 30.7 * sigma * (1 - tau);
  const rllow = rlc / bar;
  const rlup = 1.1 * rlc;
  const rl0 = rllow + .7166 * (rlc - rllow);
  let k = 0;
  for (let i = 1; i <= nel; i++) {
    if (L.RL[i] >= rllow && L.RL[i] <= rlup) { k = k + 1; L.IEK[k] = i; }
  }
  S.CCPARM.NAT = k;
  const c = curcal(rl0, rllow, rlc, rlup);
  for (k = 1; k <= S.CCPARM.NAT; k++) {
    const i = L.IEK[k], r = L.RL[i];
    if (r >= rllow && r < (rllow + (rl0 - rllow) / 2.0)) ria[i] = c.aa1 * powc(r, 2) + c.bb1 * r + c.cc1;
    else if (r >= (rllow + (rl0 - rllow) / 2.0) && r < (rllow + 3.0 * (rl0 - rllow) / 4.0)) ria[i] = c.aa2 * powc(r, 2) + c.bb2 * r + c.cc2;
    else if (r >= (rllow + 3 * (rl0 - rllow) / 4.0) && r <= rl0) ria[i] = c.aa3 * powc(r, 2) + c.bb3 * r + c.cc3;
    else if (r >= rl0 && r <= rlc) ria[i] = c.aa4 * powc(r, 2) + c.bb4 * r + c.cc4;
    else if (r >= rlc && r <= rlup) ria[i] = c.aa5 * powc(r, 2) + c.bb5 * r + c.cc5;
    let af;
    if (r >= rllow && r <= rl0) af = 150 / (rl0 - rllow);
    else af = 142 / (rlup - rl0);
    const bf = -af * rl0;
    L.FI[i] = af * r + bf;
  }
  let riamax = 0, fimin = 0;
  for (k = 1; k <= S.CCPARM.NAT; k++) {
    const i = L.IEK[k];
    if (ria[i] >= riamax) { riamax = ria[i]; fimin = L.FI[i]; }
  }
  for (k = 1; k <= S.CCPARM.NAT; k++) {
    const i = L.IEK[k];
    const rinm = ria[i] / riamax;
    L.FI[i] = L.FI[i] - fimin;
    L.RIM[i] = rinm / libm.sin(G.BETA * L.RL[i]);
  }
}

// ------------------------------------------------------------------ PARMPREC
function parmprec(S, iant, iperf) {
  const G = S.GENERAL, X = S.CROS, CC = S.CCPARM, L = S.LOGP, U = S.SURF, T = S.TRIG;
  const W = S.WARR, WW = S.WWAR;
  const w1 = new Float64Array(91), w2 = new Float64Array(91);
  const au = new Float64Array(31), bu = new Float64Array(31);
  for (const u of rdo(0, 90, 1)) {
    const iu = ftrunc(u);
    const b0 = T.B[z1(iu)], a0 = T.A[z1(iu)];
    if (iant <= 4 || iant === 8 || iant === 9) {
      const pfra = X.PFR * a0 * 2;
      w1[iu] = 0; w2[iu] = 0;
      if (iant >= 4) {
        const pfrh = pfra * X.H1;
        w1[iu] = libm.cos(pfrh);
        w2[iu] = libm.sin(pfrh);
      } else {
        for (let il = 0; il <= nint(X.R3 - 1); il++) {
          const rik = il / 2.0;
          const h11 = (X.H1 + rik) * pfra;
          w2[iu] = w2[iu] + libm.sin(h11);
          w1[iu] = w1[iu] + libm.cos(h11);
        }
      }
      if (iperf !== 0) {
        W.W3[z1(iu)] = 0; W.W4[z1(iu)] = 2 * w2[iu]; W.W5[z1(iu)] = 0;
        W.W6[z1(iu)] = 2 * w2[iu]; W.W9[z1(iu)] = 2 * w1[iu]; W.W10[z1(iu)] = 0;
      } else {
        const [t1, t2, t3, t4] = refcof(a0, b0, G.D1, G.E1);
        const w31 = 1 - t1, w32 = 1 + t1, w33 = 1 + t3, w34 = 1 - t3;
        W.W3[z1(iu)] = w31 * w1[iu] - t2 * w2[iu];
        W.W4[z1(iu)] = w32 * w2[iu] - t2 * w1[iu];
        W.W5[z1(iu)] = w33 * w1[iu] + t4 * w2[iu];
        W.W6[z1(iu)] = w34 * w2[iu] + t4 * w1[iu];
        W.W9[z1(iu)] = w32 * w1[iu] + t2 * w2[iu];
        W.W10[z1(iu)] = w31 * w2[iu] + t2 * w1[iu];
      }
    } else if (iant === 5 || iant === 6) {
      let delta = G.BETA * 2 * a0;
      if (iant === 6) delta = delta / 2.0;
      for (let k = 1; k <= CC.NAT; k++) {
        const i = L.IEK[k];
        au[i] = libm.sin(delta * L.H[i]);
        bu[i] = libm.cos(delta * L.H[i]);
        if (iperf !== 0) {
          if (iant === 6) { WW.WW1[ww(iu, i)] = 2 * bu[i]; WW.WW2[ww(iu, i)] = 0; }
          else {
            WW.WW1[ww(iu, i)] = 1. - bu[i]; WW.WW3[ww(iu, i)] = 1. - bu[i];
            WW.WW2[ww(iu, i)] = au[i]; WW.WW4[ww(iu, i)] = au[i];
          }
        } else {
          const [t1, t2, t3, t4] = refcof(a0, b0, G.D1, G.E1);
          if (iant === 6) {
            WW.WW1[ww(iu, i)] = (1 + t1) * bu[i] + t2 * au[i];
            WW.WW2[ww(iu, i)] = (1 - t1) * au[i] + t2 * bu[i];
          } else {
            WW.WW1[ww(iu, i)] = 1 - t1 * bu[i] - t2 * au[i];
            WW.WW2[ww(iu, i)] = t1 * au[i] - t2 * bu[i];
            WW.WW3[ww(iu, i)] = 1 + t3 * bu[i] + t4 * au[i];
            WW.WW4[ww(iu, i)] = t4 * bu[i] - t3 * au[i];
          }
        }
      }
    } else if (iant === 7) {
      if (iperf !== 0) { W.W3[z1(iu)] = 1; W.W4[z1(iu)] = 0; W.W5[z1(iu)] = -1; W.W6[z1(iu)] = 0; }
      else {
        const [t1, t2, t3, t4] = refcof(a0, b0, G.D1, G.E1);
        W.W3[z1(iu)] = t1; W.W4[z1(iu)] = t2; W.W5[z1(iu)] = t3; W.W6[z1(iu)] = t4;
      }
    } else if (iant === 10) {
      const a1h = libm.sin(X.H1 * a0);
      const b1h = libm.cos(X.H1 * a0);
      if (iperf !== 0) {
        W.W9[z1(iu)] = Math.abs((b1h - CC.BH1) / b0);
        W.W10[z1(iu)] = 1;
      } else {
        const [t1, t2] = refcof(a0, b0, G.D1, G.E1);
        const thetr = -CC.AH1 * t2 * a0 + (b1h - CC.BH1) * (1 + t1) + a1h * t2;
        const theti = (1 - t1) * (a1h - CC.AH1 * a0) + t2 * (b1h - CC.BH1);
        W.W9[z1(iu)] = Math.sqrt(thetr * thetr + theti * theti) / (2 * b0);
        if (Math.abs(U.RO) <= 0.001) W.W10[z1(iu)] = 1;
        else {
          const fteta0 = Math.abs((b1h - CC.BH1) / b0);
          const hh = U.RO / 60;
          let sa = 0, sb = 0;
          for (let jj = 1; jj <= 30; jj++) {
            const x0 = (2 * jj - 1) * hh;
            const y0 = 2 * jj * hh;
            const [dx0, alf] = surfim(S, x0);
            const [dy0, bta] = surfim(S, y0);
            const qx = x0 * b0, qy = y0 * b0;
            const sx = Math.sqrt(powc(X.H1, 2) + powc(x0, 2));
            const sy = Math.sqrt(powc(X.H1, 2) + powc(y0, 2));
            const q0j1 = bessel(qx);
            const w0j1 = bessel(qy);
            const q0x = q0j1 * dx0;
            const w0y = w0j1 * dy0;
            const f4 = 4 * (CC.BH1 * libm.cos(alf - x0) - libm.cos(alf - sx)) * q0x;
            const s4 = 4 * (CC.BH1 * libm.sin(alf - x0) - libm.sin(alf - sx)) * q0x;
            if (jj !== 30) {
              sa = sa + f4 + 2 * (CC.BH1 * libm.cos(bta - y0) - libm.cos(bta - sy)) * w0y;
              sb = sb + s4 + 2 * (CC.BH1 * libm.sin(bta - y0) - libm.sin(bta - sy)) * w0y;
            } else {
              sa = hh / 3.0 * (sa + f4 + (CC.BH1 * libm.cos(bta - y0) - libm.cos(bta - sy)) * w0y);
              sb = hh / 3.0 * (sb + s4 + (CC.BH1 * libm.sin(bta - y0) - libm.sin(bta - sy)) * w0y);
            }
          }
          W.W10[z1(iu)] = fteta0 !== 0. ? Math.sqrt(powc(1 + sa / fteta0, 2) + powc(sb / fteta0, 2)) : 0.;
        }
      }
    }
  }
}

// ------------------------------------------------------------------ GAINREL
export function gainrel(S, iant, u, v) {
  const G = S.GENERAL, X = S.CROS, CC = S.CCPARM, L = S.LOGP, U = S.SURF, T = S.TRIG;
  const W = S.WARR, WW = S.WWAR;
  let z9 = 0.;
  if (iant === 0) return z9;
  const iu = ftrunc(u);
  const a0 = T.A[z1(iu)], b0 = T.B[z1(iu)];
  let a1, b1, jv, kv;
  if ((v >= 0 && v <= 90) || (v >= 360 && v <= 450)) {
    kv = ftrunc(v % 360.0); jv = kv; a1 = T.A[z1(jv)]; b1 = T.B[z1(jv)];
  } else if ((v > 90 && v <= 180) || (v > 450 && v <= 540)) {
    kv = ftrunc(v % 360.0); jv = (180 - kv); a1 = T.A[z1(jv)]; b1 = -T.B[z1(jv)];
  } else if (v > 180 && v <= 270) {
    jv = ftrunc(v - 180); a1 = -T.A[z1(jv)]; b1 = -T.B[z1(jv)];
  } else {
    jv = ftrunc(360 - v); a1 = -T.A[z1(jv)]; b1 = T.B[z1(jv)];
  }
  let a11 = a1 * b0;
  let a12 = b1 * b0;
  const w = (A) => A[z1(iu)];
  const arraySum = (pfrb, n) => {     // DO il = 0, n  (n already truncated)
    let u1 = 0, u2 = 0;
    for (let il = 0; il <= n; il++) {
      const u12 = pfrb * il;
      u2 = u2 + libm.sin(u12);
      u1 = u1 + libm.cos(u12);
    }
    return Math.sqrt(u1 * u1 + u2 * u2);
  };
  const z4f = () => {
    let w7 = a1 * a0;
    w7 = w7 * w7 * (w(W.W4) * w(W.W4) + w(W.W3) * w(W.W3));
    const w8 = b1 * b1 * (w(W.W5) * w(W.W5) + w(W.W6) * w(W.W6));
    return Math.sqrt(Math.abs(w7 + w8));
  };
  if (iant === 1) {
    const b2 = libm.cos(X.P11 * a11) - X.CP11;
    const w0 = Math.abs(1 - a11 * a11);
    const zz1 = b2 / w0;
    const fx = X.FR1 * b0;
    const fy = 1 + 1 / (fx * fx);
    X.Q2 = 1 - 1 / Math.sqrt(fy);
    kv = ftrunc(v % 360.0);
    let z2;
    if (kv < 90 || kv > 270) z2 = Math.sqrt(Math.abs(1 + powc(X.Q2, 2) - 2 * X.Q2 * libm.cos(X.P11S * b0 * b1)));
    else z2 = 1 - X.Q2;
    const pfb = X.PFR * b0;
    const pfrb = pfb * (a1 - X.SL);
    const z3 = arraySum(pfrb, ftrunc(X.R2 - 1));
    z9 = zz1 * z2 * z3 * z4f();
  } else if (iant === 2) {
    const pfb = X.PFR * b0;
    const b2 = libm.cos(X.P11 * a11) - X.CP11;
    const w0 = Math.abs(1 - a11 * a11);
    const zz1 = b2 / w0;
    const z2 = Math.sqrt(Math.abs(1 + powc(X.Q2, 2) + 2 * X.Q2 * libm.cos(X.P11 - X.P11 * b0 * b1)));
    const pfrb = pfb * (a1 - X.SL);
    const z3 = arraySum(pfrb, ftrunc(X.R2 - 1));
    z9 = zz1 * z2 * z3 * z4f();
  } else if (iant === 3) {
    const b2 = libm.cos(X.PFR * a11) - X.CPFR;
    const w0 = Math.abs(1 - a11 * a11);
    const zz1 = b2 / w0;
    const z2 = Math.sqrt(Math.abs(1 + powc(X.Q2, 2) + 2 * X.Q2 * libm.cos(X.P11 - X.P11 * b0 * b1)));
    const pfb = X.PFR * b0 * 2;
    const pfrb = pfb * (a1 - X.SL);
    const z3 = arraySum(pfrb, ftrunc(X.R2 / 2.0 - 1));
    z9 = zz1 * z2 * z3 * z4f();
  } else if (iant === 4) {
    const pfb = X.PFR * b0;
    const b2 = libm.cos(X.P11 * a11) - X.CP11;
    const w0 = Math.abs(1 - a11 * a11);
    const zz1 = b2 / w0;
    const pfra = pfb * b1;
    const z2 = arraySum(pfra, ftrunc(X.R3 - 1));
    const pfrb = pfb * (a1 - X.SL);
    const z3 = arraySum(pfrb, ftrunc(X.R2 - 1));
    z9 = zz1 * z2 * z3 * z4f();
  } else if (iant === 5) {
    const b3 = -a12 * U.COSTH + a0 * U.SINTH;
    U.GAMMA = G.BETA * b3 / U.COSTH;
    const df = 1 - b0 * b0 * a1 * a1;
    let str = 0, sti = 0, sfr = 0, sfi = 0;
    for (let k = 1; k <= CC.NAT; k++) {
      const i = L.IEK[k];
      const fg = G.BETA * L.RL[i];
      const ft = (libm.cos(fg * b0 * a1) - libm.cos(fg)) / df;
      const aw = libm.sin(U.GAMMA * L.X[i] + L.FI[i] * G.Q1);
      const bw = libm.cos(U.GAMMA * L.X[i] + L.FI[i] * G.Q1);
      const wr = aw * WW.WW1[ww(iu, i)] - bw * WW.WW2[ww(iu, i)];
      const wi = bw * WW.WW1[ww(iu, i)] + aw * WW.WW2[ww(iu, i)];
      str = str + L.RIM[i] * ft * wr;
      sti = sti + L.RIM[i] * ft * wi;
      const ur = bw * WW.WW3[ww(iu, i)] - aw * WW.WW4[ww(iu, i)];
      const ui = aw * WW.WW3[ww(iu, i)] + bw * WW.WW4[ww(iu, i)];
      sfr = sfr + L.RIM[i] * ft * ur;
      sfi = sfi + L.RIM[i] * ft * ui;
    }
    const etheta = Math.sqrt(powc(str, 2) + powc(sti, 2)) * a1 * a0;
    const efi = -Math.sqrt(powc(sfr, 2) + powc(sfi, 2)) * b1;
    z9 = Math.sqrt(powc(etheta, 2) + powc(efi, 2));
  } else if (iant === 6) {
    const b3 = -a12 * U.COSTH + a0 * U.SINTH;
    U.GAMMA = G.BETA * b3 / U.COSTH;
    let sfr = 0, sfi = 0;
    for (let k = 1; k <= CC.NAT; k++) {
      const i = L.IEK[k];
      const fg = G.BETA * L.RL[i];
      const ft = (libm.cos(fg * a0) - libm.cos(fg)) / b0;
      const aw = libm.sin(U.GAMMA * L.Y[i] + L.FI[i] * G.Q1);
      const bw = libm.cos(U.GAMMA * L.Y[i] + L.FI[i] * G.Q1);
      const ur = bw * WW.WW1[ww(iu, i)] - aw * WW.WW2[ww(iu, i)];
      const ui = bw * WW.WW2[ww(iu, i)] + aw * WW.WW1[ww(iu, i)];
      const fti = L.RIM[i] * ft;
      sfr = sfr + fti * ur;
      sfi = sfi + fti * ui;
    }
    z9 = Math.sqrt(powc(sfr, 2) + powc(sfi, 2));
  } else if (iant === 7) {
    const a2 = U.SINTH * b1 + U.COSTH * a1;
    const b2 = U.COSTH * b1 - U.SINTH * a1;
    const a3 = U.SINTH * b1 - U.COSTH * a1;
    const b3 = U.COSTH * b1 + U.SINTH * a1;
    const t5 = a2 * b0 - 1, t6 = a3 * b0 - 1;
    const a4 = a2 / t5, b4 = b2 / t5, a5 = a3 / t6, b5 = b3 / t6;
    const a6 = a4 - a5, b6 = b4 + b5;
    const t7 = t5 + t6;
    const c2 = libm.sin(X.SL * t5), d2 = libm.cos(X.SL * t5);
    const c3 = libm.sin(X.SL * t6), d3 = libm.cos(X.SL * t6);
    const c4 = libm.sin(X.SL * t7), d4 = libm.cos(X.SL * t7);
    const r1 = 1 - d3 - d2 + d4;
    X.R2 = c4 - c3 - c2;                          // writes COMMON /cros/ r2 (sic)
    const a7 = libm.sin(X.H1 * a0), b7 = libm.cos(X.H1 * a0);
    X.R3 = 1 + w(W.W5) * b7 + w(W.W6) * a7;       // and r3
    const r4 = w(W.W5) * a7 - w(W.W6) * b7;
    const h4 = r1 * X.R3 - X.R2 * r4;
    const h5 = r1 * r4 + X.R2 * X.R3;
    const r5 = 1 - w(W.W3) * b7 - w(W.W4) * a7;
    const r6 = w(W.W3) * a7 - w(W.W4) * b7;
    const w1 = r1 * r5 - X.R2 * r6;
    const w2 = r1 * r6 + X.R2 * r5;
    const h6 = 30 * b6 * Math.sqrt(powc(h4, 2) + powc(h5, 2));
    const w3x = 30 * a0 * a6 * Math.sqrt(powc(w1, 2) + powc(w2, 2));
    z9 = Math.sqrt(powc(h6, 2) + powc(w3x, 2));
  } else if (iant === 8 || iant === 9) {
    const aa1 = .707 * (b1 - a1);
    const bb1 = .707 * (b1 + a1);
    a11 = aa1 * b0;
    a12 = bb1 * b0;
    const b2 = libm.cos(X.P11 * a11) - X.CP11;
    let w0 = Math.abs(1 - a11 * a11);
    const zz1 = b2 / w0;
    const b3 = libm.cos(X.P11 * a12) - X.CP11;
    let b4 = X.P11 * (bb1 - aa1) * b0;
    let b5;
    if (iant === 8) { b5 = libm.sin(b4); b4 = libm.cos(b4); } else { b5 = 0; b4 = 1; }
    w0 = 1 - a11 * a11;
    const w00 = 1 - a12 * a12;
    const z2 = b3 / w00;
    let w7 = aa1 * a0 * b0 * zz1;
    const w71y = w7 * w(W.W9), w72y = w7 * w(W.W10);
    w7 = -bb1 * a0 * b0 * z2;
    const w711x = w7 * w(W.W9), w721x = w7 * w(W.W10);
    const w71x = w711x * b4 - w721x * b5;
    const w72x = w711x * b5 + w721x * b4;
    w7 = -bb1 * a0 * a0 * z2;
    const w31x = w7 * w(W.W3), w41x = w7 * w(W.W4);
    const w3x = w31x * b4 - w41x * b5;
    const w4x = w31x * b5 + w41x * b4;
    w7 = aa1 * a0 * a0 * zz1;
    const w3y = w7 * w(W.W3), w4y = w7 * w(W.W4);
    w7 = powc(w3x + w3y, 2) + powc(w4x + w4y, 2) + powc(w71x + w71y, 2) + powc(w72x + w72y, 2);
    const w81x = -aa1 * w(W.W5) * z2;
    const w8y = -bb1 * w(W.W5) * zz1;
    const w91x = -aa1 * w(W.W6) * z2;
    const w8x = w81x * b4 - w91x * b5;
    const w9x = w81x * b5 + w91x * b4;
    const w9y = -bb1 * w(W.W6) * zz1;
    const w8 = powc(w8x + w8y, 2) + powc(w9x + w9y, 2);
    z9 = Math.sqrt(w7 + w8);
  } else if (iant === 10) {
    z9 = w(W.W9) * w(W.W10);
  }
  return z9;
}

// ------------------------------------------------------------------ AZMAX / GAINORM
// AZMAX(iant,u,vmin1,vmax1,vm,rmax,vmax): returns [rmax, vmax]
function azmax(S, iant, u, vmin1, vmax1, vm, rmax, vmax) {
  let j = 0;
  for (const v of rdo(vmin1, vmax1, vm)) {
    const wi = gainrel(S, iant, u, v);
    if (wi < rmax) j = 0;
    else if (wi > rmax) { rmax = wi; vmax = v; }
    else {
      j = j + 1;
      rmax = wi;
      if (v !== vmax) vmax = v - j / 2.0 + 1.0;
    }
  }
  return [rmax, vmax];
}
function gainorm(S, iperf, iant, ifs) {
  const P = S.CCIRPARM;
  let u, v, z9, rmax;
  if (iant === 4 || (iant < 4 && ifs !== 0)) {
    if (iperf === 1) u = 0.0;
    else u = iant === 4 ? 45.0 : 5.0;
    rmax = 0;
    for (v of rdo(270, 450, 10)) {
      z9 = gainrel(S, iant, u, v);
      if (z9 > rmax) { rmax = z9; P.VMAX = v; }
    }
    P.Z6 = z9;
    [rmax, P.VMAX] = azmax(S, iant, u, P.VMAX - 10, P.VMAX + 10, 1, rmax, P.VMAX);
    if (iperf === 1) return;
  } else {
    P.VMAX = 0;
    if (iperf !== 0) {
      P.Z6 = gainrel(S, iant, 0, 0);
      return;
    }
  }
  v = P.VMAX;
  let wmx = 0;
  for (const uu of rdo(1, 90, 1)) {
    z9 = gainrel(S, iant, uu, v);
    if (z9 >= wmx) { wmx = z9; P.UMAX = uu; }
  }
  P.Z6 = wmx;
  if (ifs !== 0 || iant === 4) {
    u = P.UMAX;
    rmax = P.Z6;
    [rmax, P.VMAX] = azmax(S, iant, u, P.VMAX - 5.0, P.VMAX + 5.0, 1, rmax, P.VMAX);
    P.Z6 = rmax;
    if (P.VMAX >= 360) P.VMAX = P.VMAX - 360;
  }
}

// ------------------------------------------------------------------ ANTINIT2
// iperfJunk: ANTINIT2's local IPERF is never set for the isotrope and is
// passed (by reference) to GAINORM uninitialised.  Its stack slot holds
// whatever the previous call at that depth left: zero in point-to-point
// ANTCALC, nonzero in the area branch, where a formatted WRITE (libgfortran
// frames) immediately precedes the call.  Both behaviours are pinned by
// the exact-state fuzz.
export function antinit2(C, iperfJunk = 0) {
  const S = C.S, P = S.CCIRPARM, G = S.GENERAL, X = S.CROS, CC = S.CCPARM, U = S.SURF;
  const parm = P.PARM;
  const iant = nint(parm[2]);
  setmaxgain(C, parm[5]);
  if (!C.antinitOnce) {
    C.antinitOnce = true;
    S.FLOORC.FLOOR = 30.;
    G.P1 = 3.1415927;
    G.Q1 = G.P1 / 180;
    CC.UUST = 1.0;
    trigfun(S, CC.UUST);
  }
  let ifs = 0, iperf = 0;
  if (iant === 0) {
    P.UMAX = 0; P.VMAX = 0; P.Z6 = 1.; ifs = 0;
    gainorm(S, iperfJunk, iant, ifs);
    return;
  }
  if (iant === 11 || iant === 12) return;
  G.E1 = parm[3];
  G.S1 = parm[4];
  G.F1 = parm[5];
  G.D1 = 18000 * G.S1 / G.F1;
  G.RLAMBDA = 299.8 / G.F1;
  G.BETA = 2 * G.P1 / G.RLAMBDA;
  if (iant < 0 || iant > 10) throw new Error('In antinit2: iant out of range');
  const q1 = G.Q1;
  if (iant === 1) {
    X.R2 = parm[6]; X.R3 = parm[7];
    const fd = parm[8];
    X.H1 = parm[9];
    ifs = ftrunc(parm[10]);
    const sd = parm[11], ws = parm[12], wd = parm[13];
    P.UMAX = parm[14]; P.VMAX = parm[15]; P.Z6 = parm[17];
    const fr = G.F1 / fd;
    X.PFR = G.P1 * fr;
    X.P11 = X.PFR / 2.0;
    X.P11S = 8 * X.P11 * sd;
    X.CPFR = libm.cos(X.PFR);
    X.CP11 = libm.cos(X.P11);
    X.SL = libm.sin(ifs * q1);
    const fdx = ws / (wd * G.P1 * .001);
    const fdx1 = libm.log(fdx);
    const fdx2 = .048 * ws;
    X.FR1 = fdx1 * fdx2 * fr;
  } else if (iant === 2 || iant === 3) {
    X.R2 = parm[6]; X.R3 = parm[7];
    const fd = parm[8];
    X.H1 = parm[9];
    ifs = ftrunc(parm[10]);
    X.Q2 = parm[11];
    P.UMAX = parm[12]; P.VMAX = parm[13];
    const fr = G.F1 / fd;
    X.PFR = G.P1 * fr;
    X.P11 = X.PFR / 2.0;
    X.CPFR = libm.cos(X.PFR);
    X.CP11 = libm.cos(X.P11);
    X.SL = libm.sin(ifs * q1);
  } else if (iant === 4) {
    X.R2 = parm[6]; X.R3 = parm[7];
    const fd = parm[8];
    X.H1 = parm[9];
    ifs = ftrunc(parm[10]);
    P.UMAX = parm[11]; P.VMAX = parm[12];
    const fr = G.F1 / fd;
    X.PFR = G.P1 * fr;
    X.P11 = X.PFR / 2.0;
    X.CPFR = libm.cos(X.PFR);
    X.CP11 = libm.cos(X.P11);
    X.SL = libm.sin(ifs * q1);
  } else if (iant === 5 || iant === 6) {
    const nel = ftrunc(parm[6]);
    const rl1 = parm[7] / 2.0;
    const rlnel = parm[8] / 2.0;
    const dc = parm[9];
    X.H1 = parm[10];
    const hnel = parm[11];
    const z0 = parm[12];
    logparm(S, iant, nel, rlnel, rl1, hnel, X.H1, dc, z0);
    ifs = 0;
  } else if (iant === 7) {
    X.SL = parm[6] * G.BETA;
    X.H1 = parm[7] * G.BETA * 2;
    U.GAMMA = parm[8] * q1;
    U.SINTH = libm.sin(U.GAMMA);
    U.COSTH = libm.cos(U.GAMMA);
    ifs = 0;
  } else if (iant === 8 || iant === 9) {
    const fd = parm[6];
    X.H1 = parm[7];
    P.UMAX = parm[11]; P.VMAX = parm[12];
    const fr = G.F1 / fd;
    X.PFR = G.P1 * fr;
    X.P11 = X.PFR / 2.0;
    X.CP11 = libm.cos(X.P11);
    ifs = 0;
  } else if (iant === 10) {
    X.H1 = parm[6] * G.BETA;
    U.RO = parm[7] * G.BETA;
    let diam;
    if (U.RO > 0) { diam = parm[8]; U.RNUMB = parm[9]; } else { diam = 0; U.RNUMB = 0; }
    CC.AH1 = libm.sin(X.H1);
    CC.BH1 = libm.cos(X.H1);
    U.GAMMA = G.BETA * U.RNUMB * diam * .001;
    const phi = libm.atan(G.D1 / G.E1) - .5 * libm.atan(G.D1 / (G.E1 - 1));
    const epsr = libm.pow(powc(G.E1 - 1, 2) + powc(G.D1, 2), .25) / Math.sqrt(powc(G.E1, 2) + powc(G.D1, 2));
    U.EPQ = powc(epsr, 2);
    U.SINTH = epsr * libm.sin(phi);
    U.COSTH = epsr * libm.cos(phi);
    ifs = 0;
  }
  // label 2000
  iperf = 0;
  if (iant === 10) return;
  parmprec(S, iant, iperf);
  gainorm(S, iperf, iant, ifs);
}

// ------------------------------------------------------------------ CCIRGAIN
function ccirgain(C, iant, u, v, z6, giso) {
  const S = C.S, floor = S.FLOORC.FLOOR;
  let gain = giso;
  if (iant === 0) return gain;
  if (iant === 11) {
    let ielev = nint(u);
    if (ielev < 0) ielev = 0;
    if (ielev > 90) ielev = 90;
    return giso + S.CTYPE11G.GAIN_TYPE11[ielev + 1];
  }
  if (iant === 12) return curtain(C, v, u, z6)[0] + giso;
  const z9 = gainrel(S, iant, u, v);
  if (z6 === 0.) return -floor;
  const dgs = z9 / z6;
  let g9 = dgs <= .03162278 ? -30. : 20. * libm.log10(dgs);
  if (g9 < -floor) g9 = -floor;
  gain = g9 + gain;
  if (gain < -floor) gain = -floor;
  return gain;
}

// ------------------------------------------------------------------ CURTAIN (NTIA 87-215)
const IPHASE = [
  0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
  0, 0, 31, 31, 0, 77, 77, 109, 109, 0, 155, 155, 186, 186,
  0, 47, 56, 103, 0, 139, 185, 195, 242, 0, 278, 324, 334, 381,
  0, 47, 81, 128, 0, 200, 246, 281, 327, 0, 399, 446, 480, 527,
  0, 47, 105, 152, 0, 260, 306, 365, 411, 0, 519, 566, 624, 671,
  0, 47, 129, 176, 0, 318, 365, 447, 494, 0, 636, 683, 765, 812,
  0, 90, 152, 242, 0, 375, 465, 527, 617, 0, 750, 840, 903, 993,
  0, 90, 180, 270, 0, 444, 534, 624, 714, 0, 888, 978, 1068, 1158];
const IVMA = ['', '+000', '0+00', '00+0', '++00', '+0+0', '0++0', '+-00', '+0-0', '0+-0', '+++0', '++-0', '+-+0', '+--0', '++++', '++--'];

// returns [XMGN, GNORM(after)]
function curtain(C, AZIMD, ELEVD, GNORM) {
  const S = C.S, parm = S.CCIRPARM.PARM, AD = S.ANTDAT;
  const VofL = 299.79246, PI = 3.1415926, PIO2 = 1.570796326, D2R = .01745329251;
  AD.DFMHZ = parm[8];
  const wave = VofL / AD.DFMHZ;
  AD.NOSTAK = nint(parm[7]);
  AD.STKSPM = parm[12];
  if (AD.STKSPM < 0.) AD.STKSPM = -AD.STKSPM * wave;
  AD.NUMBAY = nint(parm[6]);
  AD.BAYSPM = parm[11];
  if (AD.BAYSPM < 0.) AD.BAYSPM = -AD.BAYSPM * wave;
  AD.DIPLNM = parm[9];
  if (AD.DIPLNM < 0.) AD.DIPLNM = -AD.DIPLNM * wave;
  AD.RRSPM = parm[13];
  if (AD.RRSPM < 0.) AD.RRSPM = -AD.RRSPM * wave;
  AD.STKHTM = parm[10];
  if (AD.STKHTM < 0.) AD.STKHTM = -AD.STKHTM * wave;
  const mode = nint(parm[14]);
  for (let I = 1; I <= 4; I++) {
    const ICHR = IVMA[mode][I - 1];
    const K = 2 * I - 1;
    const v = ICHR === '+' ? 1. : ICHR === '-' ? -1. : 0.;
    AD.STKRAT[K] = v;
    AD.STKRAT[K + 1] = v;
  }
  if (AD.NOSTAK < 8) for (let I = AD.NOSTAK + 1; I <= 8; I++) AD.STKRAT[I] = 0.;
  const ISLEW = nint(parm[15]);
  const KSLEW = ftrunc(Math.abs(ISLEW) / 4) + 1;
  for (let I = 1; I <= 14; I++) {
    const ph = IPHASE[(I - 1) + 14 * (KSLEW - 1)];
    AD.BAYPHS[I] = ISLEW < 0 ? ph : -ph;
  }
  AD.OFMHZ = parm[5];
  let IAZ = 0;
  let AZIM = AZIMD * D2R;
  if (Math.abs(AZIM) > PIO2 && Math.abs(AZIM) < 3. * PIO2) { AZIM = AZIM - sign(PI, AZIM); IAZ = 1; }
  let [XMGN, G2] = pattrn0(S, AZIM, ELEVD * D2R, GNORM);
  if (IAZ === 1) XMGN = XMGN - 20.;
  return [XMGN, G2];
}

function pattrn0(S, AZIM, ELEV, FACTOR) {
  const AD = S.ANTDAT, F = S.FWAVE;
  const PI = 3.1415926, VOFL = 299.79246, PI2 = 6.283185307, D2R = .01745329251;
  F.WAVE = VOFL / AD.OFMHZ;
  F.BETA = PI2 / F.WAVE;
  F.XH = AD.STKHTM * F.BETA;
  F.XB = F.BETA * AD.BAYSPM;
  const EL = AD.DIPLNM * F.BETA;
  F.EIL = EL / 2.0;
  F.CEIL = libm.cos(F.EIL);
  F.XR = AD.RRSPM * F.BETA;
  F.XS = AD.STKSPM * F.BETA;
  for (let Is = 1; Is <= AD.NOSTAK; Is++) {
    F.Z[Is] = F.XS * (Is - 1) + F.XH;
    F.C[Is] = AD.STKRAT[Is];
  }
  const ODRAT = D2R * AD.OFMHZ / AD.DFMHZ;
  const NBS = Math.abs(AD.NUMBAY);
  for (let Ib = 1; Ib <= NBS; Ib++) {
    F.PS[Ib] = ODRAT * AD.BAYPHS[Ib];
    F.R[Ib] = 1.;
    F.Y[Ib] = (Ib - 1) * F.XB;
  }
  F.Y[1] = 0.;
  if (FACTOR === -99999.) {
    const DINTGL = dbltrap(S);
    FACTOR = 4.0 * PI / DINTGL;
  }
  let XGN = -1000.;
  const XGAIN = f2(S, ELEV, AZIM);
  if (XGAIN !== 0.) XGN = 10. * libm.log10(Math.abs(XGAIN * FACTOR));
  return [XGN, FACTOR];
}

function dbltrap(S) {
  const D2R = .01745329251;
  const PHIZ = -90. * D2R;
  const PHIF = 90. * D2R;
  let TINT = 0.0;
  let T = 0.;
  for (let IP1 = 1; IP1 <= 91; IP1++) {
    let P = PHIZ + D2R;
    let PINT = 0.0;
    for (let J = 1; J <= 179; J++) { PINT = PINT + f2(S, T, P); P = P + D2R; }
    PINT = PINT * D2R;
    PINT = PINT + (D2R / 2.) * (f2(S, T, PHIF) + f2(S, T, PHIZ));
    if (IP1 === 1 || IP1 === 91) TINT = TINT + D2R * PINT * libm.cos(T) / 2.0;
    else TINT = TINT + D2R * PINT * libm.cos(T);
    T = T + D2R;
  }
  return TINT;
}

function f2(S, THETA, PHI) {
  const AD = S.ANTDAT, F = S.FWAVE;
  const CPHI = libm.cos(PHI), SPHI = libm.sin(PHI);
  const CTHETA = libm.cos(THETA), STHETA = libm.sin(THETA);
  const CPSI = CTHETA * SPHI;
  let SPSI2 = 1. - CPSI * CPSI;
  if (SPSI2 <= 1.0E-12) SPSI2 = 1.0E-12;
  const EF = (libm.cos(F.EIL * CPSI) - F.CEIL) / SPSI2;
  let FZPHR = 0., FYR = 0., FYI = 0.;
  const NBS = Math.abs(AD.NUMBAY);
  for (let I = 1; I <= NBS; I++) {
    const ARG = F.Y[I] * CPSI + F.PS[I];
    FYR = FYR + F.R[I] * libm.cos(ARG);
    FYI = FYI + F.R[I] * libm.sin(ARG);
  }
  const FX = libm.sin(F.XR * CTHETA * CPHI);
  for (let I = 1; I <= AD.NOSTAK; I++) FZPHR = FZPHR + F.C[I] * libm.sin(F.Z[I] * STHETA);
  const COF = STHETA * SPHI;
  const FZTHR = FZPHR * COF;
  FZPHR = FZPHR * CPHI;
  return EF * EF * FX * FX * (FYR * FYR + FYI * FYI) * (FZTHR * FZTHR + FZPHR * FZPHR);
}

// ------------------------------------------------------------------ ANTCAL
export function antcal(C, bmain, bazim, del) {
  const S = C.S, P = S.CCIRPARM, parm = P.PARM;
  const jant = nint(parm[2]);
  let gain = P.GISO;
  if (jant === 10) {
    let ielev = nint(del);
    if (ielev < 0) ielev = 0;
    if (ielev > 90) ielev = 90;
    if (ielev === 0) gain = -30.;
    else {
      const freq = parm[5];
      const ifreq = ftrunc(freq);
      const g = (e, f) => S.GAIN_10.GAIN10[e + 90 * (f - 1)];
      if (ifreq < 30) gain = g(ielev, ifreq - 1) + (freq - ifreq) * (g(ielev, ifreq) - g(ielev, ifreq - 1));
      else gain = g(ielev, 29);
    }
  } else if (jant === 11) {
    let ielev = nint(del);
    if (ielev < 0) ielev = 0;
    if (ielev > 90) ielev = 90;
    gain = gain + S.CTYPE11G.GAIN_TYPE11[ielev + 1];
  } else if (jant === 12) {
    let ofaz = bazim - bmain;
    if (ofaz < 0.) ofaz = ofaz + 360.;
    const freq = parm[5];
    const ifreq = ftrunc(freq);
    const gn = ifreq < 30 ? P.GAINMAXB[ifreq] + (freq - ifreq) * (P.GAINMAXB[ifreq + 1] - P.GAINMAXB[ifreq])
      : P.GAINMAXB[30];
    gain = curtain(C, ofaz, del, gn)[0];
    if (gain < -30.) gain = -30.;
  } else if (jant > 0) {
    let ofaz = bazim - bmain;
    if (ofaz < 0.) ofaz = ofaz + 360.;
    gain = ccirgain(C, jant, del, ofaz, P.Z6, P.GISO);
  }
  return gain;
}
