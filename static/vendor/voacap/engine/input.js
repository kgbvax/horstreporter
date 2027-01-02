// Input deck processing: LISTIN, MONITR, DECRED (voacapw/listin.for,
// monitr.for, decred.for).  Card images are 80-85 column records; the
// first 10 columns name the card.
import { readFmt, fmt, nint, ftrunc, FortranStop } from './fortran.js';
import { rdciraf, parseZones, zonesToTP } from './ciraf.js';
import * as libm from './libm.js';

// --- virtual sequential files ------------------------------------------------
// A unit is {lines: [...], i: next record}.  Writes append to lines.
export function unit(lines = []) { return { lines, i: 0 }; }

function readRec(u) {
  if (u.i >= u.lines.length) throw new FortranStop('EOF read in monitr');   // STOP 'EOF read in monitr'
  return u.lines[u.i++].replace(/\r$/, '');
}

// MONITR: read one card from unit u, return index of its name in NAMES (1..nx)
export function monitr(C, u, nx) {
  const N = C.S.NAMEX;
  N.INPUT = readRec(u).padEnd(85).slice(0, 85);
  const name = N.INPUT.slice(0, 10);
  if (nx >= 1) {
    for (let i = 1; i <= nx; i++) if (name === N.NAMES[i]) return i;
  }
  return nx + 1;
}

const lcount = (s, n) => { // index of last non-blank char (1-based), 0 if blank
  const t = s.slice(0, n).replace(/[ \0]+$/, '');
  return t.length;
};

// LISTIN: copy procedures to LU35 and list the deck on the output file
export function listin(C) {
  const S = C.S, K = S.CONTRL, M = S.METSET, N = S.NAMEX;
  let list = C.listing;
  if (list === ' ') list = 'Y';
  if (list === 'B') list = 'Y';
  if (list === 'Y') {
    C.write('(a1,\' IONOSPHERIC COMMUNICATIONS ANALYSIS AND PREDICTI\',\'ON PROGRAM\',/,20x,\' VOACAP   VERSION \',a8,//)', C.formfeed, C.versn);
    C.write("(' ',7(9X,I1),/,' ',7('1234567890'),'12345',/)", 1, 2, 3, 4, 5, 6, 7);
  }
  M.ITRUN = 1;
  // DATA NCARD/0/: static, so the count runs on across every file of the process
  C.listinNcard = C.listinNcard || 0;
  // procedure pass
  let u = C.lui();
  for (;;) {
    K.ICARD = monitr(C, u, K.MAXNAM);
    if (K.ICARD === 26) break;
    if (K.ICARD === 17) { u = u === C.lui() ? C.units[C.S.FILES.LU15] : C.lui(); continue; }
    if (K.ICARD !== 23) continue;
    // PROCEDURE definition
    const itemp = N.INPUT.slice(10, 20);
    let iflag = 0;
    K.NUPROC += 1;
    const index = K.NUMNAM + K.NUPROC;
    if (index > K.MAXNAM) {
      C.write("(' THERE IS NO ROOM IN THE CARD NAME LIST FOR THE ','PROCEDURE NAME',/,'THE USER MAY DEFINE NO MORE THAN  9 ','PROCEDURES',//)");
      M.ITRUN = 0;
      break;
    }
    for (let i = 1; i <= index; i++) {
      if (N.NAMES[i] !== itemp) continue;
      iflag = 1;
      C.write("(' ATTEMPT TO DEFINE A PROCEDURE CALLED - ',A10,/,' WHICH IS (1) A RESERVED INPUT CARD NAME (IGNORE DEFINITION)',/,7X,'OR (2) ALREADY STORED IN THE PROCEDURE FILE (FIRST',' DEFINITION TAKES PRECEDENCE)',///)", itemp);
    }
    if (iflag > 0) {
      K.NUPROC -= 1;
      let j;
      do { j = monitr(C, u, K.MAXNAM); } while (j !== 24);
      continue;
    }
    N.NAMES[index] = itemp;
    let nch = lcount(N.INPUT, 85);
    if (nch < 11) nch = 11;
    C.units[C.S.FILES.LU35].lines.push(itemp + N.INPUT.slice(10, nch));
    let j;
    do {
      j = monitr(C, u, K.MAXNAM);
      nch = lcount(N.INPUT, 85);
      C.units[C.S.FILES.LU35].lines.push(N.INPUT.slice(0, nch));
    } while (j !== 24);
  }
  // listing pass
  u = C.lui();
  u.i = 0;
  C.units[C.S.FILES.LU15].i = 0;
  C.units[C.S.FILES.LU35].i = 0;
  if (M.ITRUN !== 0 || true) {
    for (;;) {
      K.ICARD = monitr(C, u, K.MAXNAM);
      if (K.ICARD === 16) {
        // EDP card: list it and skip the 8 profile records
        if (u === C.units[C.S.FILES.LU15]) throw new Error('EDP on AUXIN not supported');
        let nch = lcount(N.INPUT, 85);
        C.write('(1x,a)', N.INPUT.slice(0, nch));
        const itemp = N.INPUT.slice(15).padEnd(10).slice(0, 10);
        if (itemp === 'OFF       ') continue;
        for (let i = 1; i <= 8; i++) {
          N.INPUT = readRec(u).padEnd(85).slice(0, 85);
          nch = lcount(N.INPUT, 85);
          C.write('(1x,a)', N.INPUT.slice(0, nch));
        }
        continue;
      }
      if (K.ICARD > K.MAXNAM) {
        C.write("(' ',A80,'****NAME IDENTIFIER ERROR****')", N.INPUT.slice(0, 80));
        C.listinNcard += 1;
        continue;
      }
      if (u === C.units[C.S.FILES.LU15]) C.write("(' ',A80,'AUXIN')", N.INPUT.slice(0, 80));
      else {
        const nch = lcount(N.INPUT, 85);
        if (N.INPUT.slice(0, 15) !== 'COMMENT   GROUP') {
          if (list === 'Y') C.write('(1x,a)', N.INPUT.slice(0, nch));
        }
      }
      if (K.ICARD === 26) break;
      if (K.ICARD !== 17) continue;
      u = u === C.lui() ? C.units[C.S.FILES.LU15] : C.lui();
    }
  }
  C.lui().i = 0;
  C.units[C.S.FILES.LU15].i = 0;
  if (C.listinNcard > 0) {
    C.write("(///,' ',I5,' NAME IDENTIFIER ERRORS',//,' CAUSED BY ','(1) A SPELLING ERROR IN THE IDENTIFIER NAME',/,8X,'OR (2) A REFERENCE TO AN UNDEFINED PROCEDURE')", C.listinNcard);
    M.ITRUN = 0;
  }
}

