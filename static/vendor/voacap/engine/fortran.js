import * as libm from './libm.js';
// Fortran formatted I/O, reproducing gfortran (built with -fno-sign-zero).
//
//   fmt(spec, ...items)        -> array of output records (strings)
//   readFmt(record(s), spec)   -> array of values (formatted READ)
//   readList(lines, i, n)      -> list-directed READ of n values
//
// Output rounding is exact: values are expanded from their binary
// representation with BigInt and rounded half-to-even, as libgfortran does.
// (JS toFixed rounds exact ties upward, e.g. 0.125 -> "0.13"; gfortran
// gives "0.12".)

// ---------------------------------------------------------------- parsing

const cache = new Map();

export function parseFormat(spec) {
  let p = cache.get(spec);
  if (!p) {
    p = new Parser(spec).parse();
    cache.set(spec, p);
  }
  return p;
}

class Parser {
  constructor(s) {
    this.s = s.trim();
    this.i = 0;
  }
  parse() {
    if (this.s[0] !== '(') throw new FortranRuntimeError('format must start with (: ' + this.s);
    this.i = 1;
    const items = this.list(')');
    return { kind: 'group', rep: 1, items };
  }
  ws() {
    while (this.i < this.s.length && (this.s[this.i] === ' ' || this.s[this.i] === ',')) this.i++;
  }
  num() {
    const m = /^\d+/.exec(this.s.slice(this.i));
    if (!m) return null;
    this.i += m[0].length;
    return parseInt(m[0], 10);
  }
  list(close) {
    const out = [];
    for (;;) {
      this.ws();
      if (this.i >= this.s.length) throw new FortranRuntimeError('unterminated format ' + this.s);
      if (this.s[this.i] === close) { this.i++; return out; }
      out.push(this.item());
    }
  }
  item() {
    const s = this.s;
    if (s[this.i] === '/') { this.i++; return { kind: 'slash' }; }
    if (s[this.i] === ':') { this.i++; return { kind: 'colon' }; }
    if (s[this.i] === "'" || s[this.i] === '"') {
      const q = s[this.i++];
      let t = '';
      for (;;) {
        if (s[this.i] === q) {
          if (s[this.i + 1] === q) { t += q; this.i += 2; continue; }
          this.i++;
          break;
        }
        t += s[this.i++];
      }
      return { kind: 'lit', text: t };
    }
    let rep = this.num();
    const c = s[this.i];
    // a repeat count of 0 is only valid as a scale factor (0P): libgfortran
    // rejects the format at run time ("Expected P edit descriptor")
    if (rep === 0 && !/^\s*[pP]/.test(s.slice(this.i))) {
      throw new FortranRuntimeError('Expected P edit descriptor in format');
    }
    if (c === '(') {
      this.i++;
      return { kind: 'group', rep: rep ?? 1, items: this.list(')') };
    }
    const up = s.slice(this.i).toUpperCase();
    if (up[0] === 'H') { // nH hollerith
      this.i++;
      const t = s.slice(this.i, this.i + rep);
      this.i += rep;
      return { kind: 'lit', text: t };
    }
    if (up[0] === 'X') { this.i++; return { kind: 'x', n: rep ?? 1 }; }
    if (up.startsWith('TL')) { this.i += 2; return { kind: 'tl', n: this.num() }; }
    if (up.startsWith('TR')) { this.i += 2; return { kind: 'x', n: this.num() }; }
    if (up[0] === 'T') { this.i++; return { kind: 't', n: this.num() }; }
    if (up[0] === 'P') { this.i++; return { kind: 'p', n: rep ?? 0 }; }
    if (up.startsWith('BN') || up.startsWith('BZ')) { this.i += 2; return { kind: 'nop' }; }
    let code;
    if (up.startsWith('ES')) { code = 'ES'; this.i += 2; }
    else if (/^[IFEAGLD]/.test(up)) { code = up[0]; this.i++; }
    else throw new FortranRuntimeError('bad format at ' + s.slice(this.i));
    const w = this.num();
    let d = null, e = null;
    if (s[this.i] === '.') { this.i++; d = this.num(); }
    if ((code === 'E' || code === 'ES') && /[eE]/.test(s[this.i] || '')) { this.i++; e = this.num(); }
    const ed = { kind: 'data', code, w, d, e };
    return rep && rep > 1 ? { kind: 'group', rep, items: [ed], implicit: true } : ed;
  }
}

