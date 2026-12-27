package app

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

// helper talks like the one in swap/helper.go.
func helper(t *testing.T, b *browser, key, say string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", b.base+"/updater", strings.NewReader(url.Values{"say": {say}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Error(err) // not Fatal, this also runs beside the test
		return 0, ""
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, strings.TrimSpace(string(out))
}

func asVersion(t *testing.T, version string) {
	was := Version
	Version = version
	t.Cleanup(func() { Version = was })
}

func newVersion(h *house) {
	h.app.update.Release = check.Release{Version: "v1.11", News: []string{"Jobs"}}
}

func TestUpdateFromThePage(t *testing.T) {
	asVersion(t, "v1.10")
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "a long password"}, 200)
	if code, _ := helper(t, b, "", "hello"); code != 401 {
		t.Fatal("a helper without a key got", code)
	}
	b.call("POST", "/api/update/now", nil, 400) // no helper yet
	if err := h.app.makeUpdaterKey(); err != nil {
		t.Fatal(err)
	}
	key := h.app.secrets.UpdateKey
	if code, _ := helper(t, b, key+"0", "hello"); code != 401 {
		t.Fatal("a wrong key got", code)
	}
	if code, said := helper(t, b, key, "hello"); code != 200 || said != "thanks" {
		t.Fatal(code, said)
	}
	b.call("POST", "/api/update/now", nil, 400) // nothing newer
	newVersion(h)

	// The helper asks first, and the answer comes when the button is pressed.
	answer := make(chan string)
	go func() { _, said := helper(t, b, key, ""); answer <- said }()
	time.Sleep(50 * time.Millisecond)
	b.call("POST", "/api/update/now", nil, 200)
	select {
	case said := <-answer:
		if said != "update v1.11" {
			t.Fatal(said)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the helper heard nothing")
	}

	step := func(want string) {
		t.Helper()
		h.app.mu.Lock()
		defer h.app.mu.Unlock()
		if got := h.app.updateStep(); got != want {
			t.Fatalf("step %q, want %q", got, want)
		}
	}
	step("download")
	helper(t, b, key, "step copy")
	step("copy")

	// The new version did not work, so this is the old one again.
	h.app.secrets.Updating.At -= 3600 // it started before us
	h.app.files.SaveSecrets(h.app.secrets)
	h.start()
	step("back")
	b = openBrowser(t, h.app)
	helper(t, b, key, "failed v1.11 It stopped.")
	h.app.mu.Lock()
	last, busy, ready := h.app.secrets.LastUpdate, h.app.secrets.Updating, h.app.ready()
	h.app.mu.Unlock()
	if busy != nil || last == nil || last.OK || last.Why != "It stopped." || !ready {
		t.Fatalf("busy %v, last %+v, ready %v", busy, last, ready)
	}

	// This time it works, but the helper loses its power before it can say so.
	b.call("POST", "/api/login", map[string]string{"password": "a long password"}, 200)
	b.call("POST", "/api/update/now", nil, 200)
	Version = "v1.11"
	h.start()
	b = openBrowser(t, h.app)
	step("check")
	go helper(t, b, key, "")
	time.Sleep(100 * time.Millisecond)
	h.app.mu.Lock()
	last, busy = h.app.secrets.LastUpdate, h.app.secrets.Updating
	h.app.mu.Unlock()
	if busy != nil || !last.OK {
		t.Fatalf("busy %v, last %+v", busy, last)
	}
	close(h.app.closing) // its question is still open
}

func TestUpdateAtNight(t *testing.T) {
	asVersion(t, "v1.10")
	h := newHouse(t)
	three := time.Date(2026, 12, 27, 19, 10, 0, 0, time.UTC) // 3:10 AM in Manila
	order := func(now time.Time) bool {
		h.app.secrets.Helper = now.Unix()
		h.app.updateAtNight(now)
		job := h.app.secrets.Updating
		h.app.secrets.Updating = nil
		return job != nil && job.Auto && job.Version == "v1.11"
	}
	h.app.secrets.UpdateKey = "k"
	h.app.settings.AutoHour = 3
	newVersion(h)
	if order(three) {
		t.Fatal("nobody asked for this")
	}
	h.app.settings.AutoUpdate = true
	if !order(three) {
		t.Fatal("no update at night")
	}
	if order(three.Add(6 * time.Hour)) {
		t.Fatal("an update in the middle of the day")
	}
	h.app.problems = append(h.app.problems, &model.Problem{ID: 1})
	if order(three) {
		t.Fatal("an update while something is wrong")
	}
	h.app.problems = nil
	h.app.secrets.LastUpdate = &model.UpdateResult{Version: "v1.11"}
	if order(three) {
		t.Fatal("tried a broken version again")
	}
	h.app.update.Release.Version = "v1.12"
	h.app.secrets.Helper = three.Unix()
	if h.app.updateAtNight(three); h.app.secrets.Updating == nil {
		t.Fatal("the version after a broken one must come")
	}

	// A helper that went away in the middle must not block the page for ever.
	h.app.lostUpdate(t.Context(), three.Add(time.Minute))
	if h.app.secrets.Updating == nil {
		t.Fatal("gave up too early")
	}
	h.app.lostUpdate(t.Context(), three.Add(time.Hour))
	if h.app.secrets.Updating != nil {
		t.Fatal("still waiting")
	}
	h.want(1, "The update to v1.12 did not work", "v1.10 is running again")
}

