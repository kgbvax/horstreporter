package main

import (
	"encoding/binary"
	"fmt"
)

// Test helpers around the month row format: small dense fixtures (one byte per
// cell) and the encoders of the older versions that prod still holds.

func almanacSparseEncode(dense *[almanacSeasonCountsLen]byte, hist *[almanacSeasonCountsLen]almanacSNRHist) []byte {
	var cells []almanacCell
	for pos, v := range dense {
		if v == 0 {
			continue
		}
		c := almanacCell{Pos: pos, Count: uint32(v)}
		if hist != nil {
			for b, n := range hist[pos] {
				c.Bins[b] = uint32(n)
			}
		}
		cells = append(cells, c)
	}
	return almanacSparseEncodeCells(cells)
}

func almanacSparseEncodeV1(dense *[almanacSeasonCountsLen]byte) []byte {
	dst := []byte{almanacSparseVersion1}
	prev := -1
	for pos, v := range dense {
		if v != 0 {
			dst = append(binary.AppendUvarint(dst, uint64(pos-prev-1)), v)
			prev = pos
		}
	}
	return dst
}

func almanacSparseEncodeV2(dense *[almanacSeasonCountsLen]byte, hist *[almanacSeasonCountsLen]almanacSNRHist) []byte {
	dst := []byte{almanacSparseVersion2}
	prev := -1
	for pos, v := range dense {
		if v == 0 {
			continue
		}
		dst = append(binary.AppendUvarint(dst, uint64(pos-prev-1)), v, 0)
		mask := len(dst) - 1
		if hist != nil {
			for b, n := range hist[pos] {
				if n != 0 {
					dst[mask] |= 1 << uint(b)
					dst = append(dst, n)
				}
			}
		}
		prev = pos
	}
	return dst
}

func almanacSparseEach(b []byte, fn func(pos, count int)) error {
	return almanacSparseEachCell(b, func(pos, count int, _ *almanacSNRHist) { fn(pos, count) })
}

func almanacSparseDecode(b []byte, dense *[almanacSeasonCountsLen]byte) error {
	return almanacSparseDecodeHist(b, dense, nil)
}

// almanacSparseDecodeHist fails on a count that the dense fixture cannot hold.
func almanacSparseDecodeHist(b []byte, dense *[almanacSeasonCountsLen]byte, hist *[almanacSeasonCountsLen]almanacSNRHist) error {
	*dense = [almanacSeasonCountsLen]byte{}
	if hist != nil {
		*hist = [almanacSeasonCountsLen]almanacSNRHist{}
	}
	var big error
	err := almanacSparseEachCell(b, func(pos, count int, h *almanacSNRHist) {
		if count > 0xFF {
			big = fmt.Errorf("pos %d: count %d does not fit the dense fixture", pos, count)
		}
		dense[pos] = byte(count)
		if hist != nil {
			hist[pos] = *h
		}
	})
	if err == nil {
		err = big
	}
	return err
}

func almanacSNRHistFromCounts(nSNR int64, ge [almanacSNRTiers]int64) almanacSNRHist {
	bins := almanacSNRBinsFromCounts(nSNR, ge)
	return almanacSNRHistScale(&bins)
}

func (h *almanacSNRHist) add(o *almanacSNRHist) {
	for b := range h {
		satAdd8(&h[b], int64(o[b]))
	}
}

// satAdd8 adds v > 0 to *p, saturating at 255 (never wraps, also on int64
// overflow of the sum).
func satAdd8(p *uint8, v int64) {
	if v <= 0 {
		return
	}
	if s := int64(*p) + v; s >= 0xFF || s < 0 {
		*p = 0xFF
	} else {
		*p = uint8(s)
	}
}
