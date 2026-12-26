package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sync/atomic"
)

// almanac_sparse.go is the single source of truth for the on-disk format of
// almanac_season_counts.counts (plan KTD5, KTD13). A month row is logically a
// 31 days × 48 slots grid (pos = (dom−1)*48 + slot, 0..1487) of cells: the
// spot count plus, since KTD13, an SNR histogram of the cell's spots that
// carry a real SNR (PSKReporter / WSPR; spots from the since-removed
// DX-cluster ingest had none). It is stored sparse because most cells are
// empty (prod: avg 94.8 non-zero cells of 1488, p50 8, p90 315) and Postgres
// only TOAST-compresses tuples above ~2 KB.
//
// Encoding version 3 (written; complete counts):
//
//	byte 0         0x03 (version)
//	then, for each non-zero-count cell in ascending pos order:
//	  uvarint(gap)   gap = pos − prevPos − 1, prevPos starts at −1
//	  uvarint(count) all spots of the cell, never cut off
//	  mask byte      bit b set ⇔ SNR bin b is non-zero (bits 6, 7 unused)
//	  uvarint(bin)   one per set bit, ascending b
//
// The six disjoint SNR bins (almanacSNRTierFloors) are
// [<−20], [−20,−15), [−15,−10), [−10,−5), [−5,0), [≥0] dB; they sum to the
// cell's SNR-carrying spots (n_snr). mask 0 = no SNR data (before the SNR
// collection start, or cells holding only spots from the since-removed
// DX-cluster ingest).
//
// Older versions are still read but no longer written. When the fold replaces
// one day of such a row, the other days move to version 3 with the values
// they have:
//
//	version 2   count and bins are one byte each. The count stops at 255. A
//	            cell with a bin above 255 stores all six bins scaled by 255/max.
//	version 1   the same without mask and bins (no SNR data).
//
// So a version 3 row can hold days with cut-off counts. almanac_complete_days
// names the days whose counts are proven complete.
//
// The Almanac readers get the histogram scaled to one byte per bin
// (almanacSNRHistScale) from every version, so pooled shares weigh a cell the
// same whichever version stored it, and the same as the SQL tail
// (almanacTailSNRExprs).
//
// An all-zero row encodes as the single version byte.
//
// Decoders reject malformed input (unknown version, pos ≥ 1488, bad varint,
// zero or oversized count, missing mask/bin, zero bin, reserved mask bits,
// missing version byte) with an error and never apply a partial row; readers
// treat such a row as absent and log once (almanacSparseMalformed).

const (
	almanacSparseVersion1 = 0x01
	almanacSparseVersion2 = 0x02
	// almanacSparseVersion3 is what the fold and the WSPR backfill write.
	almanacSparseVersion3 = 0x03

	// almanacSNRBins is the number of disjoint SNR histogram bins.
	almanacSNRBins = 6
	// almanacSNRTiers is the number of SNR floors (bins 1..5 lower edges).
	almanacSNRTiers = almanacSNRBins - 1
)

var errAlmanacSparseMalformed = errors.New("almanac sparse counts malformed")

// almanacSNRTierFloors are the SNR floors (dB) the Almanac supports: bin b
// (1..5) holds spots with floors[b-1] ≤ SNR < floors[b] (bin 5: ≥ 0 dB),
// bin 0 holds SNR < −20 dB.
var almanacSNRTierFloors = [almanacSNRTiers]int{-20, -15, -10, -5, 0}

// almanacCell is one non-empty cell of a month row with its complete counts
// (as far as the row's version kept them).
type almanacCell struct {
	Pos   int // 0..almanacSeasonCountsLen−1
	Count uint32
	Bins  [almanacSNRBins]uint32
}

// almanacSNRHist is one cell's SNR histogram as the readers use it (bin
// counts, scaled to fit a byte each: almanacSNRHistScale).
type almanacSNRHist [almanacSNRBins]byte

// total is the cell's SNR-carrying spot count (the stored bins summed).
func (h *almanacSNRHist) total() int {
	n := 0
	for _, v := range h {
		n += int(v)
	}
	return n
}

// atLeast is the number of spots with SNR ≥ almanacSNRTierFloors[tier].
func (h *almanacSNRHist) atLeast(tier int) int {
	n := 0
	for b := tier + 1; b < almanacSNRBins; b++ {
		n += int(h[b])
	}
	return n
}

// almanacSNRBinsFromCounts builds the disjoint bins from the cumulative
// counters (n_snr and the per-tier "SNR ≥ floor" counts). Inconsistent input
// (a cumulative count above the previous one) is clamped to 0 for that bin.
func almanacSNRBinsFromCounts(nSNR int64, ge [almanacSNRTiers]int64) [almanacSNRBins]int64 {
	var bins [almanacSNRBins]int64
	prev := nSNR
	for b := range bins {
		next := int64(0)
		if b < almanacSNRTiers {
			next = ge[b]
		}
		bins[b] = max(prev-next, 0)
		prev = next
	}
	return bins
}

