// sin, cos, tan, asin, acos, atan, atan2, exp, log, log10 and pow: a
// line-for-line port of V8's src/base/ieee754.cc (fdlibm), so the engine gets
// the same bits on every platform.
//
// Why: Math.* is not specified to the last bit. node's own build of the same
// fdlibm code differs between platforms because the C compiler may fuse a
// multiply and an add into one FMA instruction (clang does on arm64 macOS;
// x86-64 has no FMA by default), and Math.pow is the platform libm's pow on
// some builds. The golden decks were bit-identical on a Mac and 29-46 of them
// failed on Linux. JavaScript never fuses, so this port answers exactly what
// ieee754.cc compiled with -ffp-contract=off answers, everywhere.
//
// The Fortran oracle is linked against that same C build (tools/v8math), so
// the golden files and this file agree by construction;
// tests/libm.test.mjs checks them bit for bit (tests/libm_golden.json,
// written by tools/v8math/libm_golden.py).
//
// fdlibm: Copyright (C) 1993 by Sun Microsystems, Inc. All rights reserved.
// Developed at SunSoft, a Sun Microsystems, Inc. business. Permission to use,
// copy, modify, and distribute this software is freely granted, provided
// that this notice is preserved. Modified by the V8 project authors.

// ------------------------------------------------------------ word access
const F = new Float64Array(1);
const I = new Int32Array(F.buffer);
const U = new Uint32Array(F.buffer);
const HI = new Uint8Array(new Uint16Array([1]).buffer)[0] === 1 ? 1 : 0;   // little-endian: high word is [1]
const LO = 1 - HI;
const getHigh = (d) => { F[0] = d; return I[HI]; };          // int32_t
const getHighU = (d) => { F[0] = d; return U[HI]; };         // uint32_t
const getLow = (d) => { F[0] = d; return U[LO]; };           // uint32_t
const insertWords = (hi, lo) => { I[HI] = hi | 0; U[LO] = lo >>> 0; return F[0]; };
const setHigh = (d, v) => { F[0] = d; I[HI] = v | 0; return F[0]; };
const setLow = (d, v) => { F[0] = d; U[LO] = v >>> 0; return F[0]; };

// scalbn with a single rounding (musl's method)
function scalbn(x, n) {
  let y = x;
  if (n > 1023) {
    y *= 8.98846567431158e307; n -= 1023;
    if (n > 1023) { y *= 8.98846567431158e307; n -= 1023; if (n > 1023) n = 1023; }
  } else if (n < -1022) {
    y *= 2.2250738585072014e-308 * 9007199254740992; n += 1022 - 53;
    if (n < -1022) { y *= 2.2250738585072014e-308 * 9007199254740992; n += 1022 - 53; if (n < -1022) n = -1022; }
  }
  return y * insertWords((0x3ff + n) << 20, 0);
}

// ------------------------------------------------------ __ieee754_rem_pio2
const two_over_pi = [
  0xA2F983, 0x6E4E44, 0x1529FC, 0x2757D1, 0xF534DD, 0xC0DB62, 0x95993C,
  0x439041, 0xFE5163, 0xABDEBB, 0xC561B7, 0x246E3A, 0x424DD2, 0xE00649,
  0x2EEA09, 0xD1921C, 0xFE1DEB, 0x1CB129, 0xA73EE8, 0x8235F5, 0x2EBB44,
  0x84E99C, 0x7026B4, 0x5F7E41, 0x3991D6, 0x398353, 0x39F49C, 0x845F8B,
  0xBDF928, 0x3B1FF8, 0x97FFDE, 0x05980F, 0xEF2F11, 0x8B5A0A, 0x6D1F6D,
  0x367ECF, 0x27CB09, 0xB74F46, 0x3F669E, 0x5FEA2D, 0x7527BA, 0xC7EBE5,
  0xF17B3D, 0x0739F7, 0x8A5292, 0xEA6BFB, 0x5FB11F, 0x8D5D08, 0x560330,
  0x46FC7B, 0x6BABF0, 0xCFBC20, 0x9AF436, 0x1DA9E3, 0x91615E, 0xE61B08,
  0x659985, 0x5F14A0, 0x68408D, 0xFFD880, 0x4D7327, 0x310606, 0x1556CA,
  0x73A8C9, 0x60E27B, 0xC08C6B,
];
const npio2_hw = [
  0x3FF921FB, 0x400921FB, 0x4012D97C, 0x401921FB, 0x401F6A7A, 0x4022D97C,
  0x4025FDBB, 0x402921FB, 0x402C463A, 0x402F6A7A, 0x4031475C, 0x4032D97C,
  0x40346B9C, 0x4035FDBB, 0x40378FDB, 0x403921FB, 0x403AB41B, 0x403C463A,
  0x403DD85A, 0x403F6A7A, 0x40407E4C, 0x4041475C, 0x4042106C, 0x4042D97C,
  0x4043A28C, 0x40446B9C, 0x404534AC, 0x4045FDBB, 0x4046C6CB, 0x40478FDB,
  0x404858EB, 0x404921FB,
];
const half = 5.00000000000000000000e-01;
const two24 = 1.67772160000000000000e+07;
const twon24 = 5.96046447753906250000e-08;
const invpio2 = 6.36619772367581382433e-01;
const pio2_1 = 1.57079632673412561417e+00;
const pio2_1t = 6.07710050650619224932e-11;
const pio2_2 = 6.07710050630396597660e-11;
const pio2_2t = 2.02226624879595063154e-21;
const pio2_3 = 2.02226624871116645580e-21;
const pio2_3t = 8.47842766036889956997e-32;

