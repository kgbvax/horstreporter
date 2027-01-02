// Antenna gain tables: ANTCALC (voacapw/antcalc.for) and the antenna
// library (wp10dwin/*.for).  ANTCALC computes, for each ANTENNA card, gains
// at 30 frequencies x 91 elevation angles toward the other terminal and
// writes them to gainNN.dat as F7.3 text; DECRED reads them back.  The port
// writes and re-reads the same text so the model sees the same 0.001 dB
// rounding.
import { fmt, readFmt, readList, nint, ftrunc } from './fortran.js';
import { unit } from './input.js';
import { antinit2, antcal } from './ccir.js';
import { ioninit, iongain } from './ioncap.js';
import { mufesint, mufesgan } from './mufes.js';
import * as libm from './libm.js';

// ------------------------------------------------------------- DAZEL0
// Great-circle azimuth (deg) and distance (km); double precision in Fortran.
export function dazel0(ZTLAT, ZTLON, ZRLAT, ZRLON) {
  const RERTH = 6370.0, DTOR = 0.01745329252, RTOD = 57.29577951;
  const ZTHT = 0., ZRHT = 0.;
  let TLATS = ZTLAT, TLONS = ZTLON, THTS = ZTHT * 1.0E-3;
  let RLATS = ZRLAT, RLONS = ZRLON, RHTS = ZRHT * 1.0E-3;
  if (TLATS <= -90.) TLATS = -89.999;
  if (TLATS >= 90.) TLATS = 89.999;
  if (RLATS <= -90.) RLATS = -89.999;
  if (RLATS >= 90.) RLATS = 89.999;
  if (Math.abs(Math.abs(TLONS - RLONS) - 180.) <= .001 && Math.abs(TLATS + RLATS) <= .002) {
    RLATS = RLATS + .1;
    if (RLATS >= 90.) RLATS = 89.9;
  }
  const DELAT = RLATS - TLATS;
  const ADLAT = Math.abs(DELAT);
  let DELON = RLONS - TLONS;
  if (DELON - (-180.0) < 0) {
    do { DELON = DELON + 360.0; } while (DELON - (-180.0) < 0);
  } else {
    while (DELON - 180.0 > 0) DELON = DELON - 360.0;
  }
  const ADLON = Math.abs(DELON);
  const DELHT = RHTS - THTS;
  let ZTAZ, GC;
  if (ADLON - 1.0E-5 <= 0) {
    if (ADLAT - 1.0E-5 <= 0) return { az: 0.0, dgc: 0.0 };
    ZTAZ = DELAT - 0.0 <= 0 ? 180.0 : 0.0;
    GC = ADLAT * DTOR;
  } else {
    let WLAT, ELAT;
    if (DELON - 0.0 <= 0) { WLAT = RLATS * DTOR; ELAT = TLATS * DTOR; }
    else { WLAT = TLATS * DTOR; ELAT = RLATS * DTOR; }
    let SDLAT = libm.sin(0.5 * ADLAT * DTOR);
    const SDLON = libm.sin(0.5 * ADLON * DTOR);
    const SADLN = libm.sin(ADLON * DTOR);
    const CWLAT = libm.cos(WLAT);
    const CELAT = libm.cos(ELAT);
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
    ZTAZ = DELON - 0.0 <= 0 ? EAZ : WAZ;
    const CGC = 1.0 - P;
    GC = libm.atan2(SGC, CGC);
    void DELHT;
  }
  return { az: ZTAZ, dgc: GC * RERTH };
}