func TestOneMessageForAnUpdate(t *testing.T) {
	asVersion(t, "v1.10")
	h := newHouse(t)
	newVersion(h)
	h.app.tellUpdate(t.Context())
	h.want(1, "Porchlight v1.11 is ready", "You have v1.10.", "• Jobs", "press")
	h.app.finishNote(t.Context(), h.now)
	h.want(1, "is ready") // nothing happened yet

	Version = "v1.11"
	h.start()
	h.phone.offline.Store(true)
	h.app.finishNote(t.Context(), h.now)
	h.phone.offline.Store(false)
	h.app.finishNote(t.Context(), h.now)
	h.want(1, "Porchlight is updated to v1.11", "It was v1.10.", "• Jobs")
	if h.app.secrets.UpdateNote != nil {
		t.Fatal("it would change the message again and again")
	}
}

func TestUpdateNotice(t *testing.T) {
	asVersion(t, "v1.10")
	h := newHouse(t)
	want := func(notice, when string) {
		t.Helper()
		if got := h.app.updateNotice(h.now); got != notice {
			t.Errorf("%s: %q, want %q", when, got, notice)
		}
	}
	want("", "nothing new")
	newVersion(h)
	want("ready", "a new version")
	h.app.settings.Skip = "v1.11"
	want("", "skipped")
	h.app.settings.Skip = ""
	h.app.settings.AutoUpdate, h.app.secrets.UpdateKey, h.app.secrets.Helper = true, "k", h.now.Unix()
	want("", "it comes at night anyway")
	h.app.secrets.LastUpdate = &model.UpdateResult{Version: "v1.11", At: h.now.Unix()}
	want("failed", "it did not work")
	h.app.secrets.LastUpdate.Seen = true
	want("", "the owner knows that it did not work")
	h.app.settings.AutoUpdate = false
	h.app.update.Version = "v1.12"
	want("ready", "a newer one than the broken one")

	h.app.update.Release = check.Release{}
	h.app.secrets.LastUpdate = &model.UpdateResult{Version: "v1.10", OK: true, At: h.now.Unix()}
	want("", "the owner pressed the button")
	h.app.secrets.LastUpdate.Auto = true
	want("updated", "it updated itself")
	h.now = h.now.Add(25 * time.Hour)
	want("", "a day later")
}

func TestUpdatedMessage(t *testing.T) {
	asVersion(t, "v1.11")
	h := newHouse(t)
	h.app.secrets.Updating = &model.Updating{Version: "v1.11", From: "v1.10", News: []string{"Jobs"}, Auto: true, At: h.now.Unix()}
	h.app.endUpdate("v1.11", true, "", h.now)()
	h.want(1, "Porchlight updated itself to v1.11", "It was v1.10.", "Jobs")
	h.app.secrets.Updating = &model.Updating{Version: "v1.11", From: "v1.10", At: h.now.Unix()}
	if h.app.endUpdate("v1.11", true, "", h.now) != nil {
		t.Fatal("a message to someone who just pressed the button")
	}
}

func TestTheVersionThatRunsCounts(t *testing.T) {
	was := Version
	defer func() { Version = was }()
	Version = "v1.12"
	a := newHouse(t).app
	a.secrets.Updating = &model.Updating{Version: "v1.12", From: "v1.11"}
	if a.endUpdate("v1.12", false, "Docker did not say anything.", time.Now()) != nil || !a.secrets.LastUpdate.OK {
		t.Fatal("v1.12 runs, so the update worked:", a.secrets.LastUpdate)
	}
}
