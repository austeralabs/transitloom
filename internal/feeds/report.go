package feeds

import (
	"archive/zip"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/austeralabs/transitloom/internal/platform/gtfs"
)

var explanations = map[string]string{
	RejectDownloadFailed:    "The file could not be downloaded.",
	RejectTooLarge:          "The file exceeds the allowed size.",
	RejectNotAZip:           "The link does not return a valid GTFS (ZIP) file.",
	RejectValidatorFailed:   "The file could not be validated; the validator did not finish.",
	RejectValidationFailed:  "Validation found blocking problems.",
	"foreign_key_violation": "A record points to another record that is not in the file.",
	"stop_time_with_arrival_before_previous_departure_time": "An arrival at a stop appears before the departure from the previous stop.",
	"stop_time_with_only_arrival_or_departure_time":         "A stop has an arrival time without a departure time, or a departure time without an arrival time.",
	"stop_time_with_departure_before_arrival_time":          "A departure from a stop appears before the arrival at the same stop.",
	"expired_calendar":               "There is an expired trip calendar.",
	noServiceSoon:                    "The regular timetable does not cover all of the next 7 days.",
	"invalid_url":                    "A web address is invalid. The agency's address must be a real address starting with https://.",
	"invalid_email":                  "An email address is invalid.",
	"invalid_phone_number":           "A phone number is invalid. Correct the number in the agency details.",
	"invalid_timezone":               "The time zone is invalid. Choose a time zone from the list in the agency details.",
	"invalid_language_code":          "The language code is invalid. Enter a code such as en or tr in the agency details.",
	"missing_recommended_file":       "A recommended GTFS file is missing.",
	"missing_recommended_field":      "A recommended field is empty.",
	"mixed_case_recommended_field":   "A text field uses non-standard capitalization.",
	"unusable_trip":                  "A trip cannot be used because it has too few stop times.",
	"unused_trip":                    "There is a trip with no stop times.",
	"unused_shape":                   "There is a route shape that no trip uses.",
	"stop_too_far_from_shape":        "A stop is too far from the route shape.",
	"stops_match_shape_out_of_order": "The stop order does not match the route shape.",
	"fast_travel_between_far_stops":  "The speed between two stops is not realistic.",
}

// Explain says in plain English what a notice or rejection code means.
func Explain(code string) string {
	if text, ok := explanations[code]; ok {
		return text
	}
	return "A finding with no explanation yet."
}

// RejectionText says in plain English why a rejected check's file was not accepted.
func (c *Check) RejectionText() string {
	if c.RejectionCode != "" && c.RejectionCode != RejectValidationFailed {
		return Explain(c.RejectionCode)
	}
	noService := slices.ContainsFunc(c.Findings, func(f Finding) bool { return f.Code == noServiceSoon })
	if noService && total(c, "ERROR") == 0 {
		if (c.ServiceEnd != nil && c.ServiceEnd.Before(c.CheckedForDate)) ||
			(c.ServiceStart != nil && c.ServiceStart.After(c.CheckedForDate.AddDate(0, 0, 7))) {
			return "No trips are valid for the next 7 days."
		}
		return Explain(noServiceSoon)
	}
	return Explain(RejectValidationFailed)
}

// correction is how the file the panel built differs from the source's file.
type correction struct {
	files          []string
	trips, removed int
}

// correctionOf compares a file the panel built with the source's file it was built from. It returns nil when their
// contents are the same, and for a feed with no source, whose data was all entered in the panel.
func (m *Module) correctionOf(ctx context.Context, c *Check) (*correction, error) {
	if c.Source != SourcePanel || c.StoredPath == "" {
		return nil, nil
	}
	path, source, err := m.UpstreamFile(ctx, c.FeedID)
	if err != nil || path == "" || source == SourceBlank {
		return nil, err
	}
	before, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer before.Close()
	after, err := zip.OpenReader(filepath.Join(m.dir, c.StoredPath))
	if err != nil {
		return nil, err
	}
	defer after.Close()

	var d correction
	for _, f := range after.File {
		old := gtfs.Find(&before.Reader, f.Name)
		if old == nil || old.CRC32 != f.CRC32 || old.UncompressedSize64 != f.UncompressedSize64 {
			d.files = append(d.files, f.Name)
		}
	}
	if len(d.files) == 0 {
		return nil, nil
	}
	slices.Sort(d.files)
	had, err := tripIDs(&before.Reader)
	if err != nil {
		return nil, err
	}
	kept, err := tripIDs(&after.Reader)
	if err != nil {
		return nil, err
	}
	d.trips = len(had)
	for id := range had {
		if !kept[id] {
			d.removed++
		}
	}
	return &d, nil
}