// ------------------------------------------------------------- READANT
// Reads antennas/<file>; sets CCIRPARM (parm, modegain, gainmax...), type-11
// table, design frequency.  Returns description.
export function readant(C, filename) {
  const S = C.S, P = S.CCIRPARM;
  const alf = filename.replace(/ /g, '');           // RBLANKC removes ALL blanks
  const nch = alf.length;
  if (nch <= 2 || alf[nch - 1] === '/') {
    P.PARM[1] = 0; P.PARM[2] = 0;
    P.MODEGAIN = 0;
    S.DESIGNFREQ.FREQDESIGN = 0.;
    return '0 dB gain';
  }
  const text = C.data.antennas[alf];
  if (text == null) throw new Error('Error OPENing antenna file=' + alf);
  const u = unit(text.split('\n'));
  const description = (u.lines[u.i++] ?? '').replace(/\r$/, '').padEnd(70).slice(0, 70);
  const n = ftrunc(readList(u, 1)[0]);
  for (let i = 1; i <= n; i++) P.PARM[i] = readList(u, 1)[0];
  for (let i = n + 1; i <= 20; i++) P.PARM[i] = 0.;
  const jant = nint(P.PARM[2]);
  P.MODEGAIN = 0;
  if ((jant >= 1 && jant <= 4) || jant === 8 || jant === 9) {
    P.MODEGAIN = 1;
    const a = readList(u, 3), b = readList(u, 3);
    // GAINMAX(3,2)
    for (let i = 1; i <= 3; i++) { P.GAINMAX[i] = a[i - 1]; P.GAINMAX[i + 3] = b[i - 1]; }
  } else if (jant >= 5 && jant <= 7) {
    P.MODEGAIN = 2;
    const v = readFmt(u, '(10x,10f6.2)', 30);
    for (let i = 1; i <= 30; i++) P.GAINMAXB[i] = v[i - 1];
  } else if (jant === 10) {
    P.MODEGAIN = 2;
    for (let ifreq = 2; ifreq <= 30; ifreq++) {
      const v = readFmt(u, '(10x,f6.2,(t19,10f6.2))', 91);
      P.GAINMAXB[ifreq] = v[0];
      for (let e = 1; e <= 90; e++) S.GAIN_10.GAIN10[e + 90 * (ifreq - 2)] = v[e];
    }
  } else if (jant === 11) {
    const v = readList(u, 91);
    for (let i = 1; i <= 91; i++) S.CTYPE11G.GAIN_TYPE11[i] = v[i - 1];
  } else if (jant === 12) {
    P.MODEGAIN = 3;
    try {
      const v = readFmt(u, '(10x,5f10.3)', 30);
      for (let i = 1; i <= 30; i++) P.GAINMAXB[i] = v[i - 1];
    } catch (e) {
      for (let i = 1; i <= 30; i++) P.GAINMAXB[i] = -99999.;
    }
  } else if (jant === 13) {        // 360 x 91 gain table (scratch file type13.tmp)
    C.type13 = [];
    for (let iang = 0; iang <= 359; iang++) {
      const v = readFmt(u, '(9x,10f7.3)', 91);
      C.type13[iang + 1] = Float64Array.from([0, ...v]);
      // READANT: EQUIVALENCE (gains, gain_type11) -- every row lands in /CTYPE11G/
      for (let i = 1; i <= 91; i++) S.CTYPE11G.GAIN_TYPE11[i] = v[i - 1];
    }
  } else if (jant === 14) {        // 30 x (eff + 91 gains) (scratch file type14.tmp)
    C.type14 = [];
    for (let ifreq = 1; ifreq <= 30; ifreq++) {
      const v = readFmt(u, '(2x,f6.1,(t10,10f7.3))', 92);
      C.type14[ifreq] = { eff: v[0], gains: Float64Array.from([0, ...v.slice(1)]) };
      for (let i = 1; i <= 91; i++) S.CTYPE11G.GAIN_TYPE11[i] = v[i];   // EQUIVALENCE, as above
    }
  }
  S.DESIGNFREQ.FREQDESIGN = 0.;
  return description;
}

