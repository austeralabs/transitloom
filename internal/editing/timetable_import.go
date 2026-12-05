package editing

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// TimetableLine is a line read from a timetable: its stops in order, and each trip's times at those stops.
type TimetableLine struct {
	Name      string
	Direction *string
	Stops     []string
	Trips     [][]TimetableCall
}

// TimetableCall is a trip's time at one of a line's stops: the stop's position and the time in seconds.
type TimetableCall struct {
	Position int
	Seconds  int
}

// TimetableProblem is a row that could not be read. Line is the row number in the file; Sheet is set for workbooks.
type TimetableProblem struct {
	Line    int
	Message string
	Sheet   string
}

// TimetableSheet is one sheet of a workbook: the days it runs on, from its name, and its lines.
type TimetableSheet struct {
	Name  string
	Days  [7]bool
	Lines []TimetableLine
}

const (
	// MaxTimetableCharacters limits a timetable file, as the panel's upload does.
	MaxTimetableCharacters = 5_000_000

	maxWorkbookPartBytes = 50_000_000
	maxColumns           = 2000
	maxRows              = 100_000
	maxSheets            = 20
)

var (
	errTimetableTooLarge   = errors.New("The file is too large. The limit is 5 MB.")
	errWorkbookUnreadable  = errors.New("The Excel file could not be read. Save it again as .xlsx.")
	errTimetableEmpty      = errors.New("The file is empty.")
	errTimetableNoLineStop = errors.New("The file has no Line and Stop columns.")
	errTimetableNoTimeCols = errors.New("The file has no columns for trip times.")
	lineHeaders            = []string{"hat", "hat no", "line", "route", "route_short_name"}
	directionHeaders       = []string{"yön", "yon", "direction", "headsign"}
	stopHeaders            = []string{"durak", "durak adi", "stop", "stop_name", "stop_id"}
	weekdays               = [7]bool{true, true, true, true, true, false, false}
	saturday               = [7]bool{false, false, false, false, false, true, false}
	sunday                 = [7]bool{false, false, false, false, false, false, true}
	weekend                = [7]bool{false, false, false, false, false, true, true}
	everyDay               = [7]bool{true, true, true, true, true, true, true}
	daysBySheetName        = map[string][7]bool{
		"hafta içi": weekdays, "hafta ici": weekdays, "weekdays": weekdays, "weekday": weekdays, "mon-fri": weekdays,
		"cumartesi": saturday, "saturday": saturday,
		"pazar": sunday, "sunday": sunday,
		"hafta sonu": weekend, "weekend": weekend,
		"her gün": everyDay, "her gun": everyDay, "daily": everyDay, "every day": everyDay,
	}
	clockPattern = regexp.MustCompile(`^(\d{1,2}):(\d{2})(?::(\d{2}))?$`)
	dottedClock  = regexp.MustCompile(`^(\d{1,2})\.(\d{2})$`)
)

// ReadTimetableWorkbook reads an .xlsx workbook. Each sheet with rows under its header is one set of days, named
// after them; a sheet that is not named after days is reported as a problem.
func ReadTimetableWorkbook(data []byte) ([]TimetableSheet, []TimetableProblem, error) {
	if len(data) > MaxTimetableCharacters*3/4 {
		return nil, nil, errTimetableTooLarge
	}
	sheets, err := readWorkbook(data)
	if err != nil {
		return nil, nil, errWorkbookUnreadable
	}

	var out []TimetableSheet
	var problems []TimetableProblem
	for _, sheet := range sheets {
		if !hasData(sheet.rows) {
			// A sheet with no rows under its header is one the agency left unused, such as a Sunday with no service.
			continue
		}
		days, ok := daysOf(sheet.name)
		if !ok {
			problems = append(problems, TimetableProblem{Message: fmt.Sprintf("Sheet name not understood: %s. Use Weekdays, Saturday, Sunday, Weekend or Daily.", sheet.name)})
			continue
		}
		lines, found, err := readTimetableRows(sheet.rows, true)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, TimetableSheet{Name: sheet.name, Days: days, Lines: lines})
		for _, problem := range found {
			problem.Sheet = sheet.name
			problems = append(problems, problem)
		}
	}
	return out, problems, nil
}