// DECRED: read and decode control cards until EXECUTE / QUIT / repeated card
export function decred(C) {
  const S = C.S;
  const K = S.CONTRL, M = S.METSET, N = S.NAMEX, D = S.DON, I = S.ION, F = S.FRQ;
  const st = C.decredState || (C.decredState = { IWCRD: new Int32Array(101).fill(1) });
  const IWCRD = st.IWCRD;

  let first = true;
  for (;;) {
    if (!(first && K.IRED <= 0)) {
      // label 90: read next card
      if (K.ISPROC > 0) K.ICARD = monitr(C, C.units[S.FILES.LU35], K.MAXNAM);
      else K.ICARD = monitr(C, C.lui(), K.MAXNAM);
      if (C.lui() !== C.units[S.FILES.LU15]) K.KCARD += 1;
    }
    first = false;
    // label 105
    const ICARD = K.ICARD;
    if (ICARD > K.MAXNAM) {
      C.write("(///,' NAME IDENTIFIER ERRORS DETECTED ON INPUT FILE')");
      M.ITRUN = 0;
      return finish(C);
    }
    if (ICARD > K.NUMNAM) { // user procedure call
      C.units[S.FILES.LU35].i = 0;
      K.ISPROC = 1;
      let j;
      do { j = monitr(C, C.units[S.FILES.LU35], K.MAXNAM); } while (j !== ICARD);
      continue;
    }
    const INPUT = N.INPUT;
    const repeated = () => { // label 900
      K.IRED = -1;
      IWCRD.fill(1);
      return finish(C);
    };
    switch (ICARD) {
      case 1: { // METHOD
        if (IWCRD[1] <= 0) return repeated();
        const [method, npago, mspec] = readFmt(INPUT, '(10X,14I5)', 3);
        I.METHOD = method; K.MSPEC = mspec;
        if (I.METHOD > 200) { S.C_S_TO_I.I_S_TO_I = 1; I.METHOD -= 200; }
        else if (I.METHOD > 100) { S.CAREA.IAREA = 1; I.METHOD -= 100; }
        if (K.MSPEC === 125 && C.model === 'PCVOACAP') K.MSPEC = 0;
        if (I.METHOD === 30) { K.MSPEC = 121; I.METHOD = 20; }
        if (I.METHOD > K.MAXMET) { M.ITRUN = 0; M.ITOUT = 0; return finish(C); }
        M.ITRUN = M.JTRUN[I.METHOD];
        M.ITOUT = M.JTOUT[I.METHOD];
        if (npago > 0) S.OUTPRT.LPAGES = npago - 1;
        IWCRD[1] = -1;
        break;
      }
      case 2: { // MONTH
        if (IWCRD[2] <= 0) return repeated();
        const v = readFmt(INPUT, '(10x,a5,13f5.2)', 13);
        S.ALPHA.NYEAR = v[0];
        for (let i = 1; i <= 12; i++) {
          const xm = v[i];
          if (xm < 0.005) { K.MONTHS[i] = 0; S.CDAILY.IDAILY[i] = 0; }
          else if (xm < 1) { K.MONTHS[i] = nint(xm * 100); S.CDAILY.IDAILY[i] = 0; }
          else {
            const monthx = ftrunc(xm);
            const ida = nint((xm - monthx) * 100);
            S.CDAILY.IDAILY[i] = ida;
            K.MONTHS[i] = monthx;
            if (ida > 0) S.CCOEFF.COEFF = 'URSI';
          }
        }
        IWCRD[2] = -1;
        break;
      }
      case 3: throw new Error('MONTHLOOP card no longer valid in VOACAP');
      case 4: { // SUNSPOT
        if (IWCRD[4] <= 0) return repeated();
        const v = readFmt(INPUT, '(10X,13F5.2)', 12);
        for (let i = 1; i <= 12; i++) K.SUNSP[i] = v[i - 1];
        IWCRD[4] = -1;
        break;
      }
      case 5: { // CIRCUIT
        if (IWCRD[5] <= 0) return repeated();
        const v = readFmt(INPUT, '(10X,F5.2,A1,3(F9.2,A1),4X,I5)', 9);
        D.TLATD = v[0]; S.ALPHA.ITLAT = v[1]; D.TLONGD = v[2]; S.ALPHA.ITLONG = v[3];
        D.RLATD = v[4]; S.ALPHA.IRLAT = v[5]; D.RLONGD = v[6]; S.ALPHA.IRLONG = v[7];
        I.NPSL = v[8];
        IWCRD[5] = -1;
        const A = S.ALPHA, L = S.OUTLAB;
        if (A.ITLAT === ' ' || A.ITLONG === ' ' || A.IRLAT === ' ' || A.IRLONG === ' ') {
          D.TLATD = 40.03; A.ITLAT = L.INORTH; D.TLONGD = 105.3; A.ITLONG = L.IWEST;
          D.RLATD = 38.67; A.IRLAT = L.INORTH; D.RLONGD = 90.25; A.IRLONG = L.IWEST;
          // CHARACTER*8 DATA names assigned to CHARACTER*10: blank-padded
          A.ITRAN[1] = 'BOULDER,  '; A.ITRAN[2] = ' COLO.    ';
          A.IRCVR[1] = 'ST. LOUI  '; A.IRCVR[2] = 'S, MO.    ';
        }
        if (A.ITLAT === L.ISOUTH) D.TLATD = -D.TLATD;
        if (A.ITLONG === L.IWEST) D.TLONGD = -D.TLONGD;
        if (A.IRLAT === L.ISOUTH) D.RLATD = -D.RLATD;
        if (A.IRLONG === L.IWEST) D.RLONGD = -D.RLONGD;
        break;
      }
      case 6: { // SYSTEM
        if (IWCRD[6] <= 0) return repeated();
        const [pwx, xnoise, amind, xlufp, rsnx, pmpx, dmpx] =
          readFmt(INPUT, '(10X,F5.2,F5.0,F5.2,F5.0,3F5.2)', 7);
        S.TON.XNOISE = xnoise; D.AMIND = amind;
        IWCRD[6] = -1;
        if (S.TON.XNOISE !== 0) I.NOISE = ftrunc(S.TON.XNOISE);
        I.LUFP = ftrunc(xlufp);
        if (D.AMIND <= 0) D.AMIND = 3.0;
        D.AMIN = D.AMIND * S.CON.D2R;
        if (I.LUFP <= 0) I.LUFP = 90;
        D.RSN = rsnx; D.PMP = pmpx; D.DMP = dmpx;
        void pwx;
        break;
      }
      case 7: { // TIME
        if (IWCRD[7] <= 0) return repeated();
        const v = readFmt(INPUT, '(10X,14I5)', 4);
        I.IHRO = v[0]; I.IHRE = v[1]; I.IHRS = v[2]; S.TIME.ITIM = v[3];
        IWCRD[7] = -1;
        if (I.IHRS <= 0) I.IHRS = 1;
        let istart = I.IHRO;
        if (istart === 0) istart = 24;
        let iend = I.IHRE;
        if (I.IHRE < istart) iend += 24;
        const H = S.CHOURS;
        H.NHOURS = 0;
        // Fortran DO with positive step: trip count max(0,(iend-istart+step)/step)
        for (let ihr = istart; ihr <= iend; ihr += I.IHRS) {
          let jhr = ihr;
          if (jhr > 24) jhr -= 24;
          H.NHOURS += 1;
          H.IHOURS[H.NHOURS] = jhr;
        }
        break;
      }
      case 8: { // ANTENNA
        const v = readFmt(INPUT, '(10X,4I5,f10.3,1x,a21,1x,f5.1,f10.4)', 8);
        const [iat, iantr, minfreq, maxfreq, dfreq, afile, beam, pwrkw] = v;
        const A = S.CANTENNA, P = S.PANTENNA;
        A.DESIGNFREQ[iantr] = dfreq; A.ANTFILE[iantr] = afile.padEnd(24);
        A.BEAMMAIN[iantr] = beam; P.PWRKW[iantr] = pwrkw;
        A.IATS[iantr] = iat;
        if (iat === 1) {
          if (P.PWRKW[iantr] <= 0) P.PWRKW[iantr] = 1;
          P.PWRDBA[iantr] = 30 + 10 * libm.log10(P.PWRKW[iantr]);
        }
        if (iantr > A.NUMANTS) A.NUMANTS = iantr;
        void minfreq; void maxfreq;
        const gainfile = 'gain' + String(iantr).padStart(2, '0') + '.dat';
        const g = C.runFiles[gainfile];
        if (!g) throw new Error('gain file missing: ' + gainfile);
        const u = unit(g.split('\n'));
        const [atype, aname] = readFmt(u, '(a10,a70)', 2);
        A.ANTTYPE[iantr] = atype; A.ANTNAME[iantr] = aname;
        const h = readFmt(u, '(2f5.0,2f7.2,2f10.5)', 6);
        [A.XFQS[iantr], A.XFQE[iantr], A.BEAMMAIN[iantr], A.OFFAZIM[iantr], A.COND[iantr], A.DIEL[iantr]] = h;
        // area coverage: gains are already in /Careaant/ (ANTSAVE)
        if (A.OFFAZIM[iantr] !== -999) for (let ifreq = 1; ifreq <= 30; ifreq++) {
          const r = readFmt(u, '(2x,f6.2,(t10,10f7.3))', 92);
          A.AEFF[ifreq + 30 * (iantr - 1)] = r[0];
          for (let j = 1; j <= 91; j++) A.ARRAY[ifreq + 30 * (j - 1) + 2730 * (iantr - 1)] = r[j];
        }
        break;
      }
      case 9: { // FREQUENCY
        if (IWCRD[9] <= 0) return repeated();
        const v = INPUT[10] === '$' ? readFmt(INPUT, '(11x,11f6.3)', 11) : readFmt(INPUT, '(10X,13F5.2)', 11);
        for (let k = 1; k <= 11; k++) F.FREL[k] = v[k - 1];
        IWCRD[9] = -1;
        for (let k = 12; k <= 29; k++) F.FREL[k] = 0;
        if (F.FREL[1] === 0) F.FREL[14] = F.FREL[2] <= 0 ? -1 : -10;
        else F.FREL[14] = 1;
        break;
      }
      case 10: { // LABEL
        if (IWCRD[10] <= 0) return repeated();
        const v = readFmt(INPUT, '(10X,4A10)', 4);
        S.ALPHA.ITRAN[1] = v[0]; S.ALPHA.ITRAN[2] = v[1]; S.ALPHA.IRCVR[1] = v[2]; S.ALPHA.IRCVR[2] = v[3];
        IWCRD[10] = -1;
        break;
      }
      case 11: { // INTEGRATE
        const [itemp] = readFmt(INPUT, '(10X,4A10)', 1);
        K.INTEG = 1; S.MFAC.IEDP = 1;
        if (itemp === 'OFF       ') break;
        K.INTEG = readFmt(INPUT, '(10X,14I5)', 1)[0];
        S.MFAC.IEDP = K.INTEG;
        break;
      }
      case 12: { // EXECUTE
        K.KRUN = readFmt(INPUT, '(10X,14I5)', 1)[0];
        K.IRED = 1;
        IWCRD.fill(1);
        return finish(C);
      }
      case 13: { // SAMPLE
        const v = readFmt(INPUT, '(10X,I5,3(F5.2,A1,4X),F5.0,6F5.2)', 14);
        const R = S.RON, G = S.GEOG, i = v[0];
        let [slat, islat, slong, islong, sglat, isglat] = v.slice(1, 7);
        R.RD[i] = v[7]; G.GYZ[i] = v[8]; G.CLCK[i] = v[9]; G.GMDIP[i] = v[10];
        G.ARTIC[i] = v[11]; G.SIGPAT[i] = v[12]; G.EPSPAT[i] = v[13];
        if (islat === 'S') slat = -slat;
        R.CLAT[i] = slat * S.CON.D2R;
        if (islong === 'W') slong = -slong;
        R.CLONG[i] = slong * S.CON.D2R;
        if (isglat === 'S') sglat = -sglat;
        R.GLAT[i] = sglat * S.CON.D2R;
        break;
      }
      case 14: { // EFVAR
        const v = readFmt(INPUT, '(10X,I5,3(F5.2,2F5.1))', 10);
        const R = S.RON, i = v[0];
        for (let j = 1; j <= 3; j++) {
          R.FI[j + 3 * (i - 1)] = v[1 + 3 * (j - 1)];
          R.YI[j + 3 * (i - 1)] = v[2 + 3 * (j - 1)];
          R.HI[j + 3 * (i - 1)] = v[3 + 3 * (j - 1)];
        }
        S.MFAC.F2M3[i] = 1490 / (R.HI[3 + 3 * (i - 1)] + 176);
        S.MFAC.HPF2[i] = R.HI[3 + 3 * (i - 1)];
        break;
      }
      case 15: { // ESVAR
        const v = readFmt(INPUT, '(10X,I5,3F5.2,F5.1)', 5);
        const i = v[0];
        for (let j = 1; j <= 3; j++) S.ES.FS[j + 3 * (i - 1)] = v[j];
        S.ES.HS[i] = v[4];
        break;
      }
      case 16: { // EDP
        const v = readFmt(INPUT, '(10X,I5,A10)', 2);
        let jsamp = v[0];
        if (jsamp <= 0 || jsamp > 3) jsamp = 1;
        if (v[1] === 'OFF       ') { K.IELECT[jsamp] = 0; break; }
        K.IELECT[jsamp] = 1;
        const u = C.lui();
        const h = readFmt(u, '(16F5.2)', 50);
        const f2 = readFmt(u, '(16F5.2)', 50);
        for (let i = 1; i <= 50; i++) { S.RON.HTR[i] = h[i - 1]; S.RON.FNSQ[i] = f2[i - 1]; }
        break;
      }
      case 17: { // AUXIN
        const [itemp] = readFmt(INPUT, '(10X,4A10)', 1);
        S.FILES.LUI = itemp !== 'OFF       ' ? S.FILES.LU15 : S.FILES.LU5;
        break;
      }
      case 18: { // AUXOUT
        const [itemp] = readFmt(INPUT, '(10X,4A10)', 1);
        S.FILES.LUO = itemp !== 'OFF       ' ? S.FILES.LU16 : S.FILES.LU6;
        break;
      }
      case 19: { // ANTOUT
        const [itemp] = readFmt(INPUT, '(10X,4A10)', 1);
        K.IANTOU = itemp !== 'OFF       ' ? 1 : 0;
        break;
      }
      case 20: { // OUTGRAPH
        const [itemp] = readFmt(INPUT, '(10X,4A10)', 1);
        K.ISOUT = 0;
        if (itemp === 'OFF       ') break;
        K.ISOUT = 1;
        const v = readFmt(INPUT, '(10X,14I5)', 12);
        for (let i = 1; i <= 12; i++) K.KTOUT[i] = v[i - 1];
        break;
      }
      case 21: { // COMMENT
        if (INPUT.slice(10, 14) === 'GROU') C.write("(11h COMMENT   ,a)", INPUT.slice(10));
        break;
      }
      case 22: { // FREEFORM
        const [itemp] = readFmt(INPUT, '(10X,4A10)', 1);
        K.ITYPE = itemp !== 'OFF       ' ? 1 : 0;
        break;
      }
      case 23: { // PROCEDURE: skip definition (already on LU35)
        let j;
        do { j = monitr(C, C.lui(), K.MAXNAM); K.KCARD += 1; } while (j !== 24);
        break;
      }
      case 24: K.ISPROC = 0; break; // END
      case 25: throw new Error('NEXT card no longer valid in VOACAP');
      case 26: M.ITRUN = 0; return finish(C); // QUIT
      case 27: { // FPROB
        const [itemp] = readFmt(INPUT, '(10X,4A10)', 1);
        const P = S.PSCA;
        if (itemp === 'OFF       ') {
          P.IPSC = 0;
          for (let i = 1; i <= 4; i++) P.PSC[i] = P.PSCB[i];
          break;
        }
        P.IPSC = 1;
        const v = readFmt(INPUT, '(10X,13F5.2)', 4);
        for (let i = 1; i <= 4; i++) P.PSC[i] = v[i - 1];
        if (P.PSC[1] <= 0) P.PSC[1] = P.PSCB[1];
        if (P.PSC[2] < 0) P.PSC[2] = P.PSCB[2];
        if (P.PSC[3] <= 0) P.PSC[3] = P.PSCB[3];
        if (P.PSC[4] < 0) P.PSC[4] = P.PSCB[4];
        break;
      }
      case 28: { // TOPLINES
        const [itemp] = readFmt(INPUT, '(10X,4A10)', 1);
        S.OUTPRT.LINTYP = 0;
        if (itemp === 'OFF       ') break;
        S.OUTPRT.LINTYP = 1;
        const v = readFmt(INPUT, '(10X,14I5)', 14);
        for (let i = 1; i <= 14; i++) S.OUTPRT.LINTP[i] = v[i - 1];
        break;
      }
      case 29: { // BOTLINES
        const [itemp] = readFmt(INPUT, '(10X,4A10)', 1);
        S.OUTPRT.LINBYP = 0;
        if (itemp === 'OFF       ') break;
        S.OUTPRT.LINBYP = 1;
        const v = readFmt(INPUT, '(10X,14I5)', 14);
        for (let i = 1; i <= 14; i++) S.OUTPRT.LINBD[i] = v[i - 1];
        break;
      }
      case 30: { // INFORM
        const info = readFmt(INPUT, '(10X,14I5)', 1)[0];
        const In = S.INFORM;
        In.INFO = info;
        In.IHSHR = (info & 1) + (info & 2) + (info & 32) + (info & 128);
        In.IHLNG = (info & 2) + (info & 8) + (info & 32) + (info & 128);
        break;
      }
      case 31: { // AREA
        const G = S.RGRID;
        G.NX = 0; G.NY = 0;
        const v = readFmt(INPUT, '(10x,6F10.0,3i5)', 9);
        [G.PLAT, G.PLON, G.XMIN, G.XMAX, G.YYMIN, G.YMAX, G.NX, G.NY] = v;
        if (G.NX === 0) G.NX = 5;
        if (G.NY === 0) G.NY = 5;
        K.ITYPE = v[8];                  // ITYPE here is COMMON /CONTRL/ (FREEFORM flag)
        G.IPROJ = 7;
        if (K.ITYPE !== 0) G.IPROJ = 8;
        S.CAREA.IAREA = 1;
        break;
      }
      case 32: { // LINEMAX
        S.OUTPRT.LINMAX = readFmt(INPUT, '(10x,i5)', 1)[0];
        if (S.OUTPRT.LINMAX < 30) S.OUTPRT.LINMAX = 55;
        break;
      }
      case 33: { // COEFFS
        S.CCOEFF.COEFF = INPUT.slice(10, 14);
        if (S.CCOEFF.COEFF !== 'URSI') S.CCOEFF.COEFF = 'CCIR';
        break;
      }
      case 34: { // ZONES: CIRAF zones -> test points
        rdciraf(C);
        zonesToTP(C, parseZones(C, INPUT.slice(10, 40)));
        break;
      }
      case 35: break; // (BLANK)
      default: throw new Error('bad card index ' + ICARD);
    }
  }
}

function finish(C) { // label 920
  for (let i = 1; i <= 12; i++) if (C.S.CDAILY.IDAILY[i] !== 0) C.S.CCOEFF.COEFF = 'URSI';
}