export function antmodel(iant, gain) {
  if (iant === 0) return fmt('(1h+,f5.1,4h dBi)', gain)[0];
  if (iant >= 1 && iant <= 10) return fmt("(8hREC705 #,i2.2)", iant)[0];
  if (iant === 11) return '2-D Table ';
  if (iant === 12) return 'NTIA87-215';
  if (iant === 13) return '3-D Table ';
  if (iant === 14) return '2-D P-to-P';
  if (iant >= 21 && iant <= 30) return fmt("(8hIONCAP #,i2.2)", iant)[0];
  if (iant >= 31 && iant <= 47) return fmt("(8hHFMUFES#,i2.2)", iant)[0];
  if (iant === 48) return fmt("(8hNOSC-95#,i2.2)", iant)[0];
  if (iant >= 90 && iant <= 99) return fmt("(8hExtern #,i2.2)", iant)[0];
  return 'Unknown???';
}

// ------------------------------------------------------------- ANTCALC (point-to-point)
// Processes every ANTENNA card of the deck; writes C.runFiles['gainNN.dat'].
export function antcalc(C, deckLines) {
  const S = C.S, P = S.CCIRPARM;
  C.antLocals = null;            // ANTCALC locals (asig..aex), per call
  let tlat = 0., tlon = 0., rlat = 0., rlon = 0., path = 'S';
  let iexecute = 0;
  const freqarea = new Float64Array(12);
  let methodX = C.listing === 'I' ? 'A' : C.listing;
  // first pass: frequencies, and whether this is an AREA deck
  for (const alf0 of deckLines) {
    const alf = alf0.padEnd(80);
    if (alf.startsWith('AREA      ')) methodX = 'A';
    if (alf.startsWith('FREQUENCY $')) readFmt(alf, '(11x,11f6.3)', 11).forEach((v, k) => { freqarea[k + 1] = v; });
    else if (alf.startsWith('FREQUENCY')) readFmt(alf, '(10x,11f5.2)', 11).forEach((v, k) => { freqarea[k + 1] = v; });
  }
  const ztaz = [0, 0, 0];
  for (const alf0 of deckLines) {
    const alf = alf0.padEnd(80);
    if (alf.startsWith('CIRCUIT   ')) {
      const v = readFmt(alf, '(10x,f5.2,a1,3(f9.2,a1),2x,a)', 9);
      [tlat, , tlon, , rlat, , rlon] = v;
      if (v[1] === 'S') tlat = -tlat;
      if (v[3] === 'W') tlon = -tlon;
      if (v[5] === 'S') rlat = -rlat;
      if (v[7] === 'W') rlon = -rlon;
      path = v[8][0] === 'L' ? 'L' : 'S';
    } else if (alf.startsWith('EXECUTE   ')) {
      iexecute = 1;
    } else if (alf.startsWith('ANTENNA   ')) {
      if (iexecute !== 0) throw new Error('Input deck error -- ANTENNA card after EXECUTE.');
      ztaz[1] = dazel0(tlat, tlon, rlat, rlon).az;
      ztaz[2] = dazel0(rlat, rlon, tlat, tlon).az;
      if (path === 'L') {
        ztaz[1] = ztaz[1] + 180.; if (ztaz[1] >= 360.) ztaz[1] -= 360.;
        ztaz[2] = ztaz[2] + 180.; if (ztaz[2] >= 360.) ztaz[2] -= 360.;
      }
      let [itr, idx, minfreq, maxfreq, design_freq, antfile, beam_main, rgain] =
        readFmt(alf, '(10x,4i5,f10.3,1x,a21,1x,f5.1,f10.4)', 8);
      if (itr === 2 && rgain !== 0.) design_freq = rgain;
      const fileant = 'gain' + String(idx).padStart(2, '0') + '.dat';
      const fs = minfreq, fe = maxfreq;
      if (freqarea[2] === 0. && methodX === 'A') {
        areaAntenna(C, idx, antfile, design_freq, beam_main, fs, fe, freqarea[1], fileant);
        continue;
      }
      const efficiency = new Float64Array(31);
      const antgains = new Float64Array(31 * 92);     // (30,91) -> [f + 30*(e-1)]
      const description = readant(C, antfile + ' '.repeat(19));
      const jant = nint(P.PARM[2]);
      S.DESIGNFREQ.FREQDESIGN = design_freq;
      if (jant === 0) P.PARM[1] = S.DESIGNFREQ.FREQDESIGN;
      const anttype = antmodel(jant, S.DESIGNFREQ.FREQDESIGN);
      if (jant <= 12) {
        for (let ifreq = minfreq; ifreq <= maxfreq; ifreq++) {
          const freq = ifreq;
          P.PARM[5] = freq;
          antinit2(C);
          if (jant === 11) efficiency[ifreq] = P.PARM[3];
          for (let ielev = 0; ielev <= 90; ielev++) {
            antgains[ifreq + 30 * ielev] = antcal(C, beam_main, ztaz[itr], ielev);
          }
        }
      } else if (jant === 13) {                         // 360-degree table
        for (let ifreq = minfreq; ifreq <= maxfreq; ifreq++) efficiency[ifreq] = P.PARM[3];
        let offazim = ztaz[itr] - beam_main;
        if (offazim < 0.) offazim = offazim + 360.;
        const iazim = ftrunc(offazim);
        let iazim2 = iazim + 1;
        if (iazim2 === 360) iazim2 = 0;
        const gains1 = C.type13[iazim + 1], gains2 = C.type13[iazim2 + 1];
        const fract = offazim - iazim;
        for (let ielev = 0; ielev <= 90; ielev++) {
          const g1 = gains1[ielev + 1], g2 = gains2[ielev + 1];
          const g = g1 + (g2 - g1) * fract + P.PARM[1];
          for (let ifreq = minfreq; ifreq <= maxfreq; ifreq++) antgains[ifreq + 30 * ielev] = g;
        }
      } else if (jant === 14) {                         // point-to-point table
        for (let ifreq = minfreq; ifreq <= maxfreq; ifreq++) {
          efficiency[ifreq] = C.type14[ifreq].eff;
          for (let ielev = 0; ielev <= 90; ielev++) {
            antgains[ifreq + 30 * ielev] = C.type14[ifreq].gains[ielev + 1] + P.PARM[1];
          }
        }
      } else if (jant === 48) {                         // NOSC inverted cone
        for (let ifreq = minfreq; ifreq <= maxfreq; ifreq++) {
          for (let ielev = 0; ielev <= 90; ielev++) antgains[ifreq + 30 * ielev] = invcon(C, 30, ifreq, ielev);
        }
      } else if (jant >= 21 && jant <= 30) {           // IONCAP antennas
        const indx = jant - 20;
        const I = ioninit(indx, P.PARM);
    C.antLocals = I;
        let offazim = ztaz[itr] - beam_main;
        if (offazim < 0.) offazim = offazim + 360.;
        for (let ifreq = minfreq; ifreq <= maxfreq; ifreq++) {
          const freq = ifreq;
          P.PARM[5] = freq;
          for (let ielev = 0; ielev <= 90; ielev++) {
            const delev = ielev * .01745329;
            const [g, e] = iongain(C, indx, offazim, I.asig, I.aeps, I.and, I.anl, I.anh, I.aex, delev, freq);
            antgains[ifreq + 30 * ielev] = g;
            efficiency[ifreq] = e;
          }
        }
      } else if (jant >= 31 && jant <= 47) {           // HFMUFES antennas
        const indx = jant - 30;
        const I = mufesint(indx, P.PARM, C.antLocals);
    if (I.stale) C.ub.add('MUFESINT type ' + (indx + 30) + ' leaves AND/ANL/ANH unset (ANTCALC stack garbage)');
    C.antLocals = I;
        let offazim = ztaz[itr] - beam_main;
        if (offazim < 0.) offazim = offazim + 360.;
        for (let ifreq = minfreq; ifreq <= maxfreq; ifreq++) {
          const freq = ifreq;
          P.PARM[5] = freq;
          const kas = 0;
          for (let ielev = 0; ielev <= 90; ielev++) {
            const delev = ielev * .01745329;
            const [g, e] = mufesgan(C, indx, kas + ielev, offazim, I.asig, I.aeps, I.and, I.anl, I.anh, I.aex, delev, freq);
            antgains[ifreq + 30 * ielev] = g;
            efficiency[ifreq] = e;
          }
        }
      } else {
        throw new Error('antenna type ' + jant + ' not ported yet');
      }
      let offazim = ztaz[itr] - beam_main;
      if (offazim < 0.) offazim = offazim + 360.;
      const out = [];
      out.push(anttype + description);
      out.push(...fmt('(2f5.0,2f7.2,2f10.5)', fs, fe, beam_main, offazim, P.PARM[4], P.PARM[3]));
      for (let ifreq = 1; ifreq <= 30; ifreq++) {
        const g = [];
        for (let j = 1; j <= 91; j++) {
          if (antgains[ifreq + 30 * (j - 1)] < -99.99) antgains[ifreq + 30 * (j - 1)] = -99.99;
          g.push(antgains[ifreq + 30 * (j - 1)]);
        }
        out.push(...fmt('(i2,f6.2,(t10,10f7.3))', ifreq, efficiency[ifreq], ...g));
      }
      C.runFiles[fileant] = out.join('\n') + '\n';
    }
  }
}