const Y = new Float64Array(2);          // y[0], y[1] of rem_pio2
const TX = new Float64Array(3);

function rem_pio2(x) {
  let z = 0, w, t, r, fn, i, j, n;
  const hx = getHigh(x);
  const ix = hx & 0x7FFFFFFF;
  if (ix <= 0x3FE921FB) { Y[0] = x; Y[1] = 0; return 0; }
  if (ix < 0x4002D97C) {
    if (hx > 0) {
      z = x - pio2_1;
      if (ix !== 0x3FF921FB) { Y[0] = z - pio2_1t; Y[1] = (z - Y[0]) - pio2_1t; }
      else { z -= pio2_2; Y[0] = z - pio2_2t; Y[1] = (z - Y[0]) - pio2_2t; }
      return 1;
    } else {
      z = x + pio2_1;
      if (ix !== 0x3FF921FB) { Y[0] = z + pio2_1t; Y[1] = (z - Y[0]) + pio2_1t; }
      else { z += pio2_2; Y[0] = z + pio2_2t; Y[1] = (z - Y[0]) + pio2_2t; }
      return -1;
    }
  }
  if (ix <= 0x413921FB) {
    t = Math.abs(x);
    n = (t * invpio2 + half) | 0;
    fn = n;
    r = t - fn * pio2_1;
    w = fn * pio2_1t;
    if (n < 32 && ix !== npio2_hw[n - 1]) {
      Y[0] = r - w;
    } else {
      j = ix >> 20;
      Y[0] = r - w;
      i = j - ((getHighU(Y[0]) >>> 20) & 0x7FF);
      if (i > 16) {
        t = r;
        w = fn * pio2_2;
        r = t - w;
        w = fn * pio2_2t - ((t - r) - w);
        Y[0] = r - w;
        i = j - ((getHighU(Y[0]) >>> 20) & 0x7FF);
        if (i > 49) {
          t = r;
          w = fn * pio2_3;
          r = t - w;
          w = fn * pio2_3t - ((t - r) - w);
          Y[0] = r - w;
        }
      }
    }
    Y[1] = (r - Y[0]) - w;
    if (hx < 0) { Y[0] = -Y[0]; Y[1] = -Y[1]; return -n; }
    return n;
  }
  if (ix >= 0x7FF00000) { Y[0] = Y[1] = x - x; return 0; }
  const low = getLow(x);
  const e0 = (ix >> 20) - 1046;
  z = insertWords((ix - (e0 << 20)) | 0, low);
  for (i = 0; i < 2; i++) { TX[i] = z | 0; z = (z - TX[i]) * two24; }
  TX[2] = z;
  let nx = 3;
  while (TX[nx - 1] === 0) nx--;
  n = kernel_rem_pio2(TX, Y, e0, nx, 2);
  if (hx < 0) { Y[0] = -Y[0]; Y[1] = -Y[1]; return -n; }
  return n;
}

// ------------------------------------------------------ __kernel_rem_pio2
const init_jk = [2, 3, 4, 6];
const PIo2 = [
  1.57079625129699707031e+00, 7.54978941586159635335e-08,
  5.39030252995776476554e-15, 3.28200341580791294123e-22,
  1.27065575308067607349e-29, 1.22933308981111328932e-36,
  2.73370053816464559624e-44, 2.16741683877804819444e-51,
];
const IQ = new Int32Array(20), FF = new Float64Array(20), FQ = new Float64Array(20), Q = new Float64Array(20);

