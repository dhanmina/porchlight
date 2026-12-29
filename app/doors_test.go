package app

import (
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every address needs a sign-in, except the ones in this list. A new open one needs a line
// here, so nobody opens a door by mistake.
var openDoors = []string{
	"GET /api/hello", "POST /api/start", "POST /api/login", "POST /api/login/code", // before the sign-in
	"POST /api/restore/use", "POST /api/restore", // only while there is no password, or signed in
	"POST /api/report", "POST /api/health", "GET /script/{key}", // the script, with its own key
	"POST /updater",                                              // the helper, with its own key
	"GET /watch.sh", "GET /healthz", "GET /status/figtree.woff2", // nothing private
	"GET /status/{link}", "GET /status/{link}/now", // the page for other people, with a link that nobody can guess
	"/api/", "/status/", "/", // not found, and the empty page
}

func TestDoors(t *testing.T) {
	source, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	h := newHouse(t)
	h.app.secrets.Password = "x"
	page := h.app.routes()
	id := regexp.MustCompile(`\{\w+\}`)
	private := 0
	for _, m := range regexp.MustCompile(`(private|open|mux\.HandleFunc)\("([^"]+)"`).FindAllStringSubmatch(string(source), -1) {
		if m[1] != "private" {
			if !slices.Contains(openDoors, m[2]) {
				t.Errorf("%s is open", m[2])
			}
			continue
		}
		private++
		method, path, _ := strings.Cut(id.ReplaceAllString(m[2], "media"), " ")
		w := httptest.NewRecorder()
		page.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader("{}")))
		if w.Code != 401 || strings.Contains(w.Body.String(), "Jellyfin") {
			t.Errorf("%s gives %d", m[2], w.Code)
		}
	}
	if private < 40 {
		t.Fatal("only", private, "private addresses found")
	}
	for _, door := range []string{"POST /api/restore", "POST /api/restore/use", "POST /updater", "POST /api/report", "POST /api/health", "GET /script/wrong", "GET /status/wrong", "GET /status/", "POST /api/login/code"} {
		method, path, _ := strings.Cut(door, " ")
		w := httptest.NewRecorder()
		page.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader("{}")))
		if w.Code != 401 && w.Code != 403 && w.Code != 404 && w.Code != 410 {
			t.Errorf("%s gives %d to a stranger", door, w.Code)
		}
	}
}