// ------------------------------------------------------------- area antennas
// ANTCALC area branch: one frequency, 360 azimuths x 91 elevations, stored
// by ANTSAVE as INTEGER*2 hundredths of a dB in COMMON /Careaant/.
function areaAntenna(C, idx, antfile, design_freq, beam_main, fs, fe, freq, fileant) {
  const S = C.S, P = S.CCIRPARM;
  const description = readant(C, antfile + ' '.repeat(19));
  const jant = nint(P.PARM[2]);
  S.DESIGNFREQ.FREQDESIGN = design_freq;
  if (jant === 0) P.PARM[1] = S.DESIGNFREQ.FREQDESIGN;
  const anttype = antmodel(jant, S.DESIGNFREQ.FREQDESIGN);
  C.runFiles[fileant] = [anttype + description,
    ...fmt('(2f5.0,2f7.2,2f10.5)', fs, fe, beam_main, -999., P.PARM[4], P.PARM[3])].join('\n') + '\n';
  P.PARM[5] = freq;
  const areagain = new Float64Array(92);
  const save = (iazim, eff) => antsave(C, idx, iazim, eff, areagain);
  if (jant <= 12) {
    antinit2(C, 1);
    let eff = 0.;
    if (jant === 11) eff = P.PARM[3];
    const nonTerm = jant === 7 && beam_main < -1.;      // NON-terminated rhombic
    for (let iazim = 0; iazim <= 359; iazim++) {
      let azimuth = iazim;
      if (nonTerm) {
        if (iazim >= 91 && iazim <= 180) azimuth = 180 - iazim;
        else if (iazim >= 181 && iazim <= 269) azimuth = 180 - iazim + 360;
      }
      for (let ielev = 0; ielev <= 90; ielev++) areagain[ielev + 1] = antcal(C, 0., azimuth, ielev);
      save(iazim, eff);
    }
  } else if (jant === 13) {
    const eff = P.PARM[3];
    for (let iazim = 0; iazim <= 359; iazim++) {
      const row = C.type13[iazim + 1];
      for (let ielev = 1; ielev <= 91; ielev++) areagain[ielev] = row[ielev] + P.PARM[1];
      save(iazim, eff);
    }
  } else if (jant === 14) {
    const ifreq = ftrunc(freq);
    let ifreq2 = ifreq + 1;
    if (ifreq2 > 30) ifreq2 = 30;
    const r1 = C.type14[ifreq], r2 = C.type14[ifreq2];
    if (!r1 || !r2) throw new Error('type 14 area antenna: frequency record out of range');
    const fract = freq - ifreq;
    const eff = r1.eff + (r2.eff - r1.eff) * fract;
    for (let iazim = 0; iazim <= 359; iazim++) {
      for (let ielev = 1; ielev <= 91; ielev++) {
        areagain[ielev] = P.PARM[1] + r1.gains[ielev] + (r2.gains[ielev] - r1.gains[ielev]) * fract;
      }
      save(iazim, eff);
    }
  } else if (jant >= 21 && jant <= 30) {
    const indx = jant - 20;
    const I = ioninit(indx, P.PARM);
    C.antLocals = I;
    let [, eff] = iongain(C, indx, 0., I.asig, I.aeps, I.and, I.anl, I.anh, I.aex, 6. * .0174533, freq);
    for (let iazim = 0; iazim <= 359; iazim++) {
      for (let ielev = 0; ielev <= 90; ielev++) {
        const [g, e] = iongain(C, indx, iazim, I.asig, I.aeps, I.and, I.anl, I.anh, I.aex, ielev * .0174533, freq);
        areagain[ielev + 1] = g;
        eff = e;
      }
      save(iazim, eff);
    }
  } else if (jant >= 31 && jant <= 47) {
    const indx = jant - 30;
    const I = mufesint(indx, P.PARM, C.antLocals);
    if (I.stale) C.ub.add('MUFESINT type ' + (indx + 30) + ' leaves AND/ANL/ANH unset (ANTCALC stack garbage)');
    C.antLocals = I;
    let [g0, eff] = mufesgan(C, indx, 1, 0., I.asig, I.aeps, I.and, I.anl, I.anh, I.aex, 6. * .0174533, freq);
    areagain[1] = g0;
    for (let iazim = 0; iazim <= 359; iazim++) {
      for (let ielev = 0; ielev <= 90; ielev++) {
        const [g, e] = mufesgan(C, indx, 2, iazim, I.asig, I.aeps, I.and, I.anl, I.anh, I.aex, ielev * .0174533, freq);
        areagain[ielev + 1] = g;
        eff = e;
      }
      save(iazim, eff);
    }
  } else if (jant === 48) {
    for (let iazim = 0; iazim <= 359; iazim++) {
      for (let ielev = 0; ielev <= 90; ielev++) areagain[ielev + 1] = invcon(C, 30, freq, ielev);
      save(iazim, 0.);
    }
  } else {
    throw new Error('area antenna type ' + jant + ' not ported');
  }
}
function antsave(C, iantr, iazim, eff, areagain) {
  const S = C.S;
  S.CANTENNA.AEFF[1 + 30 * (iantr - 1)] = eff;
  const A = S.CAREAANT.IARRAY360;
  for (let ielev = 1; ielev <= 91; ielev++) {
    let gain = areagain[ielev];
    if (gain > 300.) gain = 300.;
    if (gain < -300.) gain = -300.;
    A[iazim + 1 + 360 * (ielev - 1) + 32760 * (iantr - 1)] = nint(gain * 100.);
  }
}

