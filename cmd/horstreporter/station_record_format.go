package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// station_record_format.go is the only place that knows the format of
// station_record_counts.counts: the station counts of one 6x6 block and band in
// one UTC month, for each half hour with a station.
//
//	byte 0            0x01 (version)
//	then, for each half hour with a station, in ascending order of
//	pos = (day of month − 1) * 48 + slot (0..1487):
//	  uvarint(gap)     pos − previous pos − 1, the previous pos starts at −1
//	  uvarint          stations that reported others
//	  uvarint          stations that were heard
//	  uvarint          of these, stations with exactly one report
//	  uvarint          reports of the stations that were heard
//
// A half hour without an entry had no station, if station_record_slots has a
// row for it. Without that row nothing is known about it.

const stationRecordVersion = 0x01

var errStationRecordMalformed = errors.New("station record: malformed counts")

// stationRecordEntry is one half hour of a month.
type stationRecordEntry struct {
	Pos int // 0..almanacSeasonCountsLen−1
	stationSums
}

// encodeStationRecord packs entries, which are in ascending order of Pos.
func encodeStationRecord(entries []stationRecordEntry) []byte {
	b := make([]byte, 1, 1+6*len(entries))
	b[0] = stationRecordVersion
	prev := -1
	for _, e := range entries {
		b = binary.AppendUvarint(b, uint64(e.Pos-prev-1))
		for _, n := range [...]int{e.Reporters, e.Stations, e.Once, e.Reports} {
			b = binary.AppendUvarint(b, uint64(n))
		}
		prev = e.Pos
	}
	return b
}

// decodeStationRecord is the reverse of encodeStationRecord. With an error it
// returns no entries.
func decodeStationRecord(b []byte) ([]stationRecordEntry, error) {
	if len(b) == 0 || b[0] != stationRecordVersion {
		return nil, fmt.Errorf("%w: unknown version", errStationRecordMalformed)
	}
	var out []stationRecordEntry
	prev := -1
	for i := 1; i < len(b); {
		var v [5]int // gap, reporters, stations, once, reports
		for k := range v {
			n, size := binary.Uvarint(b[i:])
			if size <= 0 || n > math.MaxInt32 {
				return nil, fmt.Errorf("%w: bad number at byte %d", errStationRecordMalformed, i)
			}
			v[k] = int(n)
			i += size
		}
		pos := prev + 1 + v[0]
		if pos >= almanacSeasonCountsLen {
			return nil, fmt.Errorf("%w: half hour %d is after the end of the month", errStationRecordMalformed, pos)
		}
		if v[1] == 0 && v[2] == 0 {
			return nil, fmt.Errorf("%w: half hour %d has no station", errStationRecordMalformed, pos)
		}
		out = append(out, stationRecordEntry{Pos: pos, stationSums: stationSums{Reporters: v[1], Stations: v[2], Once: v[3], Reports: v[4]}})
		prev = pos
	}
	return out, nil
}
