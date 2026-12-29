package feed

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParse_OK(t *testing.T) {
	d, err := Parse(read(t, "ok.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Items) != 3 || d.GeneratedAt != 1767225600 || d.Now != 1767225630 || d.Since != 1767139200 {
		t.Fatalf("%+v", d)
	}
	if d.Incident() || d.Count(Warn) != 1 || d.Count(OK) != 2 {
		t.Fatalf("counts wrong: %+v", d)
	}
	if it, ok := d.Find("BACKUP"); !ok || it.Value != "27h ago" || it.State != Warn {
		t.Fatalf("find: %+v %v", it, ok)
	}
	if _, ok := d.Find("nope"); ok {
		t.Fatal("found a missing item")
	}
}

func TestParse_Down(t *testing.T) {
	d, err := Parse(read(t, "down.json"))
	if err != nil || !d.Incident() || d.Note != "alert sent 12:03" {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestParse_Rejects(t *testing.T) {
	many := `{"items":[` + strings.Repeat(`{"label":"a","state":"ok"},`, MaxItems) + `{"label":"a","state":"ok"}]}`
	cases := map[string]error{
		`{"items":[`:                             ErrBadJSON,
		`{}`:                                     ErrBadJSON, // items is required
		`{"items":null}`:                         ErrBadJSON,
		`{"v":2,"items":[]}`:                     ErrVersion,
		`{"items":[{"label":"","state":"ok"}]}`:  ErrBadJSON,
		`{"items":[{"label":"a","state":"OK"}]}`: ErrBadJSON, // unknown state: never guess
		`{"items":[{"label":"a"}]}`:              ErrBadJSON,
		`{"generated_at":-5,"items":[]}`:         ErrBadJSON,
		many:                                     ErrBadJSON,
		`{"items":[],"pad":"` + strings.Repeat("x", MaxBytes) + `"}`: ErrBadJSON,
	}
	for in, want := range cases {
		if _, err := Parse([]byte(in)); !errors.Is(err, want) {
			t.Errorf("Parse(%.40q) = %v, want %v", in, err, want)
		}
	}
	if d, err := Parse([]byte(`{"items":[]}`)); err != nil || d.Incident() {
		t.Fatalf("empty items must be a valid, quiet document: %v", err)
	}
}

func clockAt(sec int64) func() time.Time { return func() time.Time { return time.Unix(sec, 0) } }

func TestFetch_FileUsesDocumentClock(t *testing.T) {
	f := &Fetcher{File: "testdata/ok.json", Clock: clockAt(1767229999)} // local clock is off; "now" wins
	r, err := f.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Ref != 1767225630 || r.Age != 30*time.Second {
		t.Fatalf("ref=%d age=%v", r.Ref, r.Age)
	}
}

func TestFetch_FileWithoutNowUsesLocalClock(t *testing.T) {
	f := &Fetcher{File: "testdata/down.json", Clock: clockAt(1767225600 + 90)}
	r, err := f.Fetch(context.Background())
	if err != nil || r.Age != 90*time.Second || r.Ref != 1767225690 {
		t.Fatalf("ref=%d age=%v err=%v", r.Ref, r.Age, err)
	}
}

func TestFetch_FileWithoutTimestampsUsesMtime(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.json")
	if err := os.WriteFile(p, []byte(`{"items":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	mt := time.Unix(1767225600, 0)
	if err := os.Chtimes(p, mt, mt); err != nil {
		t.Fatal(err)
	}
	r, err := (&Fetcher{File: p, Clock: clockAt(1767225600 + 600)}).Fetch(context.Background())
	if err != nil || r.Age != 10*time.Minute {
		t.Fatalf("age=%v err=%v", r.Age, err)
	}
}

func TestFetch_MissingFile(t *testing.T) {
	_, err := (&Fetcher{File: filepath.Join(t.TempDir(), "nope.json")}).Fetch(context.Background())
	if !errors.Is(err, ErrNoFile) || ErrLabel(err) != "no file" {
		t.Fatalf("err=%v label=%q", err, ErrLabel(err))
	}
}

func TestFetch_URL(t *testing.T) {
	var gotAuth string
	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch mode {
		case "ok":
			w.Write(read(t, "ok.json"))
		case "500":
			http.Error(w, "boom", http.StatusInternalServerError)
		case "html":
			w.Write([]byte("<html>login</html>"))
		case "slow":
			time.Sleep(300 * time.Millisecond)
		case "bare":
			w.Write([]byte(`{"items":[{"label":"a","state":"ok","value":"1"}]}`))
		}
	}))
	defer srv.Close()
	f := &Fetcher{URL: srv.URL, Headers: map[string]string{"Authorization": "Bearer test"}, Timeout: 2 * time.Second, Clock: clockAt(1767225700)}

	r, err := f.Fetch(context.Background())
	if err != nil || len(r.Doc.Items) != 3 || gotAuth != "Bearer test" || r.Age != 30*time.Second {
		t.Fatalf("ok: %+v err=%v auth=%q", r, err, gotAuth)
	}
	mode = "bare" // no timestamps over HTTP: age 0, local clock as reference
	if r, err = f.Fetch(context.Background()); err != nil || r.Age != 0 || r.Ref != 1767225700 {
		t.Fatalf("bare: age=%v ref=%d err=%v", r.Age, r.Ref, err)
	}
	mode = "500"
	if _, err = f.Fetch(context.Background()); !errors.Is(err, ErrHTTP) || ErrLabel(err) != "http status" {
		t.Fatalf("500: %v", err)
	}
	mode = "html"
	if _, err = f.Fetch(context.Background()); !errors.Is(err, ErrBadJSON) || ErrLabel(err) != "bad data" {
		t.Fatalf("html: %v", err)
	}
	mode = "slow"
	f.Timeout = 50 * time.Millisecond
	if _, err = f.Fetch(context.Background()); !errors.Is(err, ErrTimeout) || ErrLabel(err) != "timeout" {
		t.Fatalf("slow: %v", err)
	}
	srv.Close()
	f.Timeout = 2 * time.Second
	if _, err = f.Fetch(context.Background()); !errors.Is(err, ErrRefused) || ErrLabel(err) != "refused" {
		t.Fatalf("closed: %v", err)
	}
}

func TestErrLabel_Other(t *testing.T) {
	if ErrLabel(errors.New("x")) != "error" || ErrLabel(ErrVersion) != "bad data" {
		t.Fatal("labels")
	}
}