function kernel_rem_pio2(x, y, e0, nx, prec) {
  const ipio2 = two_over_pi;
  let jz, jv, carry, n, i, j, k, m, q0, ih, z, fw;
  const jk = init_jk[prec], jp = jk;
  const jx = nx - 1;
  jv = ((e0 - 3) / 24) | 0;            // C division truncates toward zero
  if (jv < 0) jv = 0;
  q0 = e0 - 24 * (jv + 1);
  j = jv - jx;
  m = jx + jk;
  for (i = 0; i <= m; i++, j++) FF[i] = j < 0 ? 0 : ipio2[j];
  for (i = 0; i <= jk; i++) {
    for (j = 0, fw = 0.0; j <= jx; j++) fw += x[j] * FF[jx + i - j];
    Q[i] = fw;
  }
  jz = jk;
  for (;;) {                            // recompute:
    for (i = 0, j = jz, z = Q[jz]; j > 0; i++, j--) {
      fw = (twon24 * z) | 0;
      IQ[i] = (z - two24 * fw) | 0;
      z = Q[j - 1] + fw;
    }
    z = scalbn(z, q0);
    z -= 8.0 * Math.floor(z * 0.125);
    n = z | 0;
    z -= n;
    ih = 0;
    if (q0 > 0) {
      i = IQ[jz - 1] >> (24 - q0);
      n += i;
      IQ[jz - 1] -= i << (24 - q0);
      ih = IQ[jz - 1] >> (23 - q0);
    } else if (q0 === 0) {
      ih = IQ[jz - 1] >> 23;
    } else if (z >= 0.5) {
      ih = 2;
    }
    if (ih > 0) {
      n += 1;
      carry = 0;
      for (i = 0; i < jz; i++) {
        j = IQ[i];
        if (carry === 0) {
          if (j !== 0) { carry = 1; IQ[i] = 0x1000000 - j; }
        } else {
          IQ[i] = 0xFFFFFF - j;
        }
      }
      if (q0 > 0) {
        if (q0 === 1) IQ[jz - 1] &= 0x7FFFFF;
        else if (q0 === 2) IQ[jz - 1] &= 0x3FFFFF;
      }
      if (ih === 2) {
        z = 1.0 - z;
        if (carry !== 0) z -= scalbn(1.0, q0);
      }
    }
    if (z === 0) {
      j = 0;
      for (i = jz - 1; i >= jk; i--) j |= IQ[i];
      if (j === 0) {
        for (k = 1; jk >= k && IQ[jk - k] === 0; k++) { /* k = no. of terms needed */ }
        for (i = jz + 1; i <= jz + k; i++) {
          FF[jx + i] = ipio2[jv + i];
          for (j = 0, fw = 0.0; j <= jx; j++) fw += x[j] * FF[jx + i - j];
          Q[i] = fw;
        }
        jz += k;
        continue;                       // goto recompute
      }
    }
    break;
  }
  if (z === 0.0) {
    jz -= 1;
    q0 -= 24;
    while (IQ[jz] === 0) { jz--; q0 -= 24; }
  } else {
    z = scalbn(z, -q0);
    if (z >= two24) {
      fw = (twon24 * z) | 0;
      IQ[jz] = (z - two24 * fw) | 0;
      jz += 1;
      q0 += 24;
      IQ[jz] = fw;
    } else {
      IQ[jz] = z | 0;
    }
  }
  fw = scalbn(1.0, q0);
  for (i = jz; i >= 0; i--) { Q[i] = fw * IQ[i]; fw *= twon24; }
  for (i = jz; i >= 0; i--) {
    for (fw = 0.0, k = 0; k <= jp && k <= jz - i; k++) fw += PIo2[k] * Q[i + k];
    FQ[jz - i] = fw;
  }
  // prec 2 (the only one used): two-part result
  fw = 0.0;
  for (i = jz; i >= 0; i--) fw += FQ[i];
  y[0] = ih === 0 ? fw : -fw;
  fw = FQ[0] - fw;
  for (i = 1; i <= jz; i++) fw += FQ[i];
  y[1] = ih === 0 ? fw : -fw;
  return n & 7;
}

// ------------------------------------------------- __kernel_cos / sin / tan
const C1 = 4.16666666666666019037e-02, C2 = -1.38888888888741095749e-03,
  C3 = 2.48015872894767294178e-05, C4 = -2.75573143513906633035e-07,
  C5 = 2.08757232129817482790e-09, C6 = -1.13596475577881948265e-11;

function kernel_cos(x, y) {
  const ix = getHigh(x) & 0x7FFFFFFF;
  if (ix < 0x3E400000) {
    if ((x | 0) === 0) return 1.0;
  }
  const z = x * x;
  const r = z * (C1 + z * (C2 + z * (C3 + z * (C4 + z * (C5 + z * C6)))));
  if (ix < 0x3FD33333) return 1.0 - (0.5 * z - (z * r - x * y));
  const qx = ix > 0x3FE90000 ? 0.28125 : insertWords(ix - 0x00200000, 0);
  const iz = 0.5 * z - qx;
  const a = 1.0 - qx;
  return a - (iz - (z * r - x * y));
}

const S1 = -1.66666666666666324348e-01, S2 = 8.33333333332248946124e-03,
  S3 = -1.98412698298579493134e-04, S4 = 2.75573137070700676789e-06,
  S5 = -2.50507602534068634195e-08, S6 = 1.58969099521155010221e-10;

function kernel_sin(x, y, iy) {
  const ix = getHigh(x) & 0x7FFFFFFF;
  if (ix < 0x3E400000) {
    if ((x | 0) === 0) return x;
  }
  const z = x * x;
  const v = z * x;
  const r = S2 + z * (S3 + z * (S4 + z * (S5 + z * S6)));
  if (iy === 0) return x + v * (S1 + z * r);
  return x - ((z * (half * y - v * r) - y) - v * S1);
}

const T = [
  3.33333333333334091986e-01, 1.33333333333201242699e-01,
  5.39682539762260521377e-02, 2.18694882948595424599e-02,
  8.86323982359930005737e-03, 3.59207910759131235356e-03,
  1.45620945432529025516e-03, 5.88041240820264096874e-04,
  2.46463134818469906812e-04, 7.81794442939557092300e-05,
  7.14072491382608190305e-05, -1.85586374855275456654e-05,
  2.59073051863633712884e-05,
];
const pio4 = 7.85398163397448278999e-01, pio4lo = 3.06161699786838301793e-17;