// ------------------------------------------------------------- INVCON (type 48)
const DFREQ = [0, 2.0, 4.0, 5.0, 6.0, 7.0, 8.0, 9.0, 10.0, 11.0, 12.0, 13.0, 14.0, 15.0, 16.0, 17.0, 18.0, 20.0, 22.0, 24.0, 26.0, 28.0, 30.0];
const DDEG = [0, 0.0, 5.0, 10.0, 15.0, 20.0, 25.0, 30.0, 35.0, 40.0, 45.0, 50.0, 55.0, 90.0];
const CONE = [null,
  [-20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0, -20.0],
  [-9.0, -7.0, -8.2, -8.6, -8.8, -8.3, -7.7, -7.7, -8.3, -8.3, -8.0, -8.0, -8.8, -10.0, -10.0, -10.0, -10.0, -10.0, -10.0, -10.0, -10.0, -10.0],
  [-5.0, -3.0, -3.5, -3.8, -3.9, -4.0, -4.1, -3.9, -4.7, -5.1, -4.9, -4.7, -6.4, -7.0, -6.5, -6.0, -6.4, -7.6, -8.9, -10.0, -10.0, -10.0],
  [-2.1, -.1, -.7, -1.0, -1.3, -1.4, -1.5, -1.7, -2.0, -2.6, -2.6, -2.9, -4.7, -4.7, -4.0, -3.9, -4.7, -5.6, -6.7, -8.0, -10.0, -10.0],
  [-.7, 1.3, .8, .4, .1, -.7, -2.2, -2.3, -1.7, -2.4, -5.1, -6.7, -5.0, -3.8, -3.5, -3.7, -4.3, -5.1, -5.7, -6.7, -8.3, -10.0],
  [-.5, 1.5, 1.4, 1.2, .3, -1.0, -4.2, -4.7, -3.1, -2.9, -6.6, -6.9, -4.0, -3.2, -3.7, -4.2, -4.8, -5.3, -5.6, -6.1, -7.6, -9.0],
  [-.3, 1.7, 1.6, 1.5, 1.2, -1.6, -5.5, -7.2, -6.0, -5.0, -8.0, -8.5, -3.5, -2.7, -4.0, -4.7, -5.3, -5.7, -6.0, -6.9, -8.1, -10.0],
  [-.4, 1.5, 1.5, 1.5, 1.5, -2.2, -7.0, -11.5, -7.5, -5.8, -10.4, -12.0, -2.5, -2.0, -4.3, -5.3, -6.3, -6.9, -7.4, -8.0, -9.0, -10.0],
  [-.5, 1.5, 1.5, 1.5, 1.3, -3.0, -8.4, -10.6, -6.7, -5.2, -9.8, -14.0, -2.4, -2.4, -5.0, -6.2, -7.0, -7.8, -8.3, -10.0, -10.0, -10.0],
  [-.8, 1.2, 1.3, 1.2, .3, -4.1, -10.5, -11.3, -5.9, -5.0, -8.5, -17.0, -7.5, -6.0, -6.4, -6.9, -7.6, -8.3, -10.0, -10.0, -10.0, -10.0],
  [-1.5, .5, .4, .1, -1.0, -5.4, -12.1, -10.3, -6.1, -5.2, -8.5, -17.0, -15.0, -10.3, -8.5, -8.0, -8.1, -8.8, -10.0, -10.0, -10.0, -10.0],
  [-2.2, -.2, -.5, -1.0, -2.2, -7.3, -12.0, -8.5, -5.6, -5.2, -7.5, -15.5, -20.0, -15.0, -10.5, -8.9, -8.9, -10.0, -10.0, -10.0, -10.0, -10.0],
  [-40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0, -40.0]];
const cone = (j, k) => CONE[k][j - 1];
export function invcon(C, kop, fmc, deltd) {
  if (kop !== 30) throw new Error(' check kop ');
  const freq = fmc, delta = deltd;
  let ian = C.invconIan ?? 0, ifr = C.invconIfr ?? 0;     // stale if no bracket found
  for (let iang = 2; iang <= 13; iang++) if (!(delta > DDEG[iang])) { ian = iang; break; }
  for (let ifrq = 2; ifrq <= 22; ifrq++) if (!(freq > DFREQ[ifrq])) { ifr = ifrq; break; }
  C.invconIan = ian; C.invconIfr = ifr;
  const xint = (a, b, c) => a * (1.0 - c) + b * c;
  const wtf = (a, b, c) => (a - b) / (c - b);
  const fwt = wtf(freq, DFREQ[ifr], DFREQ[ifr - 1]);
  const awt = wtf(delta, DDEG[ian], DDEG[ian - 1]);
  const g1 = xint(cone(ifr, ian), cone(ifr, ian - 1), awt);
  const g2 = xint(cone(ifr - 1, ian), cone(ifr - 1, ian - 1), awt);
  return xint(g1, g2, fwt);
}
