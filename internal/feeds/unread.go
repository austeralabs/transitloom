package feeds

import (
	"archive/zip"
	"encoding/json"
	"slices"

	"github.com/austeralabs/transitloom/internal/platform/gtfs"
)

// The errors the validator raises while it reads a table. One such row is enough: the validator then treats the whole
// table as empty and skips the checks that need it (CsvFileLoader and RowParser in the validator's source, 8.0.1).
var readingErrors = map[string]bool{
	"csv_parsing_failed": true, "empty_file": true, "duplicated_column": true, "empty_column_name": true,
	"missing_required_column": true, "too_many_rows": true, "invalid_row_length": true, missingField: true,
	"invalid_character": true, "new_line_in_value": true, "number_out_of_range": true, "invalid_url": true,
	"invalid_email": true, "invalid_phone_number": true, "invalid_language_code": true, "invalid_timezone": true,
	"invalid_currency": true, "invalid_float": true, "invalid_integer": true, "invalid_color": true,
	"invalid_time": true, "invalid_date": true,
}

const missingField = "missing_required_field"

// The missing fields the validator reports only after it has read the table.
var checkedAfterReading = map[string][]string{
	"stop_times.txt":          {"stop_id"},
	"transfers.txt":           {"from_stop_id", "to_stop_id", "from_trip_id", "to_trip_id"},
	"fare_leg_join_rules.txt": {"from_stop_id", "to_stop_id"},
	"translations.txt":        {"record_id", "record_sub_id", "field_value"},
}

// The tables the validator counts in its summary, by the name it uses there.
var countedTables = map[string]string{
	"Agencies": "agency.txt", "Routes": "routes.txt", "Shapes": "shapes.txt", "Stops": "stops.txt", "Trips": "trips.txt",
}

// uncounted returns the tables that have rows in the feed while the validator counted none.
func (r *validatorReport) uncounted(zipPath string) ([]string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var files []string
	for name, file := range countedTables {
		if count, ok := r.Summary.Counts[name]; !ok || count > 0 {
			continue
		}
		hasRows := false
		if err := gtfs.Rows(&zr.Reader, file, func(map[string]string) error { hasRows = true; return gtfs.ErrStop }); err != nil {
			return nil, err
		}
		if hasRows {
			files = append(files, file)
		}
	}
	return files, nil
}

// unreadFiles returns the tables the notice kept the validator from reading. The validator gives at most 1,000 samples
// per notice; when they are cut short, the uncounted tables are added.
// shortcut: a table the validator does not count, such as stop_times.txt, is not named if it only appears after those.
func (n notice) unreadFiles(uncounted []string) []string {
	if n.Severity != "ERROR" || !readingErrors[n.Code] {
		return nil
	}
	var files []string
	for _, raw := range n.SampleNotices {
		var sample struct{ Filename, FieldName string }
		if json.Unmarshal(raw, &sample) != nil || sample.Filename == "" || slices.Contains(files, sample.Filename) ||
			(n.Code == missingField && slices.Contains(checkedAfterReading[sample.Filename], sample.FieldName)) {
			continue
		}
		files = append(files, sample.Filename)
	}
	if n.TotalNotices > len(n.SampleNotices) {
		files = append(files, uncounted...)
	}
	return files
}

// UnreadFiles returns the tables the validator could not read, sorted. The check's other findings and its service
// period are then incomplete.
func (c *Check) UnreadFiles() []string {
	files := []string{}
	for _, f := range c.Findings {
		files = append(files, f.UnreadFiles...)
	}
	slices.Sort(files)
	return slices.Compact(files)
}
