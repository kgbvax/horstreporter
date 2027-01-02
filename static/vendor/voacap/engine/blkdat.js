import { XI_, HH_ } from './mufes.js';

// BLOCK DATA (voacapw/blkdat.for) plus the constant initialisation done at
// the top of PROGRAM VOACAPW.  Literal values are copied verbatim: e.g. PI is
// 3.1415926 and D2R is .01745329251 in VOACAP, not Math.PI/180.

function fill(arr, values) { values.forEach((v, k) => { arr[k + 1] = v; }); }
function rep(n, v) { return Array(n).fill(v); }

export function blockData(S) {
  S.CCOEFF.COEFF = 'CCIR';
  S.INFORM.INFO = 0;
  fill(S.DATR.XT, [0.0387724175, 0.1160840707, 0.1926975807, 0.2681521850,
    0.3419940908, 0.4137792043, 0.4830758017, 0.5494671251,
    0.6125538897, 0.6719566846, 0.7273182552, 0.7783056514,
    0.8246122308, 0.8659595032, 0.9020988070, 0.9328128083,
    0.9579168192, 0.9772599500, 0.9907262387, 0.9982377097]);
  fill(S.DATR.WT, [0.0775059480, 0.0770398182, 0.0761103619, 0.0747231691,
    0.0728865824, 0.0706116474, 0.0679120458, 0.0648040135,
    0.0613062425, 0.0574397691, 0.0532278470, 0.0486958076,
    0.0438709082, 0.0387821680, 0.0334601953, 0.0279370070,
    0.0222458492, 0.0164210584, 0.0104982845, 0.0045212771]);
  fill(S.METSET.JTRUN, [1, 2, ...rep(4, 3), ...rep(5, 4), 5, ...rep(3, 6), ...rep(10, 7), ...rep(5, 8), ...rep(10, 0)]);
  fill(S.METSET.JTOUT, [1, 2, 3, ...rep(3, 4), 10, ...rep(4, 4), 5, ...rep(3, 6), ...rep(8, 7), 8, 9, 3, ...rep(3, 4), 11, ...rep(10, 0)]);
  S.METSET.ITRUN = 0; S.METSET.ITOUT = 0;
  const K = S.CON;
  K.RZ = 6370.; K.PI = 3.1415926; K.VOFL = 299.79246; K.DCL = 1.28;
  K.GAMA = 0.57721566; K.PI2 = 6.283185307; K.PIO2 = 1.570796326;
  K.D2R = .01745329251; K.R2D = 57.295779513;
  fill(S.RAYS.ANG, [0., 0.5, 1.0, 2.0, 3.0, 4.0, 5.0, 6.0, 8.0, 10.0, 12.0,
    14., 16., 18., 20., 22., 24., 26., 28., 30., 32., 34., 36., 38., 40., 42., 44.,
    46., 48., 50., 52., 54., 56., 60., 65., 70., 75., 80., 85., 89.99]);
  fill(S.ALPHA.IMON, ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']);
  fill(S.NAMEX.NAMES, ['METHOD    ', 'MONTH     ', 'MONTHLOOP ',
    'SUNSPOT   ', 'CIRCUIT   ', 'SYSTEM    ', 'TIME      ',
    'ANTENNA   ', 'FREQUENCY ', 'LABEL     ', 'INTEGRATE ',
    'EXECUTE   ', 'SAMPLE    ', 'EFVAR     ', 'ESVAR     ',
    'EDP       ', 'AUXIN     ', 'AUXOUT    ', 'ANTOUT    ',
    'OUTGRAPH  ', 'COMMENT   ', 'FREEFORM  ', 'PROCEDURE ',
    'END       ', 'NEXT      ', 'QUIT      ', 'FPROB     ',
    'TOPLINES  ', 'BOTLINES  ', 'INFORM    ',
    'AREA      ', 'LINEMAX   ', 'COEFFS    ', 'ZONES     ',
    ...rep(66, '          ')]);
  fill(S.OUTLAB.LABEL, ['  ANG', ' EMUF', 'ESMUF', '  FOT', 'F1MUF', 'F2MUF', '  HPF', '  LUF', ' MODE', '  MUF', '     ']);
  fill(S.OUTLAB.LAYTYP, [' E', 'F1', 'F2', 'ES', ' N']);
  fill(S.OUTFMT.KLINE, ['MODE  ', 'TANGLE', 'DELAY ', 'V HITE', 'MUFday',
    'LOSS  ', 'DBU   ', 'S DBW ', 'N DBW ', 'SNR   ',
    'RPWRG ', 'REL   ', 'MPROB ', 'S PRB ', 'SIG LW',
    'SIG UP', 'SNR LW', 'SNR UP', 'TGAIN ', 'RGAIN ',
    'SNRxx ', 'DBM   ', 'RANGLE', 'N dl  ', 'N du  ', '      ']);
  fill(S.PSCA.PSCB, [1., 1., 1., 0.7]); fill(S.PSCA.PSC, [1., 1., 1., 0.7]); S.PSCA.IPSC = 0;
  // SUN(2,12): the 17th value is written "8.5" / "5" across a continuation = 8.55
  fill(S.SSP.SUN, [-23.05, -17.31, -17.30, -7.89, -7.88, 4.21, 4.26,
    14.83, 14.84, 21.93, 21.93, 23.45, 23.15, 18.23, 18.20, 8.68, 8.55,
    -2.86, -2.90, -14.16, -14.20, -21.68, -21.66, -23.45]);
  const L = S.LPATH; L.GCDLNG = 10000.; L.DELOPT = 3.; L.GMIN = 3.; L.YMIN = .1;
  const T = S.TON;
  T.ADJ = 1.; T.ADS = 1.; T.GNOS = 1.; T.GOT = 1.;
  T.REL = .01; T.SL = 1.; T.SLS = 1.; T.SPR = .01; T.SU = 1.; T.SUS = 1.;
  T.XNOISE = 1.; T.ZNOISE = -204.; T.NF = 1;
  const A = S.ANOIS;
  A.RCNSE = -204.; A.ATNU = -204.; A.ATNY = -204.; A.CC = 1.; A.TM = 1.;
  A.DU = 9.; A.DL = 4.; A.SIGM = 1.5; A.SXGL = 1.; A.SXGU = 1.; A.KJ = 1; A.JK = 1;
  S.ION.NOISE = -4;
  const D = S.DON;
  D.FLUX = 1.; D.DMP = 0.85; D.ERTR = 1.; D.PMP = 10.; D.PWR = 1.; D.RSN = 1.; D.SIGTR = 1.;
  fill(S.CONTRL.IELECT, [0, 0, 0]);
  S.ION.IHRO = 12; S.ION.IHRE = 24; S.ION.IHRS = 12;
  S.TIME.ITIM = -1;
  const O = S.OUTPRT;
  O.LINES = 55; O.LPAGES = 0; O.JOUT = 20; O.NLINE = 55; O.LINMAX = 55; O.LINBYP = 0; O.LINTYP = 0;
  S.FRQ.FREL[14] = -1.;
  S.OUTLAB.INORTH = 'N'; S.OUTLAB.IEAST = 'E'; S.OUTLAB.ISOUTH = 'S'; S.OUTLAB.IWEST = 'W';
  const C = S.CONTRL;
  C.ITYPE = 0; C.JLONG = -1;
  S.SSP.MONTH = 0; S.ALPHA.NYEAR = '     '; D.SSN = 0.;
  C.ICARD = 0; C.KCARD = 0; C.MOREM = 0; C.MORES = 0; C.MAPIN = -1; C.MONOLD = 0;
  C.INTEG = 1; C.IANTOU = 0; C.ISOUT = 0; C.NUPROC = 0; C.ISPROC = 0; C.ISSN = 0;
  C.NUMNAM = 34; C.MAXNAM = 100; C.MAXMET = 30; C.IRED = 1; C.MSPEC = 0; C.M100 = 75;
  S.ALLMODE.NMMOD = 1; S.ALLMODE.NREL = 1; S.MFAC.IEDP = -1;
  D.AMIND = 3.; D.AMIN = .05236;
  S.TIME.IT = 1; C.JFREQ = 0; S.TIME.JTX = 1; S.RON.KM = 1; S.RON.KFX = 1; C.KRUN = 0;
  fill(S.LPATH.LTXRGM, [1, 1]);
  S.ION.METHOD = -1; S.RAYS.NANG = 0; S.OUTGH.NPLOTS = 0;
  const P = S.ALPHA;
  fill(P.ITRAN, ['BOULDER, C', 'OLORADO   ']); fill(P.IRCVR, ['ST. LOUIS,', ' MISSOURI ']);
  D.TLATD = 40.03; P.ITLAT = 'N'; D.TLONGD = 105.3; P.ITLONG = 'W';
  D.RLATD = 38.67; P.IRLAT = 'N'; D.RLONGD = 90.25; P.IRLONG = 'W'; S.ION.NPSL = 0;
  D.TLAT = .6986553; D.TLONG = -1.837308; D.RLAT = .6749188;
  D.RLONG = -1.57516; D.GCDKM = 1301.1; D.GCD = .204254; D.BTR = 1.60291;
  D.BTRD = 91.84; D.BRTD = 281.42;
  const R = S.RON, G = S.GEOG;
  fill(R.RD, [.102127, .0, .0, .0, .0]); fill(R.GLAT, [.862245, .0, .0, .0, .0]);
  fill(R.CLAT, [.691011, .0, .0, .0, .0]); fill(R.CLONG, [-1.70495, .0, .0, .0, .0]);
  fill(G.SIGPAT, rep(5, .001)); fill(G.EPSPAT, rep(5, 4.));
  D.ALATD = 39.592; fill(G.GYZ, [1.358, .0, .0, .0, .0]);
  fill(G.GMDIP, [.959931, .0, .0, .0, .0]);
  fill(S.ES.FS, rep(15, 0.));
  fill(R.FI, [...rep(10, 0.), ...rep(5, 0.2)]);
  fill(R.HI, [...rep(5, 110.), ...rep(5, 0.), ...rep(5, 300.)]);
  fill(R.YI, [...rep(5, 20.), ...rep(5, 0.), ...rep(5, 100.)]);
  const F = S.FILES;
  F.LUI = 15; F.LUO = 16; F.LU2 = 2; F.LU5 = 11; F.LU6 = 12; F.LU15 = 15; F.LU16 = 16;
  F.LU20 = 20; F.LU25 = 25; F.LU26 = 26; F.LU35 = 35;
  // DATA (XI(J)...)/(HH(J)...) in MUFESGAN initialise COMMON /WAITS/ at load
  fill(S.WAITS.XI, XI_);
  fill(S.WAITS.HH, HH_);
}

// PROGRAM VOACAPW preamble
export function mainInit(S) {
  S.TWO.F2D[1] = -1.;
  fill(S.ONE.IA, [1, 276, 703, 978, 1966, 2407]);
  fill(S.ONE.IB, [5, 7, 5, 13, 9, 9]);
  S.DATR.NT = 20;
  S.DATR.NPL = 1;
  S.DATR.XNPL = S.DATR.NPL;
  S.DATR.TWDIV = 1. / (2. ** S.DATR.NPL);
}

// SETVARS (voacapw/setvars.for): zero variables found to be used undefined
export function setvars(S) {
  S.CANTENNA.NUMANTS = 0;
  for (let i = 1; i <= 5; i++) S.GEOG.ARTIC[i] = 0;
  S.RON.HTRUE.fill(0); S.RON.FVERT.fill(0); S.RON.AFAC.fill(0); S.RON.HPRIM.fill(0);
  S.RAYS.IFOB.fill(0);
  S.INFORM.IHSHR = 0; S.INFORM.IHLNG = 0;
  const Z = S.ZON;
  for (const k of ['HP', 'RELY', 'HN', 'SN', 'FLDST', 'SIGPOW', 'B', 'TIMED', 'ABPS', 'PROB',
    'RGAIN', 'TGAIN', 'FSLOS', 'SPRO', 'EFF', 'GRLOS', 'ADV', 'OBF', 'CREL']) Z[k].fill(0);
  Z.NMODE.fill(0);
}