func hasData(rows [][]string) bool {
	for _, row := range rows[min(1, len(rows)):] {
		for _, cell := range row {
			if cell != "" {
				return true
			}
		}
	}
	return false
}

func daysOf(sheet string) ([7]bool, bool) {
	days, ok := daysBySheetName[NormalizeText(sheet)]
	return days, ok
}

// ReadTimetableCSV reads a timetable saved as text, one row per stop, with a column of times for each trip.
func ReadTimetableCSV(text string) ([]TimetableLine, []TimetableProblem, error) {
	if len(text) > MaxTimetableCharacters {
		return nil, nil, errTimetableTooLarge
	}
	records, err := SpreadsheetRecords(text)
	if err != nil {
		return nil, nil, err
	}
	return readTimetableRows(records, false)
}

// readTimetableRows reads the rows of a timetable: the header names the line, direction and stop, and the other
// columns are trip times. excel says the times may be Excel's fractions of a day.
func readTimetableRows(records [][]string, excel bool) ([]TimetableLine, []TimetableProblem, error) {
	if len(records) == 0 {
		return nil, nil, errTimetableEmpty
	}
	header := make([]string, len(records[0]))
	for i, h := range records[0] {
		header[i] = NormalizeText(h)
	}
	column := func(names []string) int {
		return slices.IndexFunc(header, func(h string) bool { return slices.Contains(names, h) })
	}
	line, direction, stop := column(lineHeaders), column(directionHeaders), column(stopHeaders)
	if line < 0 || stop < 0 {
		return nil, nil, errTimetableNoLineStop
	}
	firstTime := max(line, direction, stop) + 1
	if firstTime >= len(header) {
		return nil, nil, errTimetableNoTimeCols
	}

	var problems []TimetableProblem
	type groupRow struct {
		stop  string
		times []string
		line  int
	}
	type group struct {
		line      string
		direction *string
		rows      []groupRow
	}
	var groups []group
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
		lineName, directionName, stopName := field(line), field(direction), field(stop)
		if lineName == "" || stopName == "" {
			problems = append(problems, TimetableProblem{Line: index, Message: "The line or stop is empty."})
			continue
		}

		var directionValue *string
		if directionName != "" {
			directionValue = &directionName
		}
		if len(groups) == 0 || groups[len(groups)-1].line != lineName || !equalString(groups[len(groups)-1].direction, directionValue) {
			groups = append(groups, group{line: lineName, direction: directionValue})
		}
		times := make([]string, 0, len(header)-firstTime)
		for c := firstTime; c < len(header); c++ {
			times = append(times, field(c))
		}
		last := &groups[len(groups)-1]
		last.rows = append(last.rows, groupRow{stop: stopName, times: times, line: index})
	}

	var lines []TimetableLine
	for _, g := range groups {
		var trips [][]TimetableCall
		for c := 0; c < len(header)-firstTime; c++ {
			var calls []TimetableCall
			valid := true
			for position, row := range g.rows {
				text := row.times[c]
				if text == "" {
					continue
				}
				seconds, ok := parseTimetableTime(text, excel)
				if !ok {
					problems = append(problems, TimetableProblem{Line: row.line, Message: "Could not read the time: " + text})
					valid = false
					continue
				}
				// A trip that crosses midnight is written 23:55 then 00:05; GTFS counts on past 24:00.
				for len(calls) > 0 && seconds < calls[len(calls)-1].Seconds {
					seconds += 24 * 3600
				}
				calls = append(calls, TimetableCall{Position: position, Seconds: seconds})
			}
			if valid && len(calls) >= 2 {
				trips = append(trips, calls)
			}
		}

		if len(trips) == 0 {
			problems = append(problems, TimetableProblem{Line: g.rows[0].line, Message: g.line + ": no trip has times at two or more stops."})
			continue
		}
		stops := make([]string, len(g.rows))
		for i, row := range g.rows {
			stops[i] = row.stop
		}
		lines = append(lines, TimetableLine{Name: g.line, Direction: g.direction, Stops: stops, Trips: trips})
	}
	return lines, problems, nil
}

