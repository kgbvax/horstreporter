// Complex arithmetic with gfortran semantics (-fcx-fortran-rules,
// -ffp-contract=off).  Complex values are [re, im] pairs.
//   multiply: (ar*br - ai*bi, ar*bi + ai*br)
//   divide:   Smith's range-reduced algorithm, operation order as GCC's
//             expand_complex_div_wide (verified bit-identical vs gfortran)
//   cabs/csqrt: the exact oracle overrides libm with these same formulas
//               (tools/v8math/libm_override.c).
export const cx = (re, im = 0) => [re, im];
export const cadd = (a, b) => [a[0] + b[0], a[1] + b[1]];
export const csub = (a, b) => [a[0] - b[0], a[1] - b[1]];
export const cmul = (a, b) => [a[0] * b[0] - a[1] * b[1], a[0] * b[1] + a[1] * b[0]];
export const cmulr = (a, r) => [a[0] * r, a[1] * r];        // complex * real
export const cdivr = (a, r) => [a[0] / r, a[1] / r];        // complex / real
export const conjg = (a) => [a[0], -a[1]];
export const rsub = (r, a) => [r - a[0], -a[1]];            // real - complex
export const radd = (r, a) => [r + a[0], a[1]];             // real + complex
export function cdiv(a, b) {
  const [ar, ai] = a, [br, bi] = b;
  if (Math.abs(br) < Math.abs(bi)) {
    const ratio = br / bi;
    const div = br * ratio + bi;
    return [(ar * ratio + ai) / div, (ai * ratio - ar) / div];
  }
  const ratio = bi / br;
  const div = bi * ratio + br;
  return [(ai * ratio + ar) / div, (ai - ar * ratio) / div];
}
export const rdiv = (r, b) => cdiv([r, 0], b);              // real / complex
export const cabs = (a) => Math.sqrt(a[0] * a[0] + a[1] * a[1]);
export function csqrt(z) {
  const [a, b] = z;
  if (a === 0 && b === 0) return [0, b];
  const t = Math.sqrt((Math.abs(a) + cabs(z)) * 0.5);
  if (a >= 0) return [t, b / (2.0 * t)];
  return [Math.abs(b) / (2.0 * t), b < 0 || Object.is(b, -0) ? -t : t];
}
// z**2 for complex z (gfortran expands to z*z)
export const csq = (a) => cmul(a, a);