// Walk a format, yielding edit descriptors forever with reversion.  Each
// yielded value is {ed} or {newRecord:true}.  The caller stops when items run
// out (at the next data descriptor) or at the end of the format.
function* walk(fmt) {
  // reversion point: last top-level group (with its repeat), else whole format
  let revIdx = 0;
  fmt.items.forEach((it, k) => { if (it.kind === 'group' && !it.implicit) revIdx = k; });
  const hasTopGroup = fmt.items.some((it) => it.kind === 'group' && !it.implicit);
  function* items(list) {
    for (const it of list) {
      if (it.kind === 'group') {
        for (let r = 0; r < it.rep; r++) yield* items(it.items);
      } else yield it;
    }
  }
  yield* items(fmt.items);
  for (;;) {
    yield { kind: 'end' };              // end of format with items remaining
    yield { kind: 'slash' };
    yield* items(hasTopGroup ? fmt.items.slice(revIdx) : fmt.items);
  }
}

// ---------------------------------------------------------------- output

// exact decimal digits of |x| rounded half-even to `d` places -> BigInt
function scaledRound(x, d) {
  const [m, e] = decompose(Math.abs(x));      // |x| = m * 2^e, m BigInt
  let num = m * 10n ** BigInt(d);
  if (e >= 0) return num << BigInt(e);
  const sh = BigInt(-e);
  const q = num >> sh;
  const r = num - (q << sh);
  const half = 1n << (sh - 1n);
  if (r > half || (r === half && (q & 1n) === 1n)) return q + 1n;
  return q;
}

function decompose(x) {
  if (x === 0) return [0n, 0];
  const buf = new DataView(new ArrayBuffer(8));
  buf.setFloat64(0, x);
  const hi = buf.getUint32(0), lo = buf.getUint32(4);
  const exp = (hi >>> 20) & 0x7ff;
  let mant = (BigInt(hi & 0xfffff) << 32n) | BigInt(lo);
  if (exp === 0) return [mant, -1074];
  mant |= 1n << 52n;
  return [mant, exp - 1075];
}

function stars(w) { return '*'.repeat(w); }

// libgfortran's NaN/Infinity output (measured): Infinity if it fits, else Inf
function nonFinite(x, w) {
  if (Number.isNaN(x)) return w >= 3 || w === 0 ? 'NaN'.padStart(w) : stars(w);
  if (x > 0) return w >= 8 || w === 0 ? 'Infinity'.padStart(w) : w >= 3 ? 'Inf'.padStart(w) : stars(w);
  return w >= 9 || w === 0 ? '-Infinity'.padStart(w) : w >= 4 ? '-Inf'.padStart(w) : stars(w);
}

export function fmtF(x, w, d) {
  if (!Number.isFinite(x)) return nonFinite(x, w);
  const n = scaledRound(x, d);
  let s = n.toString();
  if (d > 0) {
    s = s.padStart(d + 1, '0');
    s = s.slice(0, s.length - d) + '.' + s.slice(s.length - d);
  } else s += '.';
  const neg = x < 0 && n !== 0n;                // -fno-sign-zero
  if (w === 0) return (neg ? '-' : '') + s;
  let out = (neg ? '-' : '') + s;
  if (out.length > w && s.startsWith('0.')) out = (neg ? '-' : '') + s.slice(1); // drop leading 0
  return out.length > w ? stars(w) : out.padStart(w);
}

// Ew.d (0.ddddE+xx) and ESw.d (d.dddE+xx); expo digits default 2 (3 if needed)
export function fmtE(x, w, d, e, scientific) {
  if (!Number.isFinite(x)) return nonFinite(x, w);
  const sig = scientific ? d + 1 : d;           // significant digits
  let n, ex;
  if (x === 0) { n = 0n; ex = scientific ? 0 : 0; }
  else {
    // find decimal exponent: x = 0.ddd * 10^ex (E) or d.ddd*10^ex (ES)
    ex = Math.floor(libm.log10(Math.abs(x))) + 1;  // so 10^(ex-1) <= |x| < 10^ex
    for (let pass = 0; pass < 3; pass++) {
      n = scaledRoundPow10(x, sig - ex);
      if (n >= 10n ** BigInt(sig)) { ex += 1; continue; }
      if (n < 10n ** BigInt(sig - 1)) { ex -= 1; continue; }
      break;
    }
    if (scientific) ex -= 1;
  }
  let digits = n.toString().padStart(sig, '0');
  let mant = scientific ? digits[0] + '.' + digits.slice(1) : '0.' + digits;
  const ae = Math.abs(ex);
  let es;
  if (e) {
    if (String(ae).length > e) return stars(w);
    es = (ex < 0 ? '-' : '+') + String(ae).padStart(e, '0');
  } else if (ae <= 99) es = 'E' + (ex < 0 ? '-' : '+') + String(ae).padStart(2, '0');
  else if (ae <= 999) es = (ex < 0 ? '-' : '+') + String(ae);
  else return stars(w);
  if (e) es = 'E' + es;
  const neg = x < 0 && n !== 0n;
  let out = (neg ? '-' : '') + mant + es;
  if (out.length > w && !scientific) out = (neg ? '-' : '') + mant.slice(1) + es;
  return out.length > w ? stars(w) : out.padStart(w);
}