function kernel_tan(x, y, iy) {
  let z, r, v, w, s;
  const hx = getHigh(x);
  const ix = hx & 0x7FFFFFFF;
  if (ix < 0x3E300000) {
    if ((x | 0) === 0) {
      const low = getLow(x);
      if (((ix | low) | (iy + 1)) === 0) return 1.0 / Math.abs(x);
      if (iy === 1) return x;
      z = w = x + y;
      z = setLow(z, 0);
      v = y - (z - x);
      let t, a;
      t = a = -1.0 / w;
      t = setLow(t, 0);
      s = 1.0 + t * z;
      return t + a * (s + t * v);
    }
  }
  if (ix >= 0x3FE59428) {
    if (hx < 0) { x = -x; y = -y; }
    z = pio4 - x;
    w = pio4lo - y;
    x = z + w;
    y = 0.0;
  }
  z = x * x;
  w = z * z;
  r = T[1] + w * (T[3] + w * (T[5] + w * (T[7] + w * (T[9] + w * T[11]))));
  v = z * (T[2] + w * (T[4] + w * (T[6] + w * (T[8] + w * (T[10] + w * T[12])))));
  s = z * x;
  r = y + z * (s * (r + v) + y);
  r += T[0] * s;
  w = x + r;
  if (ix >= 0x3FE59428) {
    v = iy;
    return (1 - ((hx >> 30) & 2)) * (v - 2.0 * (x - (w * w / (w + v) - r)));
  }
  if (iy === 1) return w;
  z = w;
  z = setLow(z, 0);
  v = r - (z - x);
  let t, a;
  t = a = -1.0 / w;
  t = setLow(t, 0);
  s = 1.0 + t * z;
  return t + a * (s + t * v);
}

// --------------------------------------------------------- sin, cos, tan
export function sin(x) {
  const ix = getHigh(x) & 0x7FFFFFFF;
  if (ix <= 0x3FE921FB) return kernel_sin(x, 0.0, 0);
  if (ix >= 0x7FF00000) return x - x;
  const n = rem_pio2(x);
  switch (n & 3) {
    case 0: return kernel_sin(Y[0], Y[1], 1);
    case 1: return kernel_cos(Y[0], Y[1]);
    case 2: return -kernel_sin(Y[0], Y[1], 1);
    default: return -kernel_cos(Y[0], Y[1]);
  }
}

export function cos(x) {
  const ix = getHigh(x) & 0x7FFFFFFF;
  if (ix <= 0x3FE921FB) return kernel_cos(x, 0.0);
  if (ix >= 0x7FF00000) return x - x;
  const n = rem_pio2(x);
  switch (n & 3) {
    case 0: return kernel_cos(Y[0], Y[1]);
    case 1: return -kernel_sin(Y[0], Y[1], 1);
    case 2: return -kernel_cos(Y[0], Y[1]);
    default: return kernel_sin(Y[0], Y[1], 1);
  }
}

export function tan(x) {
  const ix = getHigh(x) & 0x7FFFFFFF;
  if (ix <= 0x3FE921FB) return kernel_tan(x, 0.0, 1);
  if (ix >= 0x7FF00000) return x - x;
  const n = rem_pio2(x);
  return kernel_tan(Y[0], Y[1], 1 - ((n & 1) << 1));
}

// ------------------------------------------------------------ asin, acos
const pio2_hi = 1.57079632679489655800e+00, pio2_lo = 6.12323399573676603587e-17,
  pio4_hi = 7.85398163397448278999e-01, pi = 3.14159265358979311600e+00,
  pS0 = 1.66666666666666657415e-01, pS1 = -3.25565818622400915405e-01,
  pS2 = 2.01212532134862925881e-01, pS3 = -4.00555345006794114027e-02,
  pS4 = 7.91534994289814532176e-04, pS5 = 3.47933107596021167570e-05,
  qS1 = -2.40339491173441421878e+00, qS2 = 2.02094576023350569471e+00,
  qS3 = -6.88283971605453293030e-01, qS4 = 7.70381505559019352791e-02;

export function acos(x) {
  let z, p, q, r, w, s, c, df;
  const hx = getHigh(x);
  const ix = hx & 0x7FFFFFFF;
  if (ix >= 0x3FF00000) {
    const lx = getLow(x);
    if (((ix - 0x3FF00000) | lx) === 0) {
      if (hx > 0) return 0.0;
      return pi + 2.0 * pio2_lo;
    }
    return NaN;
  }
  if (ix < 0x3FE00000) {
    if (ix <= 0x3C600000) return pio2_hi + pio2_lo;
    z = x * x;
    p = z * (pS0 + z * (pS1 + z * (pS2 + z * (pS3 + z * (pS4 + z * pS5)))));
    q = 1.0 + z * (qS1 + z * (qS2 + z * (qS3 + z * qS4)));
    r = p / q;
    return pio2_hi - (x - (pio2_lo - x * r));
  } else if (hx < 0) {
    z = (1.0 + x) * 0.5;
    p = z * (pS0 + z * (pS1 + z * (pS2 + z * (pS3 + z * (pS4 + z * pS5)))));
    q = 1.0 + z * (qS1 + z * (qS2 + z * (qS3 + z * qS4)));
    s = Math.sqrt(z);
    r = p / q;
    w = r * s - pio2_lo;
    return pi - 2.0 * (s + w);
  }
  z = (1.0 - x) * 0.5;
  s = Math.sqrt(z);
  df = setLow(s, 0);
  c = (z - df * df) / (s + df);
  p = z * (pS0 + z * (pS1 + z * (pS2 + z * (pS3 + z * (pS4 + z * pS5)))));
  q = 1.0 + z * (qS1 + z * (qS2 + z * (qS3 + z * qS4)));
  r = p / q;
  w = r * s + c;
  return 2.0 * (df + w);
}

