package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/model"
)

func countOf(n int64) *int64 { return &n }

// ward is one server with two drives, and what they say about themselves.
type ward struct {
	*house
	c    *talk
	says map[string]model.Health
	gone map[string]bool
}

func newWard(t *testing.T) *ward {
	h, c := newChat(t)
	h.app.states["media"] = &State{Known: true}
	for id, name := range map[string]string{"a": "WD Red", "b": "Samsung 980"} {
		h.app.store.SaveDrive("media", model.Drive{ID: id, Name: name, Kind: "hdd"})
	}
	return &ward{h, c, map[string]model.Health{"a": {Broken: countOf(0), Unread: countOf(0)}, "b": {Life: countOf(3)}}, map[string]bool{}}
}

// days lets time go by, and the script asks the drives when Porchlight wants it.
func (w *ward) days(n float64) {
	for end := w.now.Add(time.Duration(n * 24 * float64(time.Hour))); w.now.Before(end); w.now = w.now.Add(10 * time.Minute) {
		a := w.app
		a.mu.Lock()
		var here []model.Drive
		for _, d := range []model.Drive{{ID: "a", Name: "WD Red", Kind: "hdd"}, {ID: "b", Name: "Samsung 980", Kind: "nvme"}} {
			if !w.gone[d.ID] {
				here = append(here, d)
			}
		}
		if a.wantsHealth("media", 3, here, w.now) {
			for _, d := range here {
				a.record("media", d.ID).Take(w.says[d.ID], w.now)
				a.saveRecord("media", d.ID)
			}
		}
		st := a.state("media")
		st.Drives = a.rememberDrives("media", here)
		thing, _ := a.settings.Thing("media")
		a.judgeDrives(thing, st, w.now)
		a.judgeHealth(thing, st, w.now)
		a.mu.Unlock()
		a.sendAll(context.Background(), w.now)
	}
}

func (w *ward) count(want int, words string) {
	w.t.Helper()
	if len(w.c.notes) != want {
		for _, n := range w.c.notes {
			w.t.Logf("%+v", n)
		}
		w.t.Fatalf("want %d messages, got %d", want, len(w.c.notes))
	}
	if want > 0 && !strings.Contains(w.c.last().Text, words) {
		w.t.Fatalf("want %q in %q", words, w.c.last().Text)
	}
}

func TestADriveThatGetsWorseEveryDay(t *testing.T) {
	w := newWard(t)
	w.app.settings.Alerts.Remind = 0 // the reminders have their own test
	w.app.files.SaveSettings(w.app.settings)
	w.days(3)
	w.count(0, "")
	for day := int64(1); day <= 60; day++ {
		w.says["a"] = model.Health{Broken: countOf(day * 3), Unread: countOf(day)}
		w.days(1)
	}
	w.count(1, "<b>media: WD Red may fail soon</b>\nIt has 60 places that it cannot read.\nIt has 180 broken places.\nCopy your files from it, then replace it.")
	if got := w.tap(w.c, "know"); got != "Okay. I will only write again if the drive says that it is failing." {
		t.Fatal(got)
	}
	w.says["a"] = model.Health{Broken: countOf(900)}
	w.days(5)
	w.count(1, "You know about it.")
	w.says["a"] = model.Health{Broken: countOf(900), Fails: true}
	w.days(1.1)
	w.count(2, "<b>media: WD Red says that it is failing</b>\nCopy your files from it today")
	if len(w.c.notes[0].Keys) != 0 || strings.Contains(w.c.notes[0].Text, "You know") || len(w.c.last().Keys) != 2 {
		t.Fatalf("%+v", w.c.notes)
	}
	w.start() // a restart tells nothing twice
	w.app.states["media"] = &State{Known: true}
	w.days(20)
	w.count(2, "failing")
	// Then it dies. That is one message, and the old one changes.
	w.gone["a"] = true
	w.days(0.1)
	w.count(3, "<b>media: WD Red is gone</b>")
	if !strings.Contains(w.c.last().Text, "It was failing before, so it may have died.") || w.c.notes[1].Text != "<b>media: WD Red is gone</b>" || len(w.c.notes[1].Keys) != 0 {
		t.Fatalf("%+v", w.c.notes[1])
	}
	w.tap(w.c, "out")
	w.days(3)
	w.count(3, "not watched any more")
	if w.app.health["media"]["a"] != nil {
		t.Fatal("a new drive starts new")
	}
	// The same drive comes back. What it has now is known, and it still fails.
	w.gone["a"] = false
	w.days(0.1)
	w.count(4, "says that it is failing")
}