// round |x| * 10^k to an integer, half-even, exactly
function scaledRoundPow10(x, k) {
  if (k >= 0) return scaledRound(x, k);
  const [m, e] = decompose(Math.abs(x));
  const den = 10n ** BigInt(-k);
  let num = m, dsh = den;
  if (e >= 0) num = m << BigInt(e);
  else dsh = den << BigInt(-e);
  const q = num / dsh, r = num - q * dsh;
  const twice = 2n * r;
  if (twice > dsh || (twice === dsh && (q & 1n) === 1n)) return q + 1n;
  return q;
}

// Iw and Iw.m (m = minimum digits, zero-filled; I w.0 of zero is blank)
export function fmtI(v, w, m) {
  const n = Math.trunc(v);
  let s;
  if (m == null) s = String(n);
  else if (m === 0 && n === 0) s = '';
  else s = (n < 0 ? '-' : '') + String(Math.abs(n)).padStart(m, '0');
  if (w === 0) return s;
  return s.length > w ? stars(w) : s.padStart(w);
}

function padL(s, w) { return s.length > w ? stars(w) : s.padStart(w); }

function fmtA(v, w) {
  const s = String(v);
  if (w == null) return s;
  return s.length >= w ? s.slice(0, w) : s.padStart(w);
}

// Write: returns an array of records.  `items` is a flat list of values.
export function fmt(spec, ...items) {
  const f = parseFormat(spec);
  const recs = [];
  let rec = [];       // array of chars
  let pos = 0;
  let k = 0;
  const put = (str) => {
    for (const ch of str) {
      while (rec.length < pos) rec.push(' ');
      rec[pos++] = ch;
    }
  };
  for (const ed of walk(f)) {
    if (ed.kind === 'end') {
      if (k >= items.length) break;
      continue;
    }
    if (ed.kind === 'data') {
      if (k >= items.length) break;
      const v = items[k++];
      const { code, w, d, e } = ed;
      // libgfortran checks item type against the edit descriptor and aborts
      // the program (the partial record is discarded)
      if (typeof v === 'string' ? code !== 'A' : code === 'A') {
        const want = code === 'A' ? 'CHARACTER' : code === 'I' ? 'INTEGER or UNSIGNED' : code === 'L' ? 'LOGICAL' : 'REAL';
        const err = new FortranRuntimeError(`Expected ${want} for item ${k} in formatted transfer, got ${typeof v === 'string' ? 'CHARACTER' : 'REAL'}`);
        err.records = recs.slice();        // records completed before the error are kept
        throw err;
      }
      if (code === 'I') put(fmtI(v, w, d));
      else if (code === 'F') put(fmtF(v, w, d));
      else if (code === 'E') put(fmtE(v, w, d, e, false));
      else if (code === 'ES') put(fmtE(v, w, d, e, true));
      else if (code === 'A') put(fmtA(v, w));
      else if (code === 'L') put(padL(v ? 'T' : 'F', w));
      else throw new Error('unsupported output edit ' + code);
    } else if (ed.kind === 'lit') put(ed.text);
    else if (ed.kind === 'x') pos += ed.n;
    else if (ed.kind === 't') pos = ed.n - 1;
    else if (ed.kind === 'tl') pos = Math.max(0, pos - ed.n);
    else if (ed.kind === 'slash') { recs.push(rec.join('')); rec = []; pos = 0; }
    else if (ed.kind === 'colon') { if (k >= items.length) break; }
  }
  recs.push(rec.join(''));
  return recs;
}