func allBlank(record []string) bool {
	for _, field := range record {
		if strings.TrimSpace(field) != "" {
			return false
		}
	}
	return true
}

func equalString(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// parseTimetableTime reads a time as text, or as an Excel fraction of a day when excel is set.
func parseTimetableTime(text string, excel bool) (int, bool) {
	if excel {
		if fraction, err := strconv.ParseFloat(text, 64); err == nil && fraction >= 0 && fraction < 2 {
			return int(math.RoundToEven(fraction * 86400)), true
		}
	}
	if m := clockPattern.FindStringSubmatch(text); m != nil {
		return clockSeconds(m[1], m[2], m[3])
	}
	if m := dottedClock.FindStringSubmatch(text); m != nil {
		return clockSeconds(m[1], m[2], "0")
	}
	return 0, false
}

func clockSeconds(hours, minutes, seconds string) (int, bool) {
	h, _ := strconv.Atoi(hours)
	m, _ := strconv.Atoi(minutes)
	s, _ := strconv.Atoi(seconds)
	if h > 23 || m > 59 || s > 59 {
		return 0, false
	}
	return h*3600 + m*60 + s, true
}

// worksheet is one sheet of a workbook with its cells as text.
type worksheet struct {
	name string
	rows [][]string
}

// readWorkbook reads the sheets of an .xlsx file: the zip's parts, with the shared strings the cells refer to.
func readWorkbook(data []byte) ([]worksheet, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	part := func(name string) (*zip.File, error) {
		for _, f := range zr.File {
			if f.Name == name {
				if f.UncompressedSize64 > maxWorkbookPartBytes {
					return nil, fmt.Errorf("%s is too large", name)
				}
				return f, nil
			}
		}
		return nil, fmt.Errorf("%s is missing", name)
	}

	var shared []string
	if f := zipEntry(zr, "xl/sharedStrings.xml"); f != nil {
		if shared, err = readSharedStrings(f); err != nil {
			return nil, err
		}
	}

	relsFile, err := part("xl/_rels/workbook.xml.rels")
	if err != nil {
		return nil, err
	}
	var rels xlsxRelationships
	if err := decodePart(relsFile, &rels); err != nil {
		return nil, err
	}
	targets := make(map[string]string, len(rels.Relationships))
	for _, r := range rels.Relationships {
		targets[r.ID] = r.Target
	}

	bookFile, err := part("xl/workbook.xml")
	if err != nil {
		return nil, err
	}
	var book xlsxWorkbook
	if err := decodePart(bookFile, &book); err != nil {
		return nil, err
	}
	sheets := book.Sheets
	if len(sheets) > maxSheets {
		sheets = sheets[:maxSheets]
	}

	var out []worksheet
	for _, sheet := range sheets {
		target, ok := targets[sheet.RID]
		if !ok {
			return nil, fmt.Errorf("sheet %s has no target", sheet.Name)
		}
		path := "xl/" + target
		if strings.HasPrefix(target, "/") {
			path = target[1:]
		}
		sheetFile, err := part(path)
		if err != nil {
			return nil, err
		}
		rows, err := readSheet(sheetFile, shared)
		if err != nil {
			return nil, err
		}
		out = append(out, worksheet{name: sheet.Name, rows: rows})
	}
	return out, nil
}

func zipEntry(zr *zip.Reader, name string) *zip.File {
	for _, f := range zr.File {
		if f.Name == name {
			return f
		}
	}
	return nil
}

type xlsxRelationships struct {
	Relationships []struct {
		ID     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
	} `xml:"Relationship"`
}

type xlsxWorkbook struct {
	Sheets []struct {
		Name string `xml:"name,attr"`
		RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
	} `xml:"sheets>sheet"`
}

// decodePart reads a small part of the workbook into v.
func decodePart(f *zip.File, v any) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return xml.NewDecoder(rc).Decode(v)
}

