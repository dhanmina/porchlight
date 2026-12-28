package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

// No test asks the real GitHub.
func init() { check.Registry, check.NewsPage = "http://127.0.0.1:1", "http://127.0.0.1:1" }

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
	h.app.update.asked = time.Now() // so it does not ask the real GitHub
}

func TestUpdateFromThePage(t *testing.T) {
	asVersion(t, "v1.10")
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "a blue mango tree"}, 200)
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
	b.call("POST", "/api/login", map[string]string{"password": "a blue mango tree"}, 200)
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
	h.app.sendLetters(t.Context(), three.Add(8*time.Hour))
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
	h.want(1, "Porchlight is updated to v1.11", "• Jobs")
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
	h.app.endUpdate("v1.11", true, "", h.now)
	h.app.sendLetters(t.Context(), h.now)
	h.want(1, "Porchlight updated itself to v1.11", "Jobs")
	h.app.secrets.Updating = &model.Updating{Version: "v1.11", From: "v1.10", At: h.now.Unix()}
	if h.app.endUpdate("v1.11", true, "", h.now); len(h.app.secrets.Letters) != 0 {
		t.Fatal("a message to someone who just pressed the button")
	}
}

func TestTheVersionThatRunsCounts(t *testing.T) {
	was := Version
	defer func() { Version = was }()
	Version = "v1.12"
	a := newHouse(t).app
	a.secrets.Updating = &model.Updating{Version: "v1.12", From: "v1.11"}
	if a.endUpdate("v1.12", false, "Docker did not say anything.", time.Now()); !a.secrets.LastUpdate.OK {
		t.Fatal("v1.12 runs, so the update worked:", a.secrets.LastUpdate)
	}
}

// github is a pretend one, where new versions come out.
type github struct {
	tags  []string
	looks int
	slow  time.Duration
	mu    sync.Mutex
}

func startGitHub(t *testing.T, tags ...string) *github {
	g := &github{tags: tags}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		time.Sleep(g.slow)
		switch {
		case strings.HasPrefix(r.URL.Path, "/token"):
			g.looks++
			io.WriteString(w, `{"token":"x"}`)
		case strings.HasSuffix(r.URL.Path, "/tags/list"):
			json.NewEncoder(w).Encode(map[string]any{"tags": g.tags})
		default:
			io.WriteString(w, "## "+g.tags[len(g.tags)-1]+"\n- News\n")
		}
	}))
	wasR, wasN := check.Registry, check.NewsPage
	check.Registry, check.NewsPage = server.URL, server.URL
	t.Cleanup(func() { server.Close(); check.Registry, check.NewsPage = wasR, wasN })
	return g
}

// ago makes the last look older.
func ago(a *App, long time.Duration) { a.update.asked = time.Now().Add(-long) }

func TestAlwaysTheNewestVersion(t *testing.T) {
	asVersion(t, "v1.10")
	g := startGitHub(t, "v1.10", "v1.11")
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "a blue mango tree"}, 200)
	h.app.makeUpdaterKey()
	helper(t, b, h.app.secrets.UpdateKey, "hello")

	// Two devices open the page at once, and once more: one look.
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() { h.app.lookIfOld(t.Context(), lookAge) })
	}
	group.Wait()
	b.call("POST", "/api/update/look", nil, 200)
	if h.app.update.Version != "v1.11" || g.looks != 1 {
		t.Fatal(h.app.update.Version, g.looks)
	}
	// Another version comes, and somebody comes back a minute later.
	g.tags = append(g.tags, "v1.12")
	ago(h.app, 2*time.Minute)
	b.call("POST", "/api/update/look", nil, 200)
	if h.app.update.Version != "v1.12" {
		t.Fatal(h.app.update.Version)
	}
	// One more comes while the page still shows the old one.
	g.tags = append(g.tags, "v1.13")
	ago(h.app, 30*time.Second)
	b.call("POST", "/api/update/now", nil, 200)
	if job := h.app.secrets.Updating; job == nil || job.Version != "v1.13" {
		t.Fatalf("%+v", job)
	}
	looks := g.looks
	ago(h.app, time.Hour)
	b.call("POST", "/api/update/look", nil, 200)
	if g.looks != looks {
		t.Fatal("it looks in the middle of an update")
	}
	h.app.secrets.Updating = nil

	// GitHub does not answer: what we know stays, and the button works.
	h.app.update.Release = check.Release{Version: "v1.12"}
	check.Registry = "http://127.0.0.1:1"
	ago(h.app, time.Hour)
	b.call("POST", "/api/update/look", nil, 200)
	ago(h.app, time.Hour)
	b.call("POST", "/api/update/now", nil, 200)
	if job := h.app.secrets.Updating; job == nil || job.Version != "v1.12" {
		t.Fatalf("%+v", job)
	}
	h.app.secrets.Updating, h.app.settings.NoUpdates = nil, true
	ago(h.app, time.Hour)
	before := h.app.update.asked
	b.call("POST", "/api/update/look", nil, 200)
	if h.app.update.asked != before {
		t.Fatal("the owner turned it off")
	}
	openBrowser(t, h.app).call("POST", "/api/update/look", nil, 401)
}

func TestTheNightTakesTheNewest(t *testing.T) {
	asVersion(t, "v1.10")
	startGitHub(t, "v1.10", "v1.11", "v1.12")
	h := newHouse(t)
	h.app.settings.AutoUpdate, h.app.settings.AutoHour = true, 3
	h.app.update.Release = check.Release{Version: "v1.11"}
	three := time.Now()
	h.app.settings.AutoHour = three.In(h.app.settings.Location()).Hour()
	h.app.secrets.UpdateKey, h.app.secrets.Helper = "x", three.Unix()
	// The newest one did not work yesterday, so it is not tried again.
	h.app.secrets.LastUpdate = &model.UpdateResult{Version: "v1.12"}
	ago(h.app, time.Hour)
	h.app.updateAtNight(three)
	if h.app.secrets.Updating != nil {
		t.Fatalf("%+v", h.app.secrets.Updating)
	}
	h.app.secrets.LastUpdate = nil
	h.app.update.Release = check.Release{Version: "v1.11"}
	ago(h.app, time.Hour)
	h.app.updateAtNight(three)
	if job := h.app.secrets.Updating; job == nil || job.Version != "v1.12" {
		t.Fatalf("%+v", job)
	}
}

func TestOneMessageForTwoVersions(t *testing.T) {
	asVersion(t, "v1.10")
	g := startGitHub(t, "v1.10", "v1.11")
	h := newHouse(t)
	look := func() { h.app.lookForUpdate(t.Context()); h.app.tellUpdate(t.Context()) }
	look()
	h.want(1, "v1.11 is ready")
	g.tags = append(g.tags, "v1.12")
	look()
	look()
	h.want(1, "v1.12 is ready")
	if note := h.app.secrets.UpdateNote; note == nil || note.Version != "v1.12" || len(note.Sent) != 1 {
		t.Fatalf("%+v", note)
	}
}
