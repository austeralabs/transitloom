package feeds

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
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
	noServiceSoon:                    "No trips are valid for the next 7 days.",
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
	for i, f := range feeds {
		if latest[i], err = m.Latest(ctx, f.ID); err != nil {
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
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %d | %d |\n", f.Name, result, day(&c.CheckedForDate), servicePeriod(c),
			total(c, "ERROR"), total(c, "WARNING"))
	}

	for i, f := range feeds {
		c := latest[i]
		if c == nil {
			continue
		}
		fmt.Fprintf(&b, "\n## %s\n\nSource: `%s`\n\n", f.Name, c.Source)
		if c.RejectionCode != "" {
			fmt.Fprintf(&b, "**Rejected because:** %s\n\n", Explain(c.RejectionCode))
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
