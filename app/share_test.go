package app

import (
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/model"
)

// share turns the page on, for the app and the website.
func share(h *house) *model.SharePage {
	h.app.checked = time.Now()
	h.app.change(func(s *model.Settings) error {
		s.Share = model.NewShare(s.Things)
		s.Share.On = true
		return nil
	})
	return h.app.settings.Share
}

func (h *house) seen() SharedView {
	h.t.Helper()
	h.app.checked = h.now
	v, err := h.app.sharedView(h.now)
	if err != nil {
		h.t.Fatal(err)
	}
	return v
}

// Only these may ever be on the page. Whoever adds one has to think about who sees it.
func TestSharedFields(t *testing.T) {
	names := func(v any) string {
		list := []string{}
		for i := range reflect.TypeOf(v).NumField() {
			list = append(list, reflect.TypeOf(v).Field(i).Name)
		}
		return strings.Join(list, " ")
	}
	if got := names(SharedView{}) + " | " + names(SharedRow{}); got != "Title Big Mood Note Rows Ago | Name Word Tone Lately" {
		t.Fatal("something new is open to everybody: ", got)
	}
}

func TestSharedPageHasNoSecrets(t *testing.T) {
	h := newHouse(t)
	h.app.change(func(s *model.Settings) error {
		for i := range s.Things {
			s.Things[i].Fix, s.Things[i].About = "SECRETfix", "SECRETabout"
			if s.Things[i].ID == "jelly" {
				s.Things[i].Address = "http://SECRETaddress:8096"
				s.Things[i].Name = "<script>alert(1)</script>"
			}
		}
		return nil
	})
	page := share(h)
	h.fail["jelly"] = true
	h.pass(5 * time.Minute)
	h.app.state("jelly").Why = "SECRETwhy"
	h.app.change(func(s *model.Settings) error {
		s.Share.Note, s.Share.Title = "<img src=x onerror=alert(2)> %ROWS% &amp;", `"><b>Home`
		return nil
	})
	h.app.checked = time.Now()
	server := httptest.NewServer(h.app.routes())
	defer server.Close()
	get := func(path string) (int, string, http.Header) {
		res, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		text, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(text), res.Header
	}
	code, text, head := get("/status/" + page.Link)
	if code != 200 || !strings.Contains(text, "is down") || !strings.Contains(text, "Down for") {
		t.Fatal(code, text)
	}
	if strings.Count(text, "<ul>") != 1 || !strings.Contains(text, "%ROWS% &amp;amp;") {
		t.Error("the note became a part of the page")
	}
	for _, bad := range []string{"SECRET", "<script>alert", "<img", "<b>Home", ">media", "pve", "Manila", "node/", Version + "<", "8096", "%TITLE%", "%LIGHT%"} {
		if strings.Contains(text, bad) {
			t.Errorf("%q is on the page", bad)
		}
	}
	if csp := head.Get("Content-Security-Policy"); strings.Count(csp, "script") != 1 || !strings.Contains(csp, "script-src '"+shareScript+"'") || !strings.Contains(csp, "default-src 'none'") || head.Get("X-Robots-Tag") == "" || head.Get("Set-Cookie") != "" {
		t.Error(head)
	}
	script := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindAllStringSubmatch(text, -1)
	if len(script) != 1 {
		t.Fatal("scripts on the page:", len(script))
	}
	if sum := sha256.Sum256([]byte(script[0][1])); "sha256-"+base64.StdEncoding.EncodeToString(sum[:]) != shareScript {
		t.Error("the browser would not run the script")
	}
	code, live, head := get("/status/" + page.Link + "/now")
	if code != 200 || strings.Contains(live, "SECRET") || strings.Contains(live, onlyOwner) || !strings.Contains(live, "is down") || head.Get("Cache-Control") != "no-store" {
		t.Error(code, live)
	}
	_, _, head = get("/status/" + page.Link)
	same, policy := "", head.Get("Content-Security-Policy")
	for _, path := range []string{"/status/x", "/status/" + page.Link + "0", "/status/" + page.Link[1:], "/status/", "/status/home", "/status/" + strings.Repeat("a", 5000), "/status/..%2f" + page.Link, "/status/" + page.Link + "/x"} {
		code, text, head := get(path)
		if same == "" {
			same = text
		}
		// It waits for the page with the same script, and the browser runs nothing else.
		found := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindAllStringSubmatch(text, -1)
		if len(found) != 1 || found[0][1] != script[0][1] || head.Get("Content-Security-Policy") != policy {
			t.Errorf("%.40s has another script", path)
		}
		if code != 404 || text != same {
			t.Errorf("%.40s gives %d %s", path, code, text)
		}
	}
	for _, off := range []func(*model.Settings){func(s *model.Settings) { s.Share.On = false }, func(s *model.Settings) { s.Trying = true }, func(s *model.Settings) { s.Trying, s.Share.Link = false, model.NewLink() }} {
		h.app.change(func(s *model.Settings) error { off(s); return nil })
		if code, text, _ := get("/status/" + page.Link); code != 404 || text != same {
			t.Error("still open")
		}
		if code, text, _ := get("/status/" + page.Link + "/now"); code != 404 || !strings.Contains(text, "gone") || strings.Contains(text, "Jellyfin") {
			t.Error("still open", text)
		}
		h.app.change(func(s *model.Settings) error { s.Share.On = true; return nil })
	}
	if code, _, head := get("/status/figtree.woff2"); code != 200 || head.Get("Content-Type") != "font/woff2" {
		t.Error("no font", code)
	}
	if code, text, _ := get("/share/page.html"); code == 200 && strings.Contains(text, "{{") {
		t.Error("the page with its empty places is open")
	}
}