export function asin(x) {
  let t = 0, w, p, q, c, r, s;
  const hx = getHigh(x);
  const ix = hx & 0x7FFFFFFF;
  if (ix >= 0x3FF00000) {
    const lx = getLow(x);
    if (((ix - 0x3FF00000) | lx) === 0) return x * pio2_hi + x * pio2_lo;
    return NaN;
  } else if (ix < 0x3FE00000) {
    if (ix < 0x3E400000) {
      if (1.0e300 + x > 1.0) return x;
    } else {
      t = x * x;
    }
    p = t * (pS0 + t * (pS1 + t * (pS2 + t * (pS3 + t * (pS4 + t * pS5)))));
    q = 1.0 + t * (qS1 + t * (qS2 + t * (qS3 + t * qS4)));
    w = p / q;
    return x + x * w;
  }
  w = 1.0 - Math.abs(x);
  t = w * 0.5;
  p = t * (pS0 + t * (pS1 + t * (pS2 + t * (pS3 + t * (pS4 + t * pS5)))));
  q = 1.0 + t * (qS1 + t * (qS2 + t * (qS3 + t * qS4)));
  s = Math.sqrt(t);
  if (ix >= 0x3FEF3333) {
    w = p / q;
    t = pio2_hi - (2.0 * (s + s * w) - pio2_lo);
  } else {
    w = setLow(s, 0);
    c = (t - w * w) / (s + w);
    r = p / q;
    p = 2.0 * s * r - (pio2_lo - 2.0 * c);
    q = pio4_hi - 2.0 * w;
    t = pio4_hi - (p - q);
  }
  return hx > 0 ? t : -t;
}

// ----------------------------------------------------------- atan, atan2
const atanhi = [4.63647609000806093515e-01, 7.85398163397448278999e-01,
  9.82793723247329054082e-01, 1.57079632679489655800e+00];
const atanlo = [2.26987774529616870924e-17, 3.06161699786838301793e-17,
  1.39033110312309984516e-17, 6.12323399573676603587e-17];
const aT = [
  3.33333333333329318027e-01, -1.99999999998764832476e-01,
  1.42857142725034663711e-01, -1.11111104054623557880e-01,
  9.09088713343650656196e-02, -7.69187620504482999495e-02,
  6.66107313738753120669e-02, -5.83357013379057348645e-02,
  4.97687799461593236017e-02, -3.65315727442169155270e-02,
  1.62858201153657823623e-02,
];

export function atan(x) {
  let w, s1, s2, z, id;
  const hx = getHigh(x);
  const ix = hx & 0x7FFFFFFF;
  if (ix >= 0x44100000) {
    const low = getLow(x);
    if (ix > 0x7FF00000 || (ix === 0x7FF00000 && low !== 0)) return x + x;
    if (hx > 0) return atanhi[3] + atanlo[3];
    return -atanhi[3] - atanlo[3];
  }
  if (ix < 0x3FDC0000) {
    if (ix < 0x3E400000) {
      if (1.0e300 + x > 1.0) return x;
    }
    id = -1;
  } else {
    x = Math.abs(x);
    if (ix < 0x3FF30000) {
      if (ix < 0x3FE60000) { id = 0; x = (2.0 * x - 1.0) / (2.0 + x); }
      else { id = 1; x = (x - 1.0) / (x + 1.0); }
    } else if (ix < 0x40038000) { id = 2; x = (x - 1.5) / (1.0 + 1.5 * x); }
    else { id = 3; x = -1.0 / x; }
  }
  z = x * x;
  w = z * z;
  s1 = z * (aT[0] + w * (aT[2] + w * (aT[4] + w * (aT[6] + w * (aT[8] + w * aT[10])))));
  s2 = w * (aT[1] + w * (aT[3] + w * (aT[5] + w * (aT[7] + w * aT[9]))));
  if (id < 0) return x - x * (s1 + s2);
  z = atanhi[id] - ((x * (s1 + s2) - atanlo[id]) - x);
  return hx < 0 ? -z : z;
}

const tiny = 1.0e-300, pi_o_4 = 7.8539816339744827900E-01, pi_o_2 = 1.5707963267948965580E+00,
  pi_lo = 1.2246467991473531772E-16;