func tripIDs(zr *zip.Reader) (map[string]bool, error) {
	set := map[string]bool{}
	err := gtfs.Rows(zr, "trips.txt", func(row map[string]string) error {
		set[row["trip_id"]] = true
		return nil
	})
	return set, err
}

// Report renders the latest check of each feed of the city as a Markdown quality report.
func (m *Module) Report(ctx context.Context, cityID, cityName string) (string, error) {
	feeds, err := m.ByCity(ctx, cityID)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: GTFS data quality report\n\n", cityName)
	if len(feeds) == 0 {
		b.WriteString("No data has been checked yet.\n")
		return b.String(), nil
	}

	latest := make([]*Check, len(feeds))
	corrected := make([]*correction, len(feeds))
	for i, f := range feeds {
		if latest[i], err = m.Latest(ctx, f.ID); err != nil {
			return "", err
		}
		if latest[i] == nil {
			continue
		}
		if corrected[i], err = m.correctionOf(ctx, latest[i]); err != nil {
			return "", err
		}
	}

	b.WriteString("| Data | Result | Checked on | Service period | Errors | Warnings |\n")
	b.WriteString("|---|---|---|---|---|---|\n")
	for i, f := range feeds {
		c := latest[i]
		if c == nil {
			continue
		}
		result := "Rejected"
		if c.Status == Accepted {
			result = "Accepted"
		}
		if corrected[i] != nil {
			result += " (corrected)"
		}
		if len(c.UnreadFiles()) > 0 {
			result += " (incomplete check)"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %d | %d |\n", f.Name, result, day(&c.CheckedForDate), servicePeriod(c),
			total(c, "ERROR"), total(c, "WARNING"))
	}

	for i, f := range feeds {
		c := latest[i]
		if c == nil {
			continue
		}
		fmt.Fprintf(&b, "\n## %s\n\nSource: `%s`\n\n", f.Name, c.Source)
		if d := corrected[i]; d != nil {
			fmt.Fprintf(&b, "**Corrected in Transitloom:** this is not the source's file. Automatic repairs or panel edits changed %s. Trips removed: %d of %d.\n\n",
				codeList(d.files), d.removed, d.trips)
		}
		if c.RejectionCode != "" {
			fmt.Fprintf(&b, "**Rejected because:** %s\n\n", c.RejectionText())
		}
		if unread := c.UnreadFiles(); len(unread) > 0 {
			fmt.Fprintf(&b, "**Incomplete check:** the validator could not read %s and treated it as empty. It skipped the checks that need it, so the other counts and the service period are incomplete.\n\n", codeList(unread))
		}
		if c.Status == Accepted && len(c.Findings) == 0 {
			b.WriteString("No findings.\n")
		}

		findings := append([]Finding(nil), c.Findings...)
		sort.SliceStable(findings, func(i, j int) bool {
			ei, ej := findings[i].Severity == "ERROR", findings[j].Severity == "ERROR"
			if ei != ej {
				return ei
			}
			return findings[i].Count > findings[j].Count
		})
		for _, fi := range findings {
			label := "Info"
			switch fi.Severity {
			case "ERROR":
				label = "Error"
			case "WARNING":
				label = "Warning"
			}
			fmt.Fprintf(&b, "- **%s** (%d records): %s `%s`\n", label, fi.Count, Explain(fi.Code), fi.Code)
			if fi.Severity == "ERROR" {
				fmt.Fprintf(&b, "  - Examples: `%s`\n", fi.Samples)
			}
		}
	}

	b.WriteString("\nThis report checks the data's technical consistency and date validity; it does not confirm that trips match what happens on the street.\n")
	return b.String(), nil
}

func codeList(files []string) string {
	return "`" + strings.Join(files, "`, `") + "`"
}

func day(d *time.Time) string {
	if d == nil {
		return "unknown"
	}
	return d.Format(dateLayout)
}

func servicePeriod(c *Check) string {
	if c.ServiceStart == nil && c.ServiceEnd == nil {
		return "unknown"
	}
	return day(c.ServiceStart) + " – " + day(c.ServiceEnd)
}

func total(c *Check, severity string) int {
	n := 0
	for _, f := range c.Findings {
		if f.Severity == severity {
			n += f.Count
		}
	}
	return n
}