func TestSharedWords(t *testing.T) {
	h := newHouse(t)
	h.pass(20 * time.Minute)
	page := share(h)
	if len(page.Things) != 2 || page.Things[0].ID != "jelly" || page.Things[1].ID != "site" {
		t.Fatalf("%+v", page.Things)
	}
	row := func(v SharedView, i int) string { return v.Rows[i].Word }
	if v := h.seen(); v.Big != "Everything works" || v.Mood != "good" || row(v, 0) != "Works" || !strings.HasPrefix(v.Rows[0].Lately, "No problems") {
		t.Fatalf("%+v", v)
	}
	// It is not sure yet, so nothing changes. Then the owner gets a message, and it is down.
	h.fail["site"] = true
	h.pass(20 * time.Second)
	if v := h.seen(); row(v, 1) != "Works" {
		t.Fatal("too soon")
	}
	h.pass(12 * time.Minute)
	if v := h.seen(); v.Big != "example.com is down" || !strings.HasPrefix(row(v, 1), "Down for 1") || !strings.HasPrefix(v.Rows[1].Lately, "Down once") {
		t.Fatalf("%+v", v)
	}
	// A pause of the messages changes nothing, a pause of the thing does.
	pause := func(id string, to int64) {
		h.app.change(func(s *model.Settings) error { s.Paused[id] = to; return nil })
	}
	pause("", h.now.Unix()+9999)
	if v := h.seen(); v.Big != "example.com is down" {
		t.Fatal(v.Big)
	}
	pause("", 0)
	pause("site", h.now.Unix()+9999)
	if v := h.seen(); row(v, 1) != "Being worked on" || v.Big != "Nothing is down" {
		t.Fatalf("%+v", v)
	}
	pause("site", 0)
	h.app.change(func(s *model.Settings) error { s.Things[len(s.Things)-1].OkayOff = true; return nil })
	if v := h.seen(); row(v, 1) != "Off" || v.Big != "Nothing is down" {
		t.Fatalf("%+v", v)
	}
	h.app.change(func(s *model.Settings) error { s.Things[len(s.Things)-1].OkayOff = false; return nil })
	// The server goes away with the app on it.
	h.fail["jelly"], h.fail["media"] = true, true
	h.pass(5 * time.Minute)
	if v := h.seen(); v.Big != "Everything is down" || !strings.HasPrefix(row(v, 0), "Down") {
		t.Fatalf("%+v", v)
	}
	// Without its own internet it does not know.
	h.app.problems = append(h.app.problems, &model.Problem{Thing: model.BlindID, Kind: model.IsBlind})
	if v := h.seen(); v.Big != "Porchlight cannot tell right now" || row(v, 0) != "Not known right now" {
		t.Fatalf("%+v", v)
	}
	h.app.problems = nil
	h.app.checked = h.now.Add(-time.Hour)
	if v, _ := h.app.sharedView(h.now); v.Mood != "wait" || v.Ago != "Checked 1 hour ago" {
		t.Fatalf("%+v", v)
	}
	// A removed thing goes away from the page too, and a double one.
	h.app.change(func(s *model.Settings) error {
		s.Share.Things = []model.Shared{{ID: "gone"}, {ID: "jelly", Name: "Movies"}, {ID: "jelly"}}
		return nil
	})
	if v := h.seen(); len(v.Rows) != 1 || v.Rows[0].Name != "Movies" {
		t.Fatalf("%+v", v)
	}
}

