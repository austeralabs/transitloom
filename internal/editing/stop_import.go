package editing

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// StopImportRow is a stop read from a stop list, with the row it came from.
type StopImportRow struct {
	Line      int
	Code      string
	Name      string
	Latitude  float64
	Longitude float64
	// Sign is the stop's sign number; empty when the list has none.
	Sign string
}

// StopImportProblem is a row of a stop list that could not be read.
type StopImportProblem struct {
	Line    int
	Message string
}

const (
	// MaxStopImportCharacters limits a stop list file.
	MaxStopImportCharacters = 5_000_000
	// MaxStopImportRows limits the stops of one file.
	MaxStopImportRows = 20_000

	maxStopNameLength = 200
	maxStopCodeLength = 40
)

// Headers are written the way NormalizeText leaves them.
var (
	stopNameHeaders  = []string{"durak adi", "durak", "ad", "adi", "stop_name", "stop name", "name"}
	latitudeHeaders  = []string{"enlem", "lat", "latitude", "stop_lat", "stop lat", "stop latitude"}
	longitudeHeaders = []string{"boylam", "lon", "lng", "longitude", "stop_lon", "stop lon", "stop lng", "stop longitude"}
	codeHeaders      = []string{"durak kodu", "kod", "stop_id", "stop id"}
	signHeaders      = []string{"tabela no", "tabela", "stop_code", "stop code"}
)

// ReadStopCSV reads a stop list saved from a spreadsheet, with the name, latitude and longitude columns found by
// their headers. It accepts what Excel writes in Turkey too: semicolons and decimal commas.
func ReadStopCSV(text string) ([]StopImportRow, []StopImportProblem, error) {
	if len(text) > MaxStopImportCharacters {
		return nil, nil, errors.New("The file is too large. The limit is 5 MB.")
	}
	records, err := SpreadsheetRecords(text)
	if err != nil {
		return nil, nil, errors.New("The file could not be read.")
	}
	if len(records) == 0 {
		return nil, nil, errors.New("The file is empty.")
	}
	if len(records)-1 > MaxStopImportRows {
		return nil, nil, fmt.Errorf("A file can have at most %d stops.", MaxStopImportRows)
	}

	header := make([]string, len(records[0]))
	for i, h := range records[0] {
		header[i] = NormalizeText(h)
	}
	column := func(names []string) int {
		return slices.IndexFunc(header, func(h string) bool { return slices.Contains(names, h) })
	}
	name, latitude, longitude := column(stopNameHeaders), column(latitudeHeaders), column(longitudeHeaders)
	var missing []string
	for _, c := range []struct {
		index int
		name  string
	}{{name, "name"}, {latitude, "latitude"}, {longitude, "longitude"}} {
		if c.index < 0 {
			missing = append(missing, c.name)
		}
	}
	if len(missing) > 0 {
		return nil, nil, fmt.Errorf("These columns were not found in the file: %s.", strings.Join(missing, ", "))
	}
	code, sign := column(codeHeaders), column(signHeaders)

	var rows []StopImportRow
	var problems []StopImportProblem
	for i, record := range records[1:] {
		if allBlank(record) {
			continue
		}
		index := i + 2
		field := func(col int) string {
			if col >= 0 && col < len(record) {
				return strings.TrimSpace(record[col])
			}
			return ""
		}
		stopCode, stopName, stopSign := field(code), field(name), field(sign)
		lat, latOK := parseCoordinate(field(latitude))
		lon, lonOK := parseCoordinate(field(longitude))
		switch {
		case stopName == "" || utf16Length(stopName) > maxStopNameLength:
			problems = append(problems, StopImportProblem{Line: index, Message: "The stop name is empty or too long."})
		case !latOK || !lonOK || !(lat >= -90 && lat <= 90) || !(lon >= -180 && lon <= 180) || (lat == 0 && lon == 0):
			problems = append(problems, StopImportProblem{Line: index, Message: stopName + ": invalid latitude or longitude."})
		case utf16Length(stopCode) > maxStopCodeLength || utf16Length(stopSign) > maxStopCodeLength:
			problems = append(problems, StopImportProblem{Line: index, Message: stopName + ": the stop code or sign number is too long."})
		default:
			rows = append(rows, StopImportRow{Line: index, Code: stopCode, Name: stopName, Latitude: lat, Longitude: lon, Sign: stopSign})
		}
	}
	return rows, problems, nil
}

// SpreadsheetRecords reads rows of text saved from a spreadsheet, with commas or the semicolons Excel writes in many
// countries (the delimiter is the one the first line uses more of). Values are trimmed. Blank rows are kept, so row
// numbers still match the file.
func SpreadsheetRecords(text string) ([][]string, error) {
	text = strings.TrimLeft(text, "\uFEFF")
	firstLine := text
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		firstLine = text[:i]
	}
	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma = ','
	if strings.Count(firstLine, ";") > strings.Count(firstLine, ",") {
		reader.Comma = ';'
	}
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true

	var out [][]string
	for {
		record, err := reader.Read()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		for i := range record {
			record[i] = strings.TrimSpace(record[i])
		}
		out = append(out, record)
	}
}

// NormalizeText lower-cases text for matching headers and names: Turkish dotted and dotless i both count as i.
func NormalizeText(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "ı", "i")
}

// parseCoordinate reads a coordinate; Turkish Excel writes a decimal comma.
func parseCoordinate(value string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.ReplaceAll(value, ",", "."), 64)
	return v, err == nil
}

// utf16Length counts text the way the panel's limits do, in UTF-16 units.
func utf16Length(s string) int {
	return len(utf16.Encode([]rune(s)))
}