// almanacSNRHistKeep: a scaled bin keeps min(count, this), so the open test
// (≥ k, k ≤ almanacOpenMinSpotsPSKR) reads the same from a scaled cell.
const almanacSNRHistKeep = almanacOpenMinSpotsPSKR

// almanacSNRHistScale fits the bin counts to one byte each. When a bin
// exceeds 255 all six are scaled by 255/max (rounded), so the shares between
// the bins survive; clamping each bin on its own would flatten them. Negative
// bins read 0. almanacTailSNRExprs is the same arithmetic in SQL.
func almanacSNRHistScale(bins *[almanacSNRBins]int64) almanacSNRHist {
	const limit = int64(1) << 48 // keeps v*255 inside int64
	var v [almanacSNRBins]int64
	mx := int64(0xFF)
	for b, n := range bins {
		v[b] = min(max(n, 0), limit)
		mx = max(mx, v[b])
	}
	var h almanacSNRHist
	for b, n := range v {
		h[b] = uint8(max((n*0xFF+mx/2)/mx, min(n, almanacSNRHistKeep)))
	}
	return h
}

// hist is the cell's histogram as the readers use it.
func (c *almanacCell) hist() almanacSNRHist {
	var h almanacSNRHist
	for b, n := range c.Bins {
		if n > 0xFF {
			var bins [almanacSNRBins]int64
			for i, v := range c.Bins {
				bins[i] = int64(v)
			}
			return almanacSNRHistScale(&bins)
		}
		h[b] = byte(n)
	}
	return h
}

// satAdd32 adds v > 0 to *p, saturating (never wraps).
func satAdd32(p *uint32, v int64) {
	if v <= 0 {
		return
	}
	if v >= math.MaxUint32-int64(*p) {
		*p = math.MaxUint32
		return
	}
	*p += uint32(v)
}

// almanacSparseAppendCell appends cell c in version 3; prev is the position
// of the cell before it (−1 for the first).
func almanacSparseAppendCell(dst []byte, prev int, c *almanacCell) []byte {
	dst = binary.AppendUvarint(dst, uint64(c.Pos-prev-1))
	dst = binary.AppendUvarint(dst, uint64(c.Count))
	var mask byte
	for b, n := range c.Bins {
		if n != 0 {
			mask |= 1 << uint(b)
		}
	}
	dst = append(dst, mask)
	for _, n := range c.Bins {
		if n != 0 {
			dst = binary.AppendUvarint(dst, uint64(n))
		}
	}
	return dst
}

// almanacSparseEncodeCells returns the version 3 encoding of cells (ascending
// Pos, every Count > 0).
func almanacSparseEncodeCells(cells []almanacCell) []byte {
	dst := make([]byte, 1, 1+8*len(cells))
	dst[0] = almanacSparseVersion3
	prev := -1
	for i := range cells {
		dst = almanacSparseAppendCell(dst, prev, &cells[i])
		prev = cells[i].Pos
	}
	return dst
}

// almanacSparseNumber reads one count or bin at b[i:]: a byte in versions 1
// and 2, a uvarint in version 3. Zero and values above uint32 are errors.
func almanacSparseNumber(b []byte, i int, what string) (uint32, int, error) {
	if i >= len(b) {
		return 0, i, fmt.Errorf("%w: missing %s at byte %d", errAlmanacSparseMalformed, what, i)
	}
	v, n := uint64(b[i]), 1
	if b[0] == almanacSparseVersion3 && v >= 0x80 {
		if v, n = binary.Uvarint(b[i:]); n <= 0 || v > math.MaxUint32 {
			return 0, i, fmt.Errorf("%w: bad %s at byte %d", errAlmanacSparseMalformed, what, i)
		}
	}
	if v == 0 {
		return 0, i, fmt.Errorf("%w: zero %s at byte %d", errAlmanacSparseMalformed, what, i)
	}
	return uint32(v), i + n, nil
}

// almanacSparseNext decodes the cell at b[i:] into c, whose Pos holds the
// position of the cell before it, and returns the index after it.
func almanacSparseNext(b []byte, i int, c *almanacCell) (int, error) {
	gap, n := binary.Uvarint(b[i:])
	if n <= 0 {
		return i, fmt.Errorf("%w: bad varint at byte %d", errAlmanacSparseMalformed, i)
	}
	i += n
	if gap >= almanacSeasonCountsLen || c.Pos+1+int(gap) >= almanacSeasonCountsLen {
		return i, fmt.Errorf("%w: pos overflow at byte %d", errAlmanacSparseMalformed, i)
	}
	c.Pos += 1 + int(gap)
	c.Bins = [almanacSNRBins]uint32{}
	var err error
	if c.Count, i, err = almanacSparseNumber(b, i, "count"); err != nil || b[0] == almanacSparseVersion1 {
		return i, err
	}
	if i >= len(b) {
		return i, fmt.Errorf("%w: missing snr mask at byte %d", errAlmanacSparseMalformed, i)
	}
	mask := b[i]
	i++
	if mask>>almanacSNRBins != 0 {
		return i, fmt.Errorf("%w: reserved snr mask bits at byte %d", errAlmanacSparseMalformed, i-1)
	}
	for bin := range c.Bins {
		if mask&(1<<uint(bin)) == 0 {
			continue
		}
		if c.Bins[bin], i, err = almanacSparseNumber(b, i, "snr bin"); err != nil {
			return i, err
		}
	}
	return i, nil
}

