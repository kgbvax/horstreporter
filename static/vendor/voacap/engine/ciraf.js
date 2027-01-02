// CIRAF zones: the ZONES card (decred.for label 810) turns a list of CIRAF
// zones/quadrants into test points from database/cirafp.911 (rdciraf.for,
// zones.for).  HFCIRAF/OUTCIRAF (the per-point run) live in area.js.
import { readFmt, fmt, FortranStop } from './fortran.js';

const lenchar = (s) => s.replace(/[ \0]+$/, '').length;

// rdCIRAF: read the 911 test points.  voacapl then opens database/cirafp.max,
// which it does not ship: the PAUSE that follows ends a run whose stdin is not
// a terminal.  The file's contents (CIRAF_LAT_MAX/_LON_MAX) are never used, so
// opts.cirafGo = true continues as if someone typed "go" (or the file existed).
export function rdciraf(C) {
  const CI = C.S.CCIRAF;
  CI.NCIRAF_TP = 911;
  for (let itp = 1; itp <= 911; itp++) {
    let [name, latd, ns, lond, ew] = readFmt(C.data.coeffs.ciraf[itp - 1], '(a4,i2,a1,i3,a1)', 5);
    if (ns === 'S') latd = -latd;
    if (ew === 'W') lond = -lond;
    CI.CIRAF[itp] = name;
    CI.CIRAF_LAT[itp] = latd;
    CI.CIRAF_LON[itp] = lond;
  }
  if (!C.cirafGo) throw new FortranStop('PAUSE Could not OPEN file ../DATABASE/CIRAFP.MAX');
}

// parse_zones: comma-separated items; returns the list of 4-character zones
export function parseZones(C, cirafz) {
  const zones = [];
  let tempz = cirafz.padEnd(30).slice(0, 30) + ' ';
  let nchz = lenchar(tempz);
  tempz = tempz.slice(0, nchz) + ',' + tempz.slice(nchz + 1);
  nchz = nchz + 1;
  let last = 1;
  for (let i = 2; i <= nchz; i++) {
    if (tempz[i - 1] !== ',') continue;
    pzones(tempz.slice(last - 1, i - 1), zones);
    last = i + 1;
  }
  // zones(100) in DECRED: more items overrun its neighbours
  if (zones.length > 100) C.ub.add('ZONES: more than 100 zones overruns DECRED zones(100)');
  return zones;
}

const isDigit = (c) => c >= '0' && c <= '9';

function pzones(alf, zones) {
  const nch = alf.length;
  if (alf.includes('-')) {                    // N-M: a range of whole zones
    const nums = ['  ', '  '], n = [0, 0];
    let inum = 1;
    for (const ich of alf) {
      if (isDigit(ich)) {
        n[inum - 1] = n[inum - 1] + 1;
        const nn = n[inum - 1];
        if (nn > 2) throw new FortranStop('CIRAF zone (in -) > 2 digits');
        nums[inum - 1] = nums[inum - 1].slice(0, nn - 1) + ich + nums[inum - 1].slice(nn);
      } else if (ich === '-') {
        inum = inum + 1;
        if (inum > 2) throw new FortranStop('CIRAF zone had more than 1 -.');
      } else throw new FortranStop('CIRAF zone (with -) had bad character.');
    }
    // (the Fortran tests n(inum), the second number's length, for both)
    for (let i = 1; i <= 2; i++) {
      const nn = n[inum - 1];
      if (nn === 1) nums[i - 1] = ' ' + nums[i - 1][0];
      else if (nn === 0) throw new FortranStop('CIRAF zone (with -) had no number');
    }
    const iz1 = readFmt(nums[0], '(i2)', 1)[0], iz2 = readFmt(nums[1], '(i2)', 1)[0];
    if (iz2 <= iz1) throw new FortranStop('CIRAF zone (with N-M) has N>M.');
    for (let iz = iz1; iz <= iz2; iz++) zones.push(fmt('(i2,2x)', iz)[0].padEnd(4));   // CHARACTER*4: blank-padded
  } else {                                     // a zone with an optional quadrant
    let numb = '  ', nnumb = 0, quad = '  ', nquad = 0;
    for (let i = 0; i < nch; i++) {
      const ich = alf[i];
      if (isDigit(ich)) {
        nnumb = nnumb + 1;
        if (nnumb > 2) throw new FortranStop('CIRAF zone > 2 digits');
        numb = numb.slice(0, nnumb - 1) + ich + numb.slice(nnumb);
      } else {
        nquad = nquad + 1;
        if (nquad > 2) throw new FortranStop('CIRAF quadrant > 2 characters');
        quad = quad.slice(0, nquad - 1) + ich + quad.slice(nquad);
      }
    }
    if (nnumb === 1) numb = ' ' + numb[0];
    else if (nnumb === 0) throw new FortranStop('CIRAF zone had no number');
    zones.push(numb + quad);
  }
}

// zones_to_TP: CIRAF zones -> indices of test points (into /cCIRAF_TP/)
export function zonesToTP(C, zones) {
  const CI = C.S.CCIRAF, T = C.S.CCIRAF_TP;
  const idx = [];
  for (const zone of zones) {
    const z = (k, l) => zone.slice(k - 1, l), c = (i, k, l) => CI.CIRAF[i].slice(k - 1, l);
    let match;
    if (z(3, 4) === '  ') match = (i) => z(1, 2) === c(i, 1, 2);                 // whole zone
    else if (z(4, 4) !== ' ') match = (i) => z(1, 4) === c(i, 1, 4);             // a quadrant
    else if (z(3, 3) === 'N' || z(3, 3) === 'S') match = (i) => z(1, 3) === c(i, 1, 3);   // N or S half
    else if (z(3, 3) === 'E' || z(3, 3) === 'W') match = (i) => z(1, 2) === c(i, 1, 2) && c(i, 4, 4) === z(3, 3);
    else throw new FortranStop('Should not get here in zone_to_TP.');
    for (let i = 1; i <= CI.NCIRAF_TP; i++) if (match(i)) idx.push(i);
  }
  // idx_TP(911) ends /cCIRAF_TP/: a repeated zone can write past it
  if (idx.length > 911) C.ub.add('ZONES: more than 911 test points overruns idx_TP(911)');
  T.NTP = idx.length;
  for (let k = 0; k < Math.min(idx.length, 911); k++) T.IDX_TP[k + 1] = idx[k];
  C.cirafIdx = idx;                            // (indices past 911 read beyond the block)
}