export function atan2(y, x) {
  let z;
  F[0] = x; const hx = I[HI], lx = U[LO];
  const ix = hx & 0x7FFFFFFF;
  F[0] = y; const hy = I[HI], ly = U[LO];
  const iy = hy & 0x7FFFFFFF;
  if ((ix | ((lx | -lx) >>> 31)) > 0x7FF00000 || (iy | ((ly | -ly) >>> 31)) > 0x7FF00000) return x + y;
  if ((((hx - 0x3FF00000) | 0) | lx) === 0) return atan(y);
  let m = ((hy >> 31) & 1) | ((hx >> 30) & 2);
  if ((iy | ly) === 0) {
    switch (m) {
      case 0: case 1: return y;
      case 2: return pi + tiny;
      default: return -pi - tiny;
    }
  }
  if ((ix | lx) === 0) return hy < 0 ? -pi_o_2 - tiny : pi_o_2 + tiny;
  if (ix === 0x7FF00000) {
    if (iy === 0x7FF00000) {
      switch (m) {
        case 0: return pi_o_4 + tiny;
        case 1: return -pi_o_4 - tiny;
        case 2: return 3.0 * pi_o_4 + tiny;
        default: return -3.0 * pi_o_4 - tiny;
      }
    } else {
      switch (m) {
        case 0: return 0.0;
        case 1: return -0.0;
        case 2: return pi + tiny;
        default: return -pi - tiny;
      }
    }
  }
  if (iy === 0x7FF00000) return hy < 0 ? -pi_o_2 - tiny : pi_o_2 + tiny;
  const k = (iy - ix) >> 20;
  if (k > 60) { z = pi_o_2 + 0.5 * pi_lo; m &= 1; }
  else if (hx < 0 && k < -60) z = 0.0;
  else z = atan(Math.abs(y / x));
  switch (m) {
    case 0: return z;
    case 1: return -z;
    case 2: return pi - (z - pi_lo);
    default: return (z - pi_lo) - pi;
  }
}

// ------------------------------------------------------------------- exp
const halF = [0.5, -0.5], o_threshold = 7.09782712893383973096e+02,
  u_threshold = -7.45133219101941108420e+02,
  ln2HI = [6.93147180369123816490e-01, -6.93147180369123816490e-01],
  ln2LO = [1.90821492927058770002e-10, -1.90821492927058770002e-10],
  invln2 = 1.44269504088896338700e+00,
  P1 = 1.66666666666666019037e-01, P2 = -2.77777777770155933842e-03,
  P3 = 6.61375632143793436117e-05, P4 = -1.65339022054652515390e-06,
  P5 = 4.13813679705723846039e-08, E = 2.718281828459045,
  twom1000 = 9.33263618503218878990e-302, two1023 = 8.988465674311579539e307;

export function exp(x) {
  let y, hi = 0.0, lo = 0.0, c, t, twopk, k = 0;
  let hx = getHighU(x);
  const xsb = (hx >>> 31) & 1;
  hx &= 0x7FFFFFFF;
  if (hx >= 0x40862E42) {
    if (hx >= 0x7FF00000) {
      const lx = getLow(x);
      if (((hx & 0xFFFFF) | lx) !== 0) return x + x;
      return xsb === 0 ? x : 0.0;
    }
    if (x > o_threshold) return 1.0e300 * 1.0e300;
    if (x < u_threshold) return twom1000 * twom1000;
  }
  if (hx > 0x3FD62E42) {
    if (hx < 0x3FF0A2B2) {
      if (x === 1.0) return E;
      hi = x - ln2HI[xsb];
      lo = ln2LO[xsb];
      k = 1 - xsb - xsb;
    } else {
      k = (invln2 * x + halF[xsb]) | 0;
      t = k;
      hi = x - t * ln2HI[0];
      lo = t * ln2LO[0];
    }
    x = hi - lo;
  } else if (hx < 0x3E300000) {
    if (1.0e300 + x > 1.0) return 1.0 + x;
  } else {
    k = 0;
  }
  t = x * x;
  if (k >= -1021) twopk = insertWords((0x3FF00000 + (k << 20)) | 0, 0);
  else twopk = insertWords((0x3FF00000 + ((k + 1000) << 20)) | 0, 0);
  c = x - t * (P1 + t * (P2 + t * (P3 + t * (P4 + t * P5))));
  if (k === 0) return 1.0 - ((x * c) / (c - 2.0) - x);
  y = 1.0 - ((lo - (x * c) / (2.0 - c)) - hi);
  if (k >= -1021) {
    if (k === 1024) return y * 2.0 * two1023;
    return y * twopk;
  }
  return y * twopk * twom1000;
}

// ------------------------------------------------------------- log, log10
const ln2_hi = 6.93147180369123816490e-01, ln2_lo = 1.90821492927058770002e-10,
  two54 = 1.80143985094819840000e+16,
  Lg1 = 6.666666666666735130e-01, Lg2 = 3.999999999940941908e-01,
  Lg3 = 2.857142874366239149e-01, Lg4 = 2.222219843214978396e-01,
  Lg5 = 1.818357216161805012e-01, Lg6 = 1.531383769920937332e-01,
  Lg7 = 1.479819860511658591e-01;

