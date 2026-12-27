package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/parquet-go/parquet-go"
	"github.com/parquet-go/parquet-go/compress/zstd"
)

// report_archive_file.go writes and reads back the Parquet file of one day.
// Format: docs/runbooks/report-archive.md.

// archivedReport is one PSKReporter report as the server stored it. The
// parquet tags are the column names that readers in later years rely on: do
// not rename them.
type archivedReport struct {
	Time            int64  `parquet:"time,delta"` // Unix seconds
	Band            string `parquet:"band,dict"`
	Mode            string `parquet:"mode,dict"`
	SignalDB        int32  `parquet:"signal_db,dict"`
	Sender          string `parquet:"sender,dict"`
	SenderLocator   string `parquet:"sender_locator,dict"` // "" = the report had none
	Receiver        string `parquet:"receiver,dict"`
	ReceiverLocator string `parquet:"receiver_locator,dict"`
}

// archiveBlockSec is the time span of one row group: it bounds the memory of
// the writer (about 0.5 million reports at the evening peak), and a reader can
// skip the blocks outside the hours that it wants.
const archiveBlockSec = 900

// archiveContents sums up a set of reports: the count for each band and an
// order-independent checksum over all columns.
type archiveContents struct {
	bands map[string]int64
	rows  int64
	sum   uint64
}

var archiveHashSeed = maphash.MakeSeed()

func (c *archiveContents) add(rows []archivedReport) {
	if c.bands == nil {
		c.bands = make(map[string]int64)
	}
	for i := range rows {
		c.bands[rows[i].Band]++
		c.sum += maphash.Comparable(archiveHashSeed, rows[i])
	}
	c.rows += int64(len(rows))
}

// archiveFileWriter writes one Parquet file, one block at a time.
type archiveFileWriter struct {
	f       *os.File
	w       *parquet.GenericWriter[archivedReport]
	written archiveContents
}

func newArchiveFileWriter(path string) (*archiveFileWriter, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, err
	}
	return &archiveFileWriter{f: f, w: parquet.NewGenericWriter[archivedReport](f,
		parquet.Compression(&zstd.Codec{Level: zstd.SpeedBetterCompression}),
		parquet.KeyValueMetadata("content", "FT8 and FT4 reception reports as horstreporter stored them; time = Unix seconds UTC, signal_db = dB"),
		parquet.KeyValueMetadata("credit", "Data from PSK Reporter by Philip Gladstone. Live spots from mqtt.pskreporter.info by Tom Fanning M0LTE."),
	)}, nil
}

// writeBlock writes the reports as one row group. It sorts them: neighbors
// with the same band and sender make the file about 40% smaller.
func (a *archiveFileWriter) writeBlock(rows []archivedReport) error {
	if len(rows) == 0 {
		return nil
	}
	slices.SortFunc(rows, func(x, y archivedReport) int {
		return cmp.Or(cmp.Compare(x.Band, y.Band), cmp.Compare(x.Sender, y.Sender),
			cmp.Compare(x.Time, y.Time), cmp.Compare(x.Receiver, y.Receiver))
	})
	if _, err := a.w.Write(rows); err != nil {
		return err
	}
	a.written.add(rows)
	return a.w.Flush()
}

// close finishes the file and forces it to the disk.
func (a *archiveFileWriter) close() error {
	return errors.Join(a.w.Close(), a.f.Sync(), a.f.Close())
}

// readArchiveFile reads every value of the file back. pause runs after each
// part (the writer uses it to stay in the background).
func readArchiveFile(path string, pause func()) (archiveContents, error) {
	var got archiveContents
	f, err := os.Open(path)
	if err != nil {
		return got, err
	}
	defer f.Close()
	// NewGenericReader panics on a file that is not Parquet.
	st, err := f.Stat()
	if err != nil {
		return got, err
	}
	pf, err := parquet.OpenFile(f, st.Size())
	if err != nil {
		return got, err
	}
	r := parquet.NewGenericReader[archivedReport](pf)
	defer r.Close()
	buf := make([]archivedReport, 4096)
	for part := 1; ; part++ {
		n, err := r.Read(buf)
		got.add(buf[:n])
		if errors.Is(err, io.EOF) {
			return got, nil
		}
		if err != nil {
			return got, err
		}
		if part%100 == 0 {
			pause()
		}
	}
}

func fileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// writeFileAtomic replaces path in one step and forces it to the disk.
func writeFileAtomic(path string, data []byte) error {
	tmp := filepath.Join(filepath.Dir(path), archiveTempPrefix+filepath.Base(path))
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// sameBandCounts names the first difference between two counts, "" when equal.
func sameBandCounts(file, database map[string]int64) string {
	for _, m := range []map[string]int64{file, database} {
		for band := range m {
			if file[band] != database[band] {
				return fmt.Sprintf("%s: %d reports in the file, %d in the database", band, file[band], database[band])
			}
		}
	}
	return ""
}
