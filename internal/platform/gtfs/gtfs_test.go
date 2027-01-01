package gtfs

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func zipOf(t *testing.T, files map[string]string) *zip.Reader {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return zr
}

func TestRowsAndRewrite(t *testing.T) {
	zr := zipOf(t, map[string]string{
		"stops.txt": "\xEF\xBB\xBFstop_id,stop_name, stop_lat\r\n\r\nS1, \"Merkez, Örnekşehir\",45.6\nS2,\"Say \"\"hi\"\"\"\nS3,Line\n",
	})
	var got []map[string]string
	if err := Rows(zr, "stops.txt", func(r map[string]string) error { got = append(got, r); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0]["stop_name"] != "Merkez, Örnekşehir" || got[0]["stop_lat"] != "45.6" || got[1]["stop_name"] != `Say "hi"` || got[1]["stop_lat"] != "" {
		t.Fatalf("rows %v", got)
	}
	if err := Rows(zr, "missing.txt", func(map[string]string) error { t.Fatal("row"); return nil }); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	err := Rewrite(Find(zr, "stops.txt"), &out, []string{ApproximateColumn},
		func(r map[string]string) bool {
			r["stop_name"] = strings.ToUpper(r["stop_name"])
			return r["stop_id"] != "S3"
		},
		func() []map[string]string { return []map[string]string{{"stop_id": "S4", ApproximateColumn: "1"}} })
	if err != nil {
		t.Fatal(err)
	}
	want := "stop_id,stop_name,stop_lat,tl_approximate\nS1,\"MERKEZ, ÖRNEKŞEHIR\",45.6,\nS2,\"SAY \"\"HI\"\"\",,\nS4,,,1\n"
	if out.String() != want {
		t.Fatalf("rewrite:\n%s", out.String())
	}
}

func TestFindFlattensNestedFolderAndIgnoresMacOSMetadata(t *testing.T) {
	zr := zipOf(t, map[string]string{
		"__MACOSX/gtfs/._stops.txt": "garbage",
		"gtfs/stops.txt":            "stop_id,stop_name\nS1,Konak\n",
	})
	f := Find(zr, "stops.txt")
	if f == nil || f.Name != "gtfs/stops.txt" {
		t.Fatalf("Find = %v, want gtfs/stops.txt", f)
	}
	var names []string
	if err := Rows(zr, "stops.txt", func(r map[string]string) error {
		names = append(names, r["stop_name"])
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != "Konak" {
		t.Fatalf("names = %v, want [Konak]", names)
	}
}
