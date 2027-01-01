// Package gtfs reads and rewrites the CSV files inside a GTFS zip. Feeds reach millions of rows, so rows
// are streamed to a callback instead of collected.
package gtfs

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"slices"
	"strings"
)

// ApproximateColumn is our own column in routes.txt: "1" for a line whose times are only approximate. GTFS allows extra columns.
const ApproximateColumn = "tl_approximate"

// Find returns the zip entry with the name, or nil. It prefers an exact root match and falls back to a nested
// folder entry (such as "gtfs/stops.txt"), ignoring directories and macOS resource forks.
func Find(zr *zip.Reader, name string) *zip.File {
	for _, f := range zr.File {
		if f.Name == name {
			return f
		}
	}
	for _, f := range zr.File {
		if IgnoredEntry(f) {
			continue
		}
		if EntryName(f.Name) == name {
			return f
		}
	}
	return nil
}

// IgnoredEntry reports whether a zip entry is a directory or macOS metadata that is not part of a GTFS feed.
func IgnoredEntry(f *zip.File) bool {
	if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
		return true
	}
	clean := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./")
	if strings.HasPrefix(clean, "__MACOSX/") {
		return true
	}
	base := clean
	if i := strings.LastIndexByte(clean, '/'); i >= 0 {
		base = clean[i+1:]
	}
	return strings.HasPrefix(base, "._")
}

// EntryName returns the GTFS file name at the root of an archive, flattening nested folders such as "gtfs/stops.txt".
func EntryName(raw string) string {
	clean := strings.TrimPrefix(strings.ReplaceAll(raw, "\\", "/"), "./")
	if i := strings.LastIndexByte(clean, '/'); i >= 0 {
		return clean[i+1:]
	}
	return clean
}

// Records calls fn with each record of the file, the header first. Blank lines are skipped, values are
// trimmed (a quote may follow spaces, but not precede them) and a UTF-8 byte order mark is dropped. Returning ErrStop from fn ends the read without error.
func Records(f *zip.File, fn func([]string) error) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return Parse(rc, fn)
}

// ErrStop ends a read early.
var ErrStop = errors.New("stop")

// Parse reads RFC 4180 CSV from r; see Records.
func Parse(r io.Reader, fn func([]string) error) error {
	br := bufio.NewReaderSize(r, 64<<10)
	if bom, _ := br.Peek(3); bytes.Equal(bom, []byte{0xEF, 0xBB, 0xBF}) {
		_, _ = br.Discard(3)
	}
	cr := csv.NewReader(br)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	cr.TrimLeadingSpace = true
	cr.ReuseRecord = true
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue
		}
		for i := range rec {
			rec[i] = strings.TrimSpace(rec[i])
		}
		if err := fn(rec); err != nil {
			if errors.Is(err, ErrStop) {
				return nil
			}
			return err
		}
	}
}

// Rows calls fn with each data row of the named file as column → value. A missing file has no rows.
// The map is new for every row, so fn may keep it.
func Rows(zr *zip.Reader, name string, fn func(map[string]string) error) error {
	f := Find(zr, name)
	if f == nil {
		return nil
	}
	var header []string
	return Records(f, func(rec []string) error {
		if header == nil {
			header = slices.Clone(rec)
			return nil
		}
		row := make(map[string]string, len(header))
		for i := 0; i < len(header) && i < len(rec); i++ {
			row[header[i]] = rec[i]
		}
		return fn(row)
	})
}

// Rewrite copies a file row by row to out. change edits a row in place or returns false to drop it; extra
// columns are added to the header if missing; add, called after the file's own rows, gives rows to append.
func Rewrite(in *zip.File, out io.Writer, extra []string, change func(map[string]string) bool, add func() []map[string]string) error {
	w := csv.NewWriter(out)
	var header []string
	err := Records(in, func(rec []string) error {
		if header == nil {
			header = slices.Clone(rec)
			for _, c := range extra {
				if !slices.Contains(header, c) {
					header = append(header, c)
				}
			}
			return w.Write(header)
		}
		row := make(map[string]string, len(header))
		for i := 0; i < len(header) && i < len(rec); i++ {
			row[header[i]] = rec[i]
		}
		if change == nil || change(row) {
			return w.Write(line(header, row))
		}
		return nil
	})
	if err != nil {
		return err
	}
	if add != nil && (header != nil || len(extra) > 0) {
		rows := add()
		// A zero-record file has no header. The supplied columns describe
		// the full rows being added, just as for a missing file.
		if header == nil && len(rows) > 0 {
			return Write(out, extra, rows)
		}
		for _, row := range rows {
			if err := w.Write(line(header, row)); err != nil {
				return err
			}
		}
	}
	w.Flush()
	return w.Error()
}

// Write writes a whole file with the given columns, for a file the feed did not have.
func Write(out io.Writer, header []string, rows []map[string]string) error {
	w := csv.NewWriter(out)
	if err := w.Write(header); err != nil {
		return err
	}
	for _, row := range rows {
		if err := w.Write(line(header, row)); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

func line(header []string, row map[string]string) []string {
	out := make([]string, len(header))
	for i, c := range header {
		out[i] = row[c]
	}
	return out
}