export function log(x) {
  let hfsq, f, s, z, R, w, t1, t2, dk, i, j, k = 0;
  F[0] = x; let hx = I[HI]; const lx = U[LO];
  if (hx < 0x00100000) {
    if (((hx & 0x7FFFFFFF) | lx) === 0) return -Infinity;
    if (hx < 0) return NaN;
    k -= 54;
    x *= two54;
    hx = getHigh(x);
  }
  if (hx >= 0x7FF00000) return x + x;
  k += (hx >> 20) - 1023;
  hx &= 0x000FFFFF;
  i = (hx + 0x95F64) & 0x100000;
  x = setHigh(x, hx | (i ^ 0x3FF00000));
  k += i >> 20;
  f = x - 1.0;
  if ((0x000FFFFF & (2 + hx)) < 3) {
    if (f === 0) {
      if (k === 0) return 0;
      dk = k;
      return dk * ln2_hi + dk * ln2_lo;
    }
    R = f * f * (0.5 - 0.33333333333333333 * f);
    if (k === 0) return f - R;
    dk = k;
    return dk * ln2_hi - ((R - dk * ln2_lo) - f);
  }
  s = f / (2.0 + f);
  dk = k;
  z = s * s;
  i = hx - 0x6147A;
  w = z * z;
  j = 0x6B851 - hx;
  t1 = w * (Lg2 + w * (Lg4 + w * Lg6));
  t2 = z * (Lg1 + w * (Lg3 + w * (Lg5 + w * Lg7)));
  i |= j;
  R = t2 + t1;
  if (i > 0) {
    hfsq = 0.5 * f * f;
    if (k === 0) return f - (hfsq - s * (hfsq + R));
    return dk * ln2_hi - ((hfsq - (s * (hfsq + R) + dk * ln2_lo)) - f);
  }
  if (k === 0) return f - s * (f - R);
  return dk * ln2_hi - ((s * (f - R) - dk * ln2_lo) - f);
}

const ivln10 = 4.34294481903251816668e-01, log10_2hi = 3.01029995663611771306e-01,
  log10_2lo = 3.69423907715893078616e-13;

export function log10(x) {
  let k = 0;
  F[0] = x; let hx = I[HI], lx = U[LO];
  if (hx < 0x00100000) {
    if (((hx & 0x7FFFFFFF) | lx) === 0) return -Infinity;
    if (hx < 0) return NaN;
    k -= 54;
    x *= two54;
    F[0] = x; hx = I[HI]; lx = U[LO];
  }
  if (hx >= 0x7FF00000) return x + x;
  if (hx === 0x3FF00000 && lx === 0) return 0.0;
  k += (hx >> 20) - 1023;
  const i = (k >>> 31) & 1;              // (k & 0x80000000) >> 31, unsigned in C
  hx = (hx & 0x000FFFFF) | ((0x3FF - i) << 20);
  const y = k + i;
  x = insertWords(hx, lx);
  const z = y * log10_2lo + ivln10 * log(x);
  return z + y * log10_2hi;
}

// ------------------------------------------------------- pow (legacy::pow)
const bp = [1.0, 1.5], dp_h = [0.0, 5.84962487220764160156e-01],
  dp_l = [0.0, 1.35003920212974897128e-08], two53 = 9007199254740992.0,
  huge = 1.0e300,
  L1 = 5.99999999999994648725e-01, L2 = 4.28571428578550184252e-01,
  L3 = 3.33333329818377432918e-01, L4 = 2.72728123808534006489e-01,
  L5 = 2.30660745775561754067e-01, L6 = 2.06975017800338417784e-01,
  lg2 = 6.93147180559945286227e-01, lg2_h = 6.93147182464599609375e-01,
  lg2_l = -1.90465429995776804525e-09, ovt = 8.0085662595372944372e-0017,
  cp = 9.61796693925975554329e-01, cp_h = 9.61796700954437255859e-01,
  cp_l = -7.02846165095275826516e-09, ivln2 = 1.44269504088896338700e+00,
  ivln2_h = 1.44269502162933349609e+00, ivln2_l = 1.92596299112661746887e-08;

