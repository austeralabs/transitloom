package editing

import (
	"archive/zip"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/transitloom/transitloom/internal/platform/gtfs"
)

// withZip opens the zip at path and calls fn with it; the zip is closed afterwards.
func withZip(path string, fn func(*zip.Reader) error) error {
	rc, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer rc.Close()
	return fn(&rc.Reader)
}

// scanRecords streams the data records of a file of the feed. start gets the header first, then fn gets every
// record. The reader reuses the record slice, so fn must copy what it keeps. A missing file has no records.
func scanRecords(zr *zip.Reader, name string, start func(header []string) error, fn func(rec []string) error) error {
	f := gtfs.Find(zr, name)
	if f == nil {
		return nil
	}
	var header []string
	return gtfs.Records(f, func(rec []string) error {
		if header == nil {
			header = slices.Clone(rec)
			return start(header)
		}
		return fn(rec)
	})
}

// columnIndexes returns the position of each named column in the header, or an error naming a missing one.
func columnIndexes(file string, header []string, names ...string) ([]int, error) {
	out := make([]int, len(names))
	for i, name := range names {
		out[i] = slices.Index(header, name)
		if out[i] < 0 {
			return nil, fmt.Errorf("%s has no %s column", file, name)
		}
	}
	return out, nil
}

// fileRows returns a file's rows with the corrections applied, then the added rows the file does not have.
func fileRows(zr *zip.Reader, file string, edits map[string]map[string]string) ([]Row, error) {
	var rows []Row
	seen := map[string]bool{}
	err := gtfs.Rows(zr, file, func(row map[string]string) error {
		key := rowKey(file, row)
		seen[key] = true
		values, edited := edits[key]
		for column, value := range values {
			row[column] = value
		}
		rows = append(rows, Row{Values: row, Edited: edited})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, key := range slices.Sorted(maps.Keys(edits)) {
		if !seen[key] {
			rows = append(rows, Row{Values: edits[key], Edited: true})
		}
	}
	return rows, nil
}

// atoiOr0 reads a number the way a sort key needs it: anything that is not a number counts as 0.
func atoiOr0(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

// formatCoordinate writes a coordinate with at most six decimals, as the panel's shapes are stored.
func formatCoordinate(v float64) string {
	s := strconv.FormatFloat(v, 'f', 6, 64)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}