func TestShareSettings(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": word}, 200)
	b.call("PATCH", "/api/share", map[string]any{"on": true}, 404)
	b.call("POST", "/api/share", nil, 200)
	link := h.app.settings.Share.Link
	openBrowser(t, h.app).call("GET", "/status/"+link, nil, 404)
	b.call("GET", "/status/"+link, nil, 200) // the owner may look first
	b.call("PATCH", "/api/share", map[string]any{"on": true, "things": []string{}}, 400)
	b.call("PATCH", "/api/share", map[string]any{"title": " "}, 400)
	b.call("PATCH", "/api/share", map[string]any{"title": strings.Repeat("ä", 41)}, 400)
	b.call("PATCH", "/api/share", map[string]any{"note": strings.Repeat("a", 201)}, 400)
	b.call("PATCH", "/api/share", map[string]any{"on": true, "title": "Family"}, 200)
	b.call("PATCH", "/api/share", map[string]any{"things": []model.Shared{}}, 400)
	// Other settings cannot turn it on or change the link.
	b.call("PATCH", "/api/settings", map[string]any{"share": map[string]any{"link": "x", "on": false}}, 200)
	if s := h.app.settings.Share; !s.On || s.Link != link || s.Title != "Family" {
		t.Fatalf("%+v", s)
	}
	openBrowser(t, h.app).call("GET", "/status/"+link, nil, 200)
	b.call("PATCH", "/api/share", map[string]any{"newLink": true}, 200)
	openBrowser(t, h.app).call("GET", "/status/"+link, nil, 404)
}

func TestNote(t *testing.T) {
	h := newHouse(t)
	h.pass(10 * time.Minute)
	share(h)
	write := func(until int64) {
		h.app.change(func(s *model.Settings) error {
			s.Share.Note, s.Share.Until, s.Share.Seen = "Back at 5", until, false
			return nil
		})
	}
	run := func(long time.Duration) string { h.pass(long); h.app.tidyNote(h.now); return h.app.settings.Share.Note }
	write(model.NoteWorks)
	if run(time.Minute) == "" {
		t.Fatal("nothing was wrong yet, so it waits")
	}
	h.fail["site"] = true
	if run(5*time.Minute) == "" {
		t.Fatal("still down")
	}
	h.fail["site"] = false
	if run(5*time.Minute) != "" {
		t.Fatal("everything works again")
	}
	write(h.now.Unix() + 3600)
	if run(30*time.Minute) == "" || run(40*time.Minute) != "" {
		t.Fatal("it goes away after its time")
	}
	write(0)
	if run(48*time.Hour) == "" {
		t.Fatal("it stays until the owner takes it away")
	}
}

// Only the owner sees the page while it is off, and the line about it is never for others.
func TestSharedPageForTheOwner(t *testing.T) {
	h := newHouse(t)
	h.pass(20 * time.Minute)
	page := share(h)
	h.app.checked = time.Now()
	h.app.change(func(s *model.Settings) error { s.Share.On = false; return nil })
	w := httptest.NewRecorder()
	if err := h.app.signIn(w, httptest.NewRequest("POST", "/", nil)); err != nil {
		t.Fatal(err)
	}
	all := w.Result().Cookies()
	cookie := all[slices.IndexFunc(all, func(c *http.Cookie) bool { return c.Name == cookieName })]
	get := func(owner bool, end string) (int, string) {
		r := httptest.NewRequest("GET", "/status/"+page.Link+end, nil)
		if owner {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.app.routes().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	for _, end := range []string{"", "/now"} {
		if code, text := get(true, end); code != 200 || !strings.Contains(text, onlyOwner) {
			t.Error(end, code, text)
		}
		if code, text := get(false, end); code != 404 || strings.Contains(text, onlyOwner) {
			t.Error(end, code)
		}
	}
	h.app.change(func(s *model.Settings) error { s.Share.On = true; return nil })
	for _, owner := range []bool{true, false} {
		for _, end := range []string{"", "/now"} {
			if code, text := get(owner, end); code != 200 || strings.Contains(text, onlyOwner) {
				t.Error(owner, end, code)
			}
		}
	}
}