// ---------------------------------------------------------------- input

// Fortran numeric input field (BLANK='NULL': blanks ignored)
export function readFField(field, d) {
  const s = field.replace(/ /g, '');
  if (s === '' ) return 0;
  const m = /^([+-]?)(\d*)(\.(\d*))?(?:([EeDdQq]?)([+-]?\d+))?$/.exec(s);
  if (!m) throw new FortranRuntimeError('bad numeric field "' + field + '"');
  const sign = m[1] === '-' ? -1 : 1;
  let mant;
  if (m[3] !== undefined) mant = (m[2] || '0') + '.' + (m[4] || '');
  else {
    // implied decimal point: last d digits are the fraction
    const dig = (m[2] || '0').padStart(d + 1, '0');
    mant = d > 0 ? dig.slice(0, dig.length - d) + '.' + dig.slice(dig.length - d) : dig;
  }
  const expo = m[6] !== undefined ? m[6] : '0';
  return sign * Number(mant + 'e' + expo);
}

export function readIField(field) {
  const s = field.replace(/ /g, '');
  if (s === '') return 0;
  if (!/^[+-]?\d+$/.test(s)) throw new FortranRuntimeError('bad integer field "' + field + '"');
  return parseInt(s, 10);
}

// Formatted READ.  `src` is a string (one record, internal file) or a
// {lines, i} cursor (external file; advances i).  Returns array of values.
export function readFmt(src, spec, count) {
  const f = parseFormat(spec);
  const cursor = typeof src === 'string' ? { lines: [src], i: 0 } : src;
  let rec = cursor.lines[cursor.i] ?? '';
  rec = rec.replace(/\r$/, '');
  let pos = 0;
  const out = [];
  const want = count ?? Infinity;
  const field = (w) => {
    const t = rec.slice(pos, pos + w).padEnd(w);
    pos += w;
    return t;
  };
  for (const ed of walk(f)) {
    if (ed.kind === 'end') {
      if (out.length >= want || count == null) break;
      continue;
    }
    if (ed.kind === 'data') {
      if (out.length >= want) break;
      const { code, w, d } = ed;
      if (code === 'I') out.push(readIField(field(w)));
      else if (code === 'F' || code === 'E' || code === 'ES' || code === 'D' || code === 'G') out.push(readFField(field(w), d ?? 0));
      else if (code === 'A') out.push(w == null ? rec.slice(pos) : field(w));
      else throw new Error('unsupported input edit ' + code);
    } else if (ed.kind === 'x') pos += ed.n;
    else if (ed.kind === 't') pos = ed.n - 1;
    else if (ed.kind === 'tl') pos = Math.max(0, pos - ed.n);
    else if (ed.kind === 'lit') pos += ed.text.length;
    else if (ed.kind === 'slash') {
      cursor.i++;
      rec = (cursor.lines[cursor.i] ?? '').replace(/\r$/, '');
      pos = 0;
    }
  }
  cursor.i++;
  return out;
}

// List-directed READ of n values starting at cursor.i; consumes whole records.
export function readList(cursor, n) {
  const out = [];
  while (out.length < n) {
    if (cursor.i >= cursor.lines.length) throw new FortranRuntimeError('EOF in list-directed read');
    const line = cursor.lines[cursor.i++].replace(/\r$/, '');
    const toks = line.split(/[\s,]+/).filter((t) => t.length);
    for (const t of toks) {
      if (t === '/' || t.startsWith('/')) return out;
      if (out.length >= n) break;
      const rm = /^(\d+)\*(.*)$/.exec(t);
      if (rm) {
        for (let r = 0; r < +rm[1] && out.length < n; r++) out.push(rm[2] === '' ? null : listNum(rm[2]));
      } else out.push(listNum(t));
    }
  }
  return out;
}

function listNum(t) {
  const v = Number(t.replace(/[dDqQ]/, 'e'));
  if (Number.isNaN(v)) {
    // non-numeric token: Fortran would raise an error; callers read one value
    // per record from lines like "  0.00  [ 1] Max Gain" so only token 1 counts
    throw new FortranRuntimeError('bad list-directed value "' + t + '"');
  }
  return v;
}