export function pow(x, y) {
  let z, ax, z_h, z_l, p_h, p_l, y1, t1, t2, r, s, t, u, v, w, i, j, k, yisint, n;
  F[0] = x; const hx = I[HI], lx = U[LO];
  F[0] = y; const hy = I[HI], ly = U[LO];
  let ix = hx & 0x7fffffff;
  const iy = hy & 0x7fffffff;

  if ((iy | ly) === 0) return 1.0;
  if (ix > 0x7ff00000 || (ix === 0x7ff00000 && lx !== 0) || iy > 0x7ff00000 || (iy === 0x7ff00000 && ly !== 0)) return x + y;

  yisint = 0;
  if (hx < 0) {
    if (iy >= 0x43400000) {
      yisint = 2;
    } else if (iy >= 0x3ff00000) {
      k = (iy >> 20) - 0x3ff;
      if (k > 20) {
        j = ly >>> (52 - k);
        if (((j << (52 - k)) | 0) === (ly | 0)) yisint = 2 - (j & 1);
      } else if (ly === 0) {
        j = iy >> (20 - k);
        if ((j << (20 - k)) === iy) yisint = 2 - (j & 1);
      }
    }
  }

  if (ly === 0) {
    if (iy === 0x7ff00000) {
      if (((ix - 0x3ff00000) | lx) === 0) return y - y;
      if (ix >= 0x3ff00000) return hy >= 0 ? y : 0.0;
      return hy < 0 ? -y : 0.0;
    }
    if (iy === 0x3ff00000) return hy < 0 ? 1.0 / x : x;
    if (hy === 0x40000000) return x * x;
    if (hy === 0x3fe00000) {
      if (hx >= 0) return Math.sqrt(x);
    }
  }

  ax = Math.abs(x);
  if (lx === 0) {
    if (ix === 0x7ff00000 || ix === 0 || ix === 0x3ff00000) {
      z = ax;
      if (hy < 0) z = 1.0 / z;
      if (hx < 0) {
        if (((ix - 0x3ff00000) | yisint) === 0) z = NaN;
        else if (yisint === 1) z = -z;
      }
      return z;
    }
  }

  n = (hx >> 31) + 1;
  if ((n | yisint) === 0) return NaN;
  s = 1.0;
  if ((n | (yisint - 1)) === 0) s = -1.0;

  if (iy > 0x41e00000) {
    if (iy > 0x43f00000) {
      if (ix <= 0x3fefffff) return hy < 0 ? huge * huge : tiny * tiny;
      if (ix >= 0x3ff00000) return hy > 0 ? huge * huge : tiny * tiny;
    }
    if (ix < 0x3fefffff) return hy < 0 ? s * huge * huge : s * tiny * tiny;
    if (ix > 0x3ff00000) return hy > 0 ? s * huge * huge : s * tiny * tiny;
    t = ax - 1.0;
    w = (t * t) * (0.5 - t * (0.3333333333333333333333 - t * 0.25));
    u = ivln2_h * t;
    v = t * ivln2_l - w * ivln2;
    t1 = u + v;
    t1 = setLow(t1, 0);
    t2 = v - (t1 - u);
  } else {
    let ss, s2, s_h, s_l, t_h, t_l;
    n = 0;
    if (ix < 0x00100000) {
      ax *= two53;
      n -= 53;
      ix = getHigh(ax);
    }
    n += (ix >> 20) - 0x3ff;
    j = ix & 0x000fffff;
    ix = j | 0x3ff00000;
    if (j <= 0x3988E) k = 0;
    else if (j < 0xBB67A) k = 1;
    else { k = 0; n += 1; ix -= 0x00100000; }
    ax = setHigh(ax, ix);

    u = ax - bp[k];
    v = 1.0 / (ax + bp[k]);
    ss = u * v;
    s_h = setLow(ss, 0);
    t_h = insertWords(((ix >> 1) | 0x20000000) + 0x00080000 + (k << 18), 0);
    t_l = ax - (t_h - bp[k]);
    s_l = v * ((u - s_h * t_h) - s_h * t_l);
    s2 = ss * ss;
    r = s2 * s2 * (L1 + s2 * (L2 + s2 * (L3 + s2 * (L4 + s2 * (L5 + s2 * L6)))));
    r += s_l * (s_h + ss);
    s2 = s_h * s_h;
    t_h = 3.0 + s2 + r;
    t_h = setLow(t_h, 0);
    t_l = r - ((t_h - 3.0) - s2);
    u = s_h * t_h;
    v = s_l * t_h + t_l * ss;
    p_h = u + v;
    p_h = setLow(p_h, 0);
    p_l = v - (p_h - u);
    z_h = cp_h * p_h;
    z_l = cp_l * p_h + p_l * cp + dp_l[k];
    t = n;
    t1 = ((z_h + z_l) + dp_h[k]) + t;
    t1 = setLow(t1, 0);
    t2 = z_l - (((t1 - t) - dp_h[k]) - z_h);
  }

  y1 = setLow(y, 0);
  p_l = (y - y1) * t1 + y * t2;
  p_h = y1 * t1;
  z = p_l + p_h;
  F[0] = z; j = I[HI]; i = I[LO];
  if (j >= 0x40900000) {
    if (((j - 0x40900000) | i) !== 0) return s * huge * huge;
    if (p_l + ovt > z - p_h) return s * huge * huge;
  } else if ((j & 0x7fffffff) >= 0x4090cc00) {
    if ((((j - 0xc090cc00) | 0) | i) !== 0) return s * tiny * tiny;
    if (p_l <= z - p_h) return s * tiny * tiny;
  }
  i = j & 0x7fffffff;
  k = (i >> 20) - 0x3ff;
  n = 0;
  if (i > 0x3fe00000) {
    n = (j + (0x00100000 >> (k + 1))) | 0;
    k = ((n & 0x7fffffff) >> 20) - 0x3ff;
    t = insertWords(n & ~(0x000fffff >> k), 0);
    n = ((n & 0x000fffff) | 0x00100000) >> (20 - k);
    if (j < 0) n = -n;
    p_h -= t;
  }
  t = p_l + p_h;
  t = setLow(t, 0);
  u = t * lg2_h;
  v = (p_l - (t - p_h)) * lg2 + t * lg2_l;
  z = u + v;
  w = v - (z - u);
  t = z * z;
  t1 = z - t * (P1 + t * (P2 + t * (P3 + t * (P4 + t * P5))));
  r = (z * t1) / ((t1 - 2.0) - (w + z * w));
  z = 1.0 - (r - z);
  j = getHigh(z);
  j = (j + (n << 20)) | 0;
  if ((j >> 20) <= 0) z = scalbn(z, n);
  else z = setHigh(z, (getHigh(z) + (n << 20)) | 0);
  return s * z;
}
