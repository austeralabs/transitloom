package editing

import (
	"slices"
	"strings"
	"testing"
)

func TestReadStopCSVWithSemicolonsAndDecimalCommas(t *testing.T) {
	text := "\uFEFFDurak Adı;Enlem;Boylam;Durak Kodu\nKızılay;39,92;32,85;123\n;1;1\n"
	rows, problems, err := ReadStopCSV(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Name != "Kızılay" || rows[0].Latitude != 39.92 || rows[0].Longitude != 32.85 || rows[0].Code != "123" {
		t.Errorf("rows = %+v", rows)
	}
	if len(problems) != 1 || problems[0].Line != 3 {
		t.Errorf("problems = %+v, want one at line 3", problems)
	}
}

func TestReadStopCSVEnglishHeaders(t *testing.T) {
	text := "Stop Name,Stop ID,Stop Code,Latitude,Longitude\nCentral Station,S-101,4021,39.92,32.85\n"
	rows, problems, err := ReadStopCSV(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Fatalf("problems = %+v, want none", problems)
	}
	if len(rows) != 1 || rows[0].Name != "Central Station" || rows[0].Code != "S-101" || rows[0].Sign != "4021" || rows[0].Latitude != 39.92 || rows[0].Longitude != 32.85 {
		t.Errorf("rows = %+v", rows)
	}
}

func TestReadStopCSVStopLngHeader(t *testing.T) {
	text := "Stop Name,Stop Lat,Stop Lng\nCentral Station,39.92,32.85\n"
	rows, problems, err := ReadStopCSV(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Fatalf("problems = %+v, want none", problems)
	}
	if len(rows) != 1 || rows[0].Name != "Central Station" || rows[0].Latitude != 39.92 || rows[0].Longitude != 32.85 {
		t.Errorf("rows = %+v", rows)
	}
}

func TestReadStopCSVMissingColumns(t *testing.T) {
	_, _, err := ReadStopCSV("ad,x\nA,1\n")
	if err == nil || !strings.Contains(err.Error(), "latitude, longitude") {
		t.Fatalf("err = %v, want the missing latitude and longitude columns", err)
	}
}

func TestReadStopCSVBadCoordinate(t *testing.T) {
	rows, problems, err := ReadStopCSV("Name,Lat,Lon\nA,abc,1\n")
	if err != nil || len(rows) != 0 || len(problems) != 1 {
		t.Fatalf("rows=%+v problems=%+v err=%v", rows, problems, err)
	}
}

func TestReadTimetableCSV(t *testing.T) {
	text := "Hat,Yön,Durak,08:00,09:00\n12,Gidiş,A,08:00,08:10\n12,Gidiş,B,08:05,08:15\n"
	lines, problems, err := ReadTimetableCSV(text)
	if err != nil || len(problems) != 0 {
		t.Fatalf("problems=%+v err=%v", problems, err)
	}
	if len(lines) != 1 || lines[0].Name != "12" || !slices.Equal(lines[0].Stops, []string{"A", "B"}) {
		t.Fatalf("lines = %+v", lines)
	}
	if len(lines[0].Trips) != 2 || lines[0].Trips[0][0].Seconds != 28800 {
		t.Errorf("trips = %+v, want two trips starting at 08:00", lines[0].Trips)
	}
}
