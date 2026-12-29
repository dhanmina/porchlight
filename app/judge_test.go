package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

// phone is a fake Telegram that remembers every message.
type phone struct {
	messages []string
	silent   []bool
	offline  atomic.Bool
}

func (p *phone) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if p.offline.Load() {
		panic(http.ErrAbortHandler)
	}
	var in struct {
		Text   string
		ID     int  `json:"message_id"`
		Silent bool `json:"disable_notification"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	if strings.HasSuffix(r.URL.Path, "editMessageText") {
		p.messages[in.ID-1] = in.Text
	} else {
		p.messages = append(p.messages, in.Text)
		p.silent = append(p.silent, in.Silent)
		in.ID = len(p.messages)
	}
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]int{"message_id": in.ID}})
}

// house is a pretend home: pve runs media, and media runs Jellyfin.
type house struct {
	t     *testing.T
	dir   string
	app   *App
	phone *phone
	now   time.Time
	fail  map[string]bool
	mem   float64
	away  bool                 // it tells when it was off. The other tests only jump over some hours.
	gone  bool                 // Proxmox does not answer
	boot  map[string]time.Time // when a server started, and "" is ours
}

func newHouse(t *testing.T) *house {
	h := &house{t: t, dir: t.TempDir(), phone: &phone{}, now: time.Date(2026, 12, 27, 4, 0, 0, 0, time.UTC), fail: map[string]bool{}, mem: 40, boot: map[string]time.Time{}}
	h.boot[""] = h.now.Add(-240 * time.Hour)
	uptime = func() time.Duration { return h.now.Sub(h.boot[""]) }
	t.Cleanup(func() { uptime = check.Uptime })
	server := httptest.NewServer(h.phone)
	t.Cleanup(server.Close)
	check.TelegramAPI = server.URL
	h.start()
	h.app.secrets.Telegram = "1:x"
	h.app.settings.Zone = "Asia/Manila" // noon
	h.app.settings.Telegram.Chat = 7
	h.app.settings.Alerts.Back = model.BackChange // the messages when it is over have their own tests
	h.app.settings.Things = append(h.app.settings.Things,
		model.Thing{ID: "pve", Name: "pve", Kind: model.KindProxmox, Address: "node/pve"},
		model.Thing{ID: "media", Name: "media", Kind: model.KindProxmox, Address: "lxc/104", RunsOn: "pve", Fix: "Restart it in Proxmox"},
		model.Thing{ID: "jelly", Name: "Jellyfin", Kind: model.KindWebsite, Address: "http://10.0.0.5", RunsOn: "media"},
		model.Thing{ID: "site", Name: "example.com", Kind: model.KindWebsite, Address: "https://example.com", RunsOn: model.InternetID},
	)
	h.app.files.SaveSettings(h.app.settings)
	h.app.files.SaveSecrets(h.app.secrets)
	return h
}

func (h *house) start() {
	app, err := newApp(h.dir)
	if err != nil {
		h.t.Fatal(err)
	}
	h.app = app
}

// pass lets time go by, one check every 20 seconds.
func (h *house) pass(long time.Duration) {
	for end := h.now.Add(long); h.now.Before(end); h.now = h.now.Add(20 * time.Second) {
		results := map[string]check.Result{}
		cpu, ms := 5.0, 10.0
		for _, thing := range h.app.settings.Things {
			switch {
			case h.gone && thing.ID == "media":
				results[thing.ID] = check.Result{Unknown: true}
			case h.fail[thing.ID] || h.gone && thing.ID == "pve":
				results[thing.ID] = check.Failed("It does not answer.")
			case thing.IsServer():
				mem := h.mem
				numbers := model.Numbers{CPU: &cpu, Memory: &mem}
				if boot, ok := h.boot[thing.ID]; ok {
					numbers.Uptime = int64(h.now.Sub(boot).Seconds())
				}
				results[thing.ID] = check.Result{OK: true, Numbers: numbers}
			default:
				results[thing.ID] = check.Result{OK: true, MS: &ms}
			}
		}
		h.app.mu.Lock()
		h.app.judge(results, h.now)
		h.app.store.Add(h.now, results)
		h.app.checked = h.now
		h.app.mu.Unlock()
		h.app.sendAll(context.Background(), h.now)
		if h.away {
			h.app.tellAway(context.Background(), h.now)
		}
	}
}

func (h *house) want(count int, words ...string) {
	h.t.Helper()
	if len(h.phone.messages) != count {
		h.t.Fatalf("want %d messages, got %d: %q", count, len(h.phone.messages), h.phone.messages)
	}
	for _, w := range words {
		if !strings.Contains(h.phone.messages[count-1], w) {
			h.t.Fatalf("want %q in %q", w, h.phone.messages[count-1])
		}
	}
}

func TestOneProblemOneMessage(t *testing.T) {
	h := newHouse(t)
	h.pass(10 * time.Minute)
	h.want(0)
	h.fail["media"], h.fail["jelly"] = true, true
	h.pass(30 * time.Second)
	h.want(0) // too soon
	h.pass(5 * time.Minute)
	h.want(1, "<b>media is down</b>", "Stopped with it: Jellyfin.", "Restart it in Proxmox")
	// media comes back first, Jellyfin needs two more minutes to start.
	h.fail["media"] = false
	h.pass(2 * time.Minute)
	h.fail["jelly"] = false
	h.pass(10 * time.Minute)
	h.want(1, "<b>media is working again</b>", "It was down for")
	if len(h.app.problems) != 0 {
		t.Fatalf("problems left: %+v", h.app.problems)
	}
	o, _ := h.app.store.Outages("jelly", time.Time{})
	if len(o) != 1 || o[0].End == nil {
		t.Fatalf("Jellyfin's down time is wrong: %+v", o)
	}
}

func TestChildThatStaysDownGetsItsOwnMessage(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	h.fail["media"], h.fail["jelly"] = true, true
	h.pass(3 * time.Minute)
	h.fail["media"] = false
	h.pass(10 * time.Minute)
	h.want(2, "<b>Jellyfin is down</b>")
}

func TestChildThatFailsFirst(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	h.fail["jelly"] = true
	h.pass(25 * time.Second)
	h.fail["media"] = true // the server only shows it later
	h.pass(5 * time.Minute)
	h.want(1, "media is down", "Jellyfin")
}

func TestOneBadCheckIsNothing(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	for range 10 {
		h.fail["jelly"] = true
		h.pass(20 * time.Second)
		h.fail["jelly"] = false
		h.pass(time.Minute)
	}
	h.want(0)
}

func TestProxmoxGoneDoesNotBlameItsServers(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	h.gone = true
	h.pass(5 * time.Minute)
	h.want(1, "pve is down")
	if strings.Contains(h.phone.messages[0], "media") {
		t.Fatal("nobody knows about media, so do not say it stopped")
	}
	h.fail["jelly"] = true
	h.pass(5 * time.Minute)
	h.want(1, "pve is down", "Jellyfin")
}

func TestInternetDownIsOneLateMessage(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	h.fail[model.InternetID], h.fail["site"] = true, true
	h.phone.offline.Store(true)
	h.pass(12 * time.Minute)
	h.want(0)
	h.fail[model.InternetID], h.fail["site"] = false, false
	h.phone.offline.Store(false)
	h.pass(10 * time.Minute)
	h.want(1, "<b>Internet is working again</b>", "down for 12 minutes", "example.com")
	if !h.phone.silent[0] {
		t.Fatal("old news should be silent")
	}
}

func TestEverythingFailingIsPorchlight(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	for _, thing := range h.app.settings.Things {
		h.fail[thing.ID] = true
	}
	h.pass(10 * time.Minute)
	h.want(1, "Porchlight cannot reach your network")
	clear(h.fail)
	h.pass(5 * time.Minute)
	h.want(1, "can see your network again")
	if o, _ := h.app.store.Outages("media", time.Time{}); len(o) != 0 {
		t.Fatal("media was not down")
	}
}

func TestRestartInTheMiddle(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	h.fail["media"], h.fail["jelly"] = true, true
	h.pass(5 * time.Minute)
	h.app.store.DB.Close()
	h.start()
	h.pass(5 * time.Minute)
	h.want(1, "media is down")
	clear(h.fail)
	h.pass(5 * time.Minute)
	h.want(1, "media is working again", "10 minutes")
}

func TestReminderComesOnceAndNotWhenKnown(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	h.fail["media"] = true
	h.pass(3 * time.Hour)
	h.want(2, "media is still down")
	clear(h.fail)
	h.pass(5 * time.Minute)
	h.fail["media"] = true
	h.pass(5 * time.Minute)
	h.app.problems[0].Known = true
	h.pass(3 * time.Hour)
	h.want(3)
}

func TestPause(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	h.app.settings.Paused["pve"] = h.now.Add(time.Hour).Unix() // working on the big server
	h.fail["media"], h.fail["jelly"] = true, true
	h.pass(50 * time.Minute)
	h.want(0)
	if o, _ := h.app.store.Outages("media", time.Time{}); len(o) != 0 {
		t.Fatal("a pause counts as a problem")
	}
	h.fail["site"] = true // not on pve
	h.pass(3 * time.Minute)
	h.want(1, "example.com is down")
	h.pass(20 * time.Minute)
	h.want(2, "media is down", "Jellyfin") // still down after the pause
	o, _ := h.app.store.Outages("media", time.Time{})
	if len(o) != 1 || h.now.Unix()-o[0].Start > 15*60 {
		t.Fatalf("the pause is in the down time: %+v", o)
	}
}

func TestPauseWhileDown(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	h.fail["media"] = true
	h.pass(5 * time.Minute)
	h.app.settings.Paused["media"] = forever
	h.pass(time.Minute)
	h.want(1, "media is paused")
	h.pass(3 * time.Hour)
	h.want(1)
	delete(h.app.settings.Paused, "media")
	h.pass(5 * time.Minute)
	h.want(2, "media is down")
}

func TestNightIsSilentExceptLoud(t *testing.T) {
	h := newHouse(t)
	h.now = time.Date(2026, 12, 26, 18, 0, 0, 0, time.UTC) // 2 AM in Manila
	h.app.settings.Quiet.Loud = []string{"site"}
	h.pass(time.Minute)
	h.fail["jelly"], h.fail["site"] = true, true
	h.pass(5 * time.Minute)
	h.want(2)
	for i, m := range h.phone.messages {
		if h.phone.silent[i] == strings.Contains(m, "example.com") {
			t.Fatalf("wrong sound for %q", m)
		}
	}
}

func TestOkayToBeOff(t *testing.T) {
	h := newHouse(t)
	h.app.settings.Things[2].OkayOff = true
	h.pass(time.Minute)
	h.fail["media"] = true
	h.pass(time.Hour)
	h.want(0)
}

func TestOkayToBeOffWhileDown(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	h.fail["media"] = true
	h.pass(5 * time.Minute)
	h.app.change(func(s *model.Settings) error { s.Things[2].OkayOff = true; return nil })
	h.pass(time.Minute)
	h.want(1, "media is okay to be off")
}

func TestMemoryNeedsTenMinutesAndGivesTheClue(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	h.mem = 95
	h.pass(8 * time.Minute)
	h.want(0)
	h.fail["media"] = true
	h.pass(2 * time.Minute)
	h.want(1, "media is down", "Just before, memory was at 95%.")
	h.pass(5 * time.Minute)
	h.want(2, "pve is low on memory")
	h.mem = 50
	h.pass(3 * time.Minute)
	h.want(2, "pve is low on memory") // it could go up again in a moment
	h.pass(3 * time.Minute)
	h.want(2, "pve is fine again")
}

func TestGraphAlertBelow(t *testing.T) {
	h := newHouse(t)
	h.app.settings.Graphs = []model.Graph{{ID: "g", What: "memory", Things: []string{"media"}, Warn: true, Side: "below", Limit: 30}}
	h.pass(5 * time.Minute)
	h.want(0)
	h.mem = 20
	h.pass(5 * time.Minute)
	h.want(1, "media: memory is below 30%")
	h.app.settings.Graphs = nil
	h.pass(time.Minute)
	h.want(1, "not watched any more")
}

func TestRemovedWhileDown(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	h.fail["jelly"] = true
	h.pass(5 * time.Minute)
	h.app.change(func(s *model.Settings) error {
		s.Things = slices.DeleteFunc(s.Things, func(t model.Thing) bool { return t.ID == "jelly" })
		return nil
	})
	h.pass(time.Minute)
	h.want(1, "Jellyfin is not watched any more")
}

func TestDamagedHistoryGoesBackToTheCopy(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Hour)
	if err := h.app.store.Copy(h.now); err != nil {
		t.Fatal(err)
	}
	h.app.store.DB.Close()
	if err := writeGarbage(h.dir + "/history.db"); err != nil {
		t.Fatal(err)
	}
	h.start()
	if !h.app.store.Knows("media") {
		t.Fatal("the history is gone")
	}
	notes, _ := h.app.store.Notes(model.InternetID)
	if len(notes) != 1 || !strings.Contains(notes[0].Text, "went back to the copy") {
		t.Fatalf("nobody was told: %+v", notes)
	}
}

func TestSqueezeKeepsTheGraphs(t *testing.T) {
	h := newHouse(t)
	start := h.now
	h.mem = 60
	h.pass(26 * time.Hour)
	if err := h.app.store.Squeeze(h.now, 365); err != nil {
		t.Fatal(err)
	}
	h.pass(3 * time.Minute)
	for name, span := range store.Spans {
		line, err := h.app.store.Line("media", "memory", span, h.now)
		if err != nil {
			t.Fatal(err)
		}
		have := 0
		for _, v := range line {
			if v != nil {
				have++
				if *v < 59.9 || *v > 60.1 {
					t.Fatalf("%s: %v", name, *v)
				}
			}
		}
		want := int(min(h.now.Sub(start), span.Length)/time.Second) / int(span.Step)
		if have < want-1 {
			t.Fatalf("%s has %d points, want about %d", name, have, want)
		}
	}
	h.app.store.Squeeze(h.now.AddDate(0, 0, 400), 365)
	if h.app.store.Knows("media") {
		t.Fatal("old history stays forever")
	}
}

func TestPlainErrors(t *testing.T) {
	ctx := context.Background()
	if r := check.Port(ctx, "127.0.0.1:1"); r.OK || !strings.Contains(r.Why, "not running") {
		t.Fatal(r.Why)
	}
	if got := check.PlainError(errors.New("odd")); got != "The connection broke." {
		t.Fatal(got)
	}
	for d, want := range map[time.Duration]string{40 * time.Second: "40 seconds", 12 * time.Minute: "12 minutes", 65 * time.Minute: "1 hour 5 minutes", 9 * 24 * time.Hour: "9 days", 59*time.Minute + 40*time.Second: "1 hour"} {
		if got := model.SpanWords(d); got != want {
			t.Fatalf("%v: %q", d, got)
		}
	}
}

func TestPing(t *testing.T) {
	if r := check.Ping(t.Context(), "127.0.0.1"); !r.OK && !strings.Contains(r.Why, "does not let") {
		t.Fatal(r.Why)
	}
	conn, to, err := check.OpenPing([]byte{127, 0, 0, 1})
	if err != nil {
		t.Skip("no rights to ping here")
	}
	t.Logf("%T %T", conn, to)
	conn.Close()
}