// readSharedStrings returns the workbook's shared strings. Every text inside a string counts, phonetic guides too.
func readSharedStrings(f *zip.File) ([]string, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	dec := xml.NewDecoder(rc)
	var out []string
	var current strings.Builder
	inString := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch {
			case t.Name.Local == "si":
				inString = true
				current.Reset()
			case t.Name.Local == "t" && inString:
				text, err := readText(dec)
				if err != nil {
					return nil, err
				}
				current.WriteString(text)
			}
		case xml.EndElement:
			if t.Name.Local == "si" {
				inString = false
				out = append(out, current.String())
			}
		}
	}
}

// readSheet reads a worksheet's rows. Excel leaves out empty rows, so a row keeps its number as its position.
func readSheet(f *zip.File, shared []string) ([][]string, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	dec := xml.NewDecoder(rc)
	var rows [][]string
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return rows, nil
		}
		if err != nil {
			return nil, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "row" {
			continue
		}
		number := len(rows) + 1
		if r := attr(start, "r"); r != "" {
			if number, err = strconv.Atoi(r); err != nil {
				return nil, err
			}
		}
		if number > maxRows {
			return nil, errors.New("too many rows")
		}
		for len(rows) < number-1 {
			rows = append(rows, []string{})
		}
		cells, err := readRow(dec, shared)
		if err != nil {
			return nil, err
		}
		rows = append(rows, cells)
	}
}

// readRow reads the cells of a row up to its end.
func readRow(dec *xml.Decoder, shared []string) ([]string, error) {
	var cells []string
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local != "c" {
				if err := dec.Skip(); err != nil {
					return nil, err
				}
				continue
			}
			cells, err = readCell(dec, t, cells, shared)
			if err != nil {
				return nil, err
			}
		case xml.EndElement:
			if t.Name.Local == "row" {
				return cells, nil
			}
		}
	}
}

// readCell stores one cell's text in its column, which is the one its reference names or else the next one.
func readCell(dec *xml.Decoder, start xml.StartElement, cells []string, shared []string) ([]string, error) {
	column := len(cells)
	if reference := attr(start, "r"); reference != "" {
		column = 0
		for _, letter := range strings.ToUpper(reference) {
			if letter < 'A' || letter > 'Z' {
				break
			}
			column = min(column*26+int(letter-'A')+1, maxColumns+1)
		}
		column--
	}
	if column >= maxColumns {
		return nil, errors.New("too many columns")
	}
	for len(cells) <= column {
		cells = append(cells, "")
	}

	var value, inline string
	hasValue := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "v":
				if hasValue {
					if err := dec.Skip(); err != nil {
						return nil, err
					}
					continue
				}
				hasValue = true
				if value, err = readText(dec); err != nil {
					return nil, err
				}
			case "is":
				text, err := readInline(dec)
				if err != nil {
					return nil, err
				}
				inline += text
			default:
				if err := dec.Skip(); err != nil {
					return nil, err
				}
			}
		case xml.EndElement:
			if t.Name.Local == "c" {
				switch attr(start, "t") {
				case "s":
					index, err := strconv.Atoi(value)
					if err != nil || index < 0 || index >= len(shared) {
						return nil, errors.New("shared string out of range")
					}
					cells[column] = strings.TrimSpace(shared[index])
				case "inlineStr":
					cells[column] = strings.TrimSpace(inline)
				default:
					cells[column] = strings.TrimSpace(value)
				}
				return cells, nil
			}
		}
	}
}

// readInline returns the text of an inline string: every text element inside it.
func readInline(dec *xml.Decoder) (string, error) {
	var sb strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "t" {
				text, err := readText(dec)
				if err != nil {
					return "", err
				}
				sb.WriteString(text)
			} else if err := dec.Skip(); err != nil {
				return "", err
			}
		case xml.EndElement:
			if t.Name.Local == "is" {
				return sb.String(), nil
			}
		}
	}
}

// readText returns the character data of the element that was just started, up to its end.
func readText(dec *xml.Decoder) (string, error) {
	var sb strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.CharData:
			sb.Write(t)
		case xml.StartElement:
			if err := dec.Skip(); err != nil {
				return "", err
			}
		case xml.EndElement:
			return sb.String(), nil
		}
	}
}

func attr(start xml.StartElement, name string) string {
	for _, a := range start.Attr {
		if a.Name.Local == name && a.Name.Space == "" {
			return a.Value
		}
	}
	return ""
}
