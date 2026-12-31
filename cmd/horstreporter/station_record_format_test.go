package main

import (
	"errors"
	"slices"
	"testing"
)

func TestStationRecordFormat(t *testing.T) {
	for name, entries := range map[string][]stationRecordEntry{
		"no station": nil,
		"first and last half hour": {
			{Pos: 0, stationSums: stationSums{Stations: 3, Once: 1, Reports: 8, Reporters: 2}},
			{Pos: almanacSeasonCountsLen - 1, stationSums: stationSums{Stations: 1, Once: 1, Reports: 1}},
		},
		"reporters only":  {{Pos: 17, stationSums: stationSums{Reporters: 4}}},
		"neighbors":       {{Pos: 5, stationSums: stationSums{Reporters: 1}}, {Pos: 6, stationSums: stationSums{Reporters: 1}}},
		"large numbers":   {{Pos: 400, stationSums: stationSums{Stations: 300, Once: 128, Reports: 70_000, Reporters: 127}}},
		"largest numbers": {{Pos: 1, stationSums: stationSums{Stations: 1<<31 - 1, Once: 1<<31 - 1, Reports: 1<<31 - 1, Reporters: 1<<31 - 1}}},
	} {
		b := encodeStationRecord(entries)
		got, err := decodeStationRecord(b)
		if err != nil || !slices.Equal(got, entries) {
			t.Errorf("%s: %x gives %v, %v; want %v", name, b, got, err, entries)
		}
	}
	if b := encodeStationRecord(nil); len(b) != 1 {
		t.Errorf("no station: %x, want the version only", b)
	}
}

// The example of SCHEMA.md.
func TestStationRecordFormatExample(t *testing.T) {
	want := []byte{0x01, 0x10, 0x02, 0x03, 0x01, 0x08, 0x00, 0x04, 0x00, 0x00, 0x00}
	got := encodeStationRecord([]stationRecordEntry{
		{Pos: 16, stationSums: stationSums{Reporters: 2, Stations: 3, Once: 1, Reports: 8}},
		{Pos: 17, stationSums: stationSums{Reporters: 4}},
	})
	if !slices.Equal(got, want) {
		t.Errorf("got %x, want %x", got, want)
	}
}

func TestStationRecordFormatRejects(t *testing.T) {
	for name, b := range map[string][]byte{
		"empty":               {},
		"unknown version":     {0x02, 0, 1, 1, 1, 1},
		"cut entry":           {0x01, 0, 1, 1, 1},
		"cut number":          {0x01, 0, 1, 1, 1, 0x80},
		"after the month":     {0x01, 0xD0, 0x0B, 1, 1, 1, 1}, // 1488
		"second after it":     {0x01, 0xCF, 0x0B, 1, 1, 1, 1, 0, 1, 1, 1, 1},
		"no station":          {0x01, 0, 1, 1, 1, 1, 0, 0, 0, 0, 0},
		"number above 31 bit": {0x01, 0, 0x80, 0x80, 0x80, 0x80, 0x08, 1, 1, 1},
	} {
		if got, err := decodeStationRecord(b); !errors.Is(err, errStationRecordMalformed) || got != nil {
			t.Errorf("%s: got %v, %v; want an error and no entries", name, got, err)
		}
	}
}