func almanacSparseKnownVersion(v byte) bool {
	return v >= almanacSparseVersion1 && v <= almanacSparseVersion3
}

// almanacSparseValidate checks b (any known version) without applying it.
func almanacSparseValidate(b []byte) error {
	if len(b) == 0 {
		return fmt.Errorf("%w: empty (no version byte)", errAlmanacSparseMalformed)
	}
	if !almanacSparseKnownVersion(b[0]) {
		return fmt.Errorf("%w: version 0x%02x", errAlmanacSparseMalformed, b[0])
	}
	c := almanacCell{Pos: -1}
	for i := 1; i < len(b); {
		var err error
		if i, err = almanacSparseNext(b, i, &c); err != nil {
			return err
		}
	}
	return nil
}

// almanacSparseEachFull calls fn for every non-empty cell of b (any known
// version) in ascending Pos order with the counts as stored; the cell is only
// valid during the call. b is validated first: on error fn is never called.
func almanacSparseEachFull(b []byte, fn func(c *almanacCell)) error {
	if err := almanacSparseValidate(b); err != nil {
		return err
	}
	c := almanacCell{Pos: -1}
	for i := 1; i < len(b); {
		i, _ = almanacSparseNext(b, i, &c)
		fn(&c)
	}
	return nil
}

// almanacSparseEachCell is almanacSparseEachFull for the Almanac readers: the
// histogram is scaled to one byte per bin (almanacSNRHistScale). It is
// all-zero for cells without SNR data and only valid during the call.
func almanacSparseEachCell(b []byte, fn func(pos, count int, hist *almanacSNRHist)) error {
	var h almanacSNRHist
	return almanacSparseEachFull(b, func(c *almanacCell) {
		h = c.hist()
		fn(c.Pos, int(c.Count), &h)
	})
}

// almanacSparseReplaceDay is the fold's read-modify-write: it replaces day
// dom's 48 slots of the existing row (nil = no row yet, any known version)
// with cells (the day's cells, ascending Pos) — SET semantics, so re-folding a
// day is byte-identical — and returns the version 3 encoding. The other days
// keep the values they have. A malformed existing row is treated as absent
// (its error is returned alongside the fresh encoding so the caller can log
// it).
func almanacSparseReplaceDay(existing []byte, dom int, cells []almanacCell) ([]byte, error) {
	if existing == nil {
		return almanacSparseEncodeCells(cells), nil
	}
	from := almanacSegmentOffset(dom)
	to := from + almanacSeasonSlotsPerDay
	dst := make([]byte, 1, len(existing)+8*len(cells))
	dst[0] = almanacSparseVersion3
	prev, placed := -1, false
	place := func() {
		for i := range cells {
			dst = almanacSparseAppendCell(dst, prev, &cells[i])
			prev = cells[i].Pos
		}
		placed = true
	}
	err := almanacSparseEachFull(existing, func(c *almanacCell) {
		if c.Pos >= from && !placed {
			place()
		}
		if c.Pos >= from && c.Pos < to {
			return // the day's old value
		}
		dst = almanacSparseAppendCell(dst, prev, c)
		prev = c.Pos
	})
	if err != nil {
		return almanacSparseEncodeCells(cells), err
	}
	if !placed {
		place()
	}
	return dst, nil
}

// almanacFoldRow is almanacSparseReplaceDay with the fold's verdict on a row
// it cannot decode. A version byte this binary does not know (a rollback
// after a format upgrade) is an error: the row is readable by the newer code
// and must not be overwritten. Any other damage is unreadable for good, so the
// row is replaced and reported as corrupt.
func almanacFoldRow(existing []byte, dom int, cells []almanacCell) (enc []byte, corrupt bool, err error) {
	if len(existing) > 0 && !almanacSparseKnownVersion(existing[0]) {
		return nil, false, fmt.Errorf("%w: unknown version %d, row left as it is", errAlmanacSparseMalformed, existing[0])
	}
	enc, derr := almanacSparseReplaceDay(existing, dom, cells)
	return enc, derr != nil, nil
}

// almanacSparseMalformedLogged makes almanacSparseMalformed log only once per
// process (a corrupt row would otherwise log on every read).
var almanacSparseMalformedLogged atomic.Bool

// almanacSparseMalformed reports a malformed seasonal row (treated as absent).
func almanacSparseMalformed(where, grid, band, region string, ym int, err error) {
	if almanacSparseMalformedLogged.CompareAndSwap(false, true) {
		logError("almanac: malformed almanac_season_counts row treated as absent (%s: %s/%s/%s/%d): %v (further malformed rows are not logged)",
			where, grid, band, region, ym, err)
	}
}