// ---------------------------------------------------------------- intrinsics
// Fortran semantics that differ from the obvious JS spelling.
// NINT: half away from zero.  (Math.floor(x + 0.5) is wrong for
// 0.49999999999999994, where the addition itself rounds up to 1.)
// REAL -> default INTEGER as gfortran does it on arm64 (fcvtzs / fcvtas):
// NaN becomes 0 and out-of-range values saturate (measured, see NOTES.md).
const I32MAX = 2147483647, I32MIN = -2147483648;
const sat = (r) => (Number.isNaN(r) ? 0 : r > I32MAX ? I32MAX : r < I32MIN ? I32MIN : r);
export function nint(x) {
  const a = Math.abs(x), f = Math.floor(a);
  const r = a - f >= 0.5 ? f + 1 : f;   // a - f is exact
  return sat(x < 0 ? -r : r);
}
export const ftrunc = (x) => sat(Math.trunc(x));                 // INT(), IFIX(), real->int assignment
// SIGN(a,b): the oracle is built with -fno-sign-zero, under which gfortran's
// SIGN treats -0.0 as positive (F77 semantics).
export const sign = (a, b) => (b >= 0 ? Math.abs(a) : -Math.abs(a));
export const mod = (a, b) => a % b;                              // MOD (sign of a), reals and ints
export const idiv = (a, b) => Math.trunc(a / b);                 // integer division
export const alog10 = libm.log10;

// REAL ** INTEGER as gfortran evaluates it (__builtin_powi: binary
// exponentiation by repeated multiplication), not Math.pow.
export function ipow(x, n) {
  if (n === 0) return 1;
  if (n < 0) return 1 / ipow(x, -n);
  let r = 1, b = x, first = true;
  while (n > 0) {
    if (n & 1) { r = first ? b : r * b; first = false; }
    n >>= 1;
    if (n) b = b * b;
  }
  return r;
}

// REAL ** <integer constant>: gfortran expands constant powers at compile
// time into a multiplication chain from GCC's powi_table (trans-expr.c
// gfc_conv_powi), e.g. x**5 = (x*x*x)*(x*x), not the binary method above.
const POWI_TABLE = [0, 1, 1, 2, 2, 3, 3, 4, 4, 6, 5, 6, 6, 10, 7, 9,
  8, 16, 9, 16, 10, 12, 11, 13, 12, 17, 13, 18, 14, 24, 15, 26];
export function powc(x, n) {
  if (n === 0) return 1;
  if (n < 0) return 1 / powc(x, -n);
  if (n >= POWI_TABLE.length) throw new Error('powc: exponent table too small');
  const cache = [];
  cache[1] = x;
  const rec = (k) => {
    if (cache[k] !== undefined) return cache[k];
    const a = rec(POWI_TABLE[k]);
    const b = rec(k - POWI_TABLE[k]);
    return (cache[k] = a * b);
  };
  return rec(n);
}

// Fortran STOP: ends the whole process (later input files are never run).
export class FortranStop extends Error {}

// The Fortran would loop forever here (no output exists to match): raised
// instead of hanging, only once non-termination is certain.
export class FortranHang extends Error {}

// Fortran MAX/MIN (AMAX1, AMIN1, DMAX1, MAX0 ...) as gfortran computes them:
// NaN arguments are ignored (fmax/fmin), NaN only if every argument is NaN.
export function fmax(a, b, ...rest) {
  let r = Number.isNaN(a) ? b : Number.isNaN(b) ? a : (a > b ? a : b === 0 && a === 0 ? (Object.is(a, -0) ? b : a) : b);
  for (const c of rest) r = Number.isNaN(r) ? c : Number.isNaN(c) ? r : (c > r ? c : r);
  return r;
}
export function fmin(a, b, ...rest) {
  let r = Number.isNaN(a) ? b : Number.isNaN(b) ? a : (a < b ? a : b === 0 && a === 0 ? (Object.is(a, -0) ? a : b) : b);
  for (const c of rest) r = Number.isNaN(r) ? c : Number.isNaN(c) ? r : (c < r ? c : r);
  return r;
}

// A libgfortran runtime error (e.g. item/descriptor type mismatch): the
// process ends with exit 2; records already written stay in their files.
export class FortranRuntimeError extends Error {}

// Arithmetic IF:  IF (x) l1, l2, l3  ->  aif(x) = -1 / 0 / +1.  gfortran sends
// NaN to the THIRD label (measured), so NaN -> +1.
export const aif = (x) => (x < 0 ? -1 : x === 0 ? 0 : 1);
