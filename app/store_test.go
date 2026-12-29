package app

import (
	"compress/gzip"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/store"
)

func rowsOnDisk(t *testing.T, s *store.Store) (n int) {
	t.Helper()
	if err := s.DB.QueryRow("SELECT count(*) FROM history WHERE step = 0").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRowsWaitInMemory(t *testing.T) {
	h := newHouse(t)
	h.pass(4 * time.Minute)
	if n := rowsOnDisk(t, h.app.store); n != 0 {
		t.Fatal("it writes too often:", n)
	}
	line, _ := h.app.store.Line("media", "memory", store.Span{Length: 2 * time.Minute, From: store.StepRaw, Step: 20}, h.now)
	if line[1] == nil || rowsOnDisk(t, h.app.store) == 0 {
		t.Fatal("a graph does not see the newest numbers")
	}
	h.pass(time.Minute)
	before := rowsOnDisk(t, h.app.store)
	if err := h.app.store.Close(); err != nil { // a normal stop loses nothing
		t.Fatal(err)
	}
	s, _, err := store.Open(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if rowsOnDisk(t, s) <= before {
		t.Fatal("the last minute is gone")
	}
	h.app.store = s
}

func TestSqueezeInSteps(t *testing.T) {
	h := newHouse(t)
	for range 14 {
		h.pass(5 * time.Minute)
		if err := h.app.store.Squeeze(h.now, 365); err != nil {
			t.Fatal(err)
		}
	}
	var five, hours int
	h.app.store.DB.QueryRow("SELECT count(*) FROM history WHERE step = 300 AND thing = (SELECT id FROM name WHERE thing = 'media')").Scan(&five)
	h.app.store.DB.QueryRow("SELECT count(*) FROM history WHERE step = 3600 AND thing = (SELECT id FROM name WHERE thing = 'media')").Scan(&hours)
	if five != 14 || hours != 1 {
		t.Fatal(five, hours)
	}
}

func TestPackedPages(t *testing.T) {
	pages := webPages()
	for path, want := range map[string]string{"/": "modulepreload", "/" + Version + "/app.js": "import", "/" + Version + "/style.css": ":root"} {
		for _, packed := range []bool{true, false} {
			r, w := httptest.NewRequest("GET", path, nil), httptest.NewRecorder()
			if packed {
				r.Header.Set("Accept-Encoding", "gzip, br")
			}
			pages(w, r)
			var body io.Reader = w.Body
			if packed != (w.Header().Get("Content-Encoding") == "gzip") {
				t.Fatal(path, "is packed the wrong way")
			}
			if packed {
				body, _ = gzip.NewReader(body)
			}
			if text, _ := io.ReadAll(body); !strings.Contains(string(text), want) {
				t.Fatal(path, "is not what it should be")
			}
		}
	}
	w := httptest.NewRecorder()
	pages(w, httptest.NewRequest("GET", "/v0/app.js", nil))
	if w.Code != 404 {
		t.Fatal("an old page gets new files")
	}
}