func TestJumpingAndCalm(t *testing.T) {
	w := newWard(t)
	w.app.settings.Alerts.Remind = 0
	w.days(1.1)
	for range 20 {
		w.says["a"] = model.Health{Unread: countOf(8)}
		w.days(1.2)
		w.says["a"] = model.Health{Unread: countOf(0)}
		w.days(2.5)
	}
	w.count(1, "<b>media: WD Red can read everything again</b>\nKeep a backup.")
	w.says["a"] = model.Health{Broken: countOf(1), Unread: countOf(0)}
	w.days(5)
	w.count(2, "It has 1 broken place.")
	w.days(30)
	w.count(2, "<b>media: WD Red did not get worse for 30 days</b>")
}

func TestTheDriveSaysItIsFineAgain(t *testing.T) {
	w := newWard(t)
	w.app.settings.Alerts.Remind = 0
	w.days(1.1)
	w.says["a"] = model.Health{Fails: true}
	w.days(1.5)
	w.count(1, "says that it is failing")
	w.says["a"] = model.Health{}
	w.days(3)
	w.count(1, "<b>media: WD Red says that it is fine again</b>\nKeep a backup.")
}

func TestWornSSD(t *testing.T) {
	w := newWard(t)
	w.says["b"] = model.Health{Life: countOf(91)}
	w.days(1)
	w.count(1, "<b>media: Samsung 980 is almost worn out</b>\nIt used 91% of its life. Plan a new one.")
	if got := w.tap(w.c, "know"); got != "Okay. I will only write again if it starts to fail." {
		t.Fatal(got)
	}
	w.says["b"] = model.Health{Life: countOf(100)}
	w.days(2)
	w.count(1, "used all of its planned life")
	w.says["b"] = model.Health{Life: countOf(100), Errors: countOf(2)}
	w.days(2)
	w.count(2, "may fail soon")
}

func TestOldBrokenPlacesAreQuiet(t *testing.T) {
	w := newWard(t)
	w.says["a"] = model.Health{Broken: countOf(387)}
	w.days(4)
	w.count(0, "")
	if got := w.app.oldHealth(); len(got) != 1 || got[0] != "media" {
		t.Fatal(got)
	}
	b := openBrowser(t, w.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	b.call("POST", "/api/health/okay", nil, 200)
	if len(w.app.oldHealth()) != 0 {
		t.Fatal("it asks again")
	}
	w.app.settings.Alerts.Health = false
	if w.app.wantsHealth("media", 3, []model.Drive{{ID: "a", Kind: "hdd"}}, w.now.AddDate(0, 0, 9)) {
		t.Fatal("it is off, so no drive is asked")
	}
}

func TestHealthOverTheNetwork(t *testing.T) {
	h := newHouse(t)
	h.app.secrets.Reports = map[string]string{"pve": "key1"}
	routes := h.app.routes()
	send := func(path, key, drive, body string) (int, string) {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("X-Drive", drive)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	report := func(script string) string {
		_, out := send("/api/report", "key1", "", `{"script":`+script+`,"cpu":1,"drives":[{"id":"1","name":"Disk","kind":"hdd"},{"id":"2","name":"USB","kind":"hdd"},{"id":"2","name":"USB","kind":"hdd"}]}`)
		return out
	}
	if out := report("2"); strings.Contains(out, "true,\"health\":true") {
		t.Fatal("an old script cannot do it", out)
	}
	if out := report("3"); !strings.Contains(out, `"health":true`) {
		t.Fatal(out)
	}
	if out := report("3"); strings.Contains(out, `"health":true`) {
		t.Fatal("it asked a minute ago", out)
	}
	good := `{"smart_status":{"passed":false}}`
	for _, one := range []struct {
		key, drive, body string
		code             int
	}{
		{"wrong", "1", good, 401}, {"", "1", good, 401}, {"key1", "9", good, 400}, {"key1", "", good, 400}, {"key1", "1", strings.Repeat("x", 300<<10), 400}, {"key1", "1", good, 200}, {"key1", "2", good, 200},
	} {
		if code, out := send("/api/health", one.key, one.drive, one.body); code != one.code {
			t.Fatal(one.key, one.drive, code, out)
		}
	}
	if !h.app.health["pve"]["1"].Failing || h.app.health["pve"]["2"].Failing || h.app.health["pve"]["2"].Why != model.NoUSB || h.app.health["pve"]["9"] != nil {
		t.Fatalf("%+v", h.app.health["pve"])
	}
	if code, _ := send("/api/things/pve/health", "key1", "", ""); code != http.StatusUnauthorized {
		t.Fatal("anyone can press Check now", code)
	}
}
