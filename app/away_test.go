package app

import (
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

func newAway(t *testing.T) *house {
	h := newHouse(t)
	h.away = true
	h.boot["pve"], h.boot["media"] = h.boot[""], h.boot[""]
	h.app.settings.Alerts.Remind = 0
	h.app.files.SaveSettings(h.app.settings)
	h.pass(11 * time.Minute) // the first rows are on the disk after ten
	return h
}

// cut turns the power off. Everything that was not on the disk yet is gone, or not after a
// normal stop.
func (h *house) cut(long time.Duration, clean bool) {
	h.t.Helper()
	if clean {
		if err := h.app.store.Close(); err != nil {
			h.t.Fatal(err)
		}
	} else {
		h.app.store.DB.Close()
	}
	h.now = h.now.Add(long)
	h.start()
	h.app.waking = wakingUntil(uptime(), h.now)
}

func (h *house) power(long time.Duration, servers ...string) {
	h.t.Helper()
	for _, id := range servers {
		h.boot[id] = h.now.Add(long - 40*time.Second)
	}
	h.cut(long, false)
}

func (h *house) state() map[string]any {
	h.t.Helper()
	view, err := h.app.view()
	if err != nil {
		h.t.Fatal(err)
	}
	return view.(map[string]any)
}

func (h *house) gaps() []store.Gap {
	h.t.Helper()
	gaps, err := h.app.store.Gaps(h.now.Add(-20 * 24 * time.Hour))
	if err != nil {
		h.t.Fatal(err)
	}
	return gaps
}

func (h *house) quiet() {
	h.t.Helper()
	for i, silent := range h.phone.silent {
		if !silent {
			h.t.Fatal("this one makes a sound:", h.phone.messages[i])
		}
	}
}

func (h *house) thing(id string) model.Thing {
	t, _ := h.app.settings.Thing(id)
	return t
}

func TestPowerCutOfFiveHours(t *testing.T) {
	h := newAway(t)
	h.power(5*time.Hour, "", "pve", "media")
	h.pass(8 * time.Minute)
	h.want(1, "<b>Your server was off</b>", "For 5 hours", "Nothing was checked in that time.", "Off too: pve.", "Everything is working again.")
	h.quiet()
	h.pass(30 * time.Minute)
	h.want(1)
	gaps := h.gaps()
	if len(gaps) != 1 || gaps[0].Why != store.ServerOff || !h.app.wasOff(h.thing("jelly"), gaps[0]) || h.app.wasOff(h.thing("site"), gaps[0]) {
		t.Fatalf("%+v", gaps)
	}
	if notes, _ := h.app.store.Notes("media"); len(notes) != 0 {
		t.Fatal("it says the same thing twice:", notes)
	}
	lately, err := h.app.lately(gaps, h.now)
	if err != nil || len(lately) != 1 || !strings.HasPrefix(lately[0].Text, "Your server was off for 5 hours") {
		t.Fatal(lately, err)
	}
	if got := h.app.sharedLately(h.thing("jelly"), nil, gaps, h.now); !strings.HasPrefix(got, "Off once") {
		t.Fatal(got)
	}
	if got := h.app.sharedLately(h.thing("site"), nil, gaps, h.now); !strings.Contains(got, "No problems") || !strings.Contains(got, "Not checked for 5 hours") {
		t.Fatal(got)
	}
	// The box stays until somebody presses "Okay", or for a week.
	if awayBox(gaps, h.now) == nil || awayBox(gaps, h.now.Add(8*24*time.Hour)) != nil {
		t.Fatal("the box is wrong")
	}
	if err := h.app.store.OkayAway(); err != nil || awayBox(h.gaps(), h.now) != nil {
		t.Fatal(err, "it does not go away")
	}
}

func TestPowerCutOfThreeDays(t *testing.T) {
	h := newAway(t)
	h.power(72*time.Hour, "", "pve", "media")
	h.pass(8 * time.Minute)
	h.want(1, "For 3 days, from Sunday", "to Wednesday")
	h.quiet()
}

func TestShortCut(t *testing.T) {
	h := newAway(t)
	h.app.store.Lines("media", []string{"cpu"}, store.Spans["hour"], h.now) // now everything is on the disk
	h.power(6*time.Minute, "", "pve", "media")
	h.pass(15 * time.Minute)
	h.want(0)
	if gaps := h.gaps(); len(gaps) != 1 || gaps[0].Why != "" || awayBox(gaps, h.now) != nil {
		t.Fatalf("%+v", gaps)
	}
	// It is short, but the servers did restart.
	if notes, _ := h.app.store.Notes("media"); len(notes) != 1 || notes[0].Text != "Restarted" {
		t.Fatal(notes)
	}
}

func TestThreeCutsInOneNight(t *testing.T) {
	h := newAway(t)
	for range 3 {
		h.power(time.Hour, "", "pve", "media")
		h.pass(20 * time.Minute)
	}
	h.want(1, "<b>Your server was off 3 times</b>", "together")
	h.quiet()
	gaps := h.gaps()
	if box := awayBox(gaps, h.now); box == nil || box.Times != 3 || box.Why != store.ServerOff {
		t.Fatalf("%+v", box)
	}
	if lately, _ := h.app.lately(gaps, h.now); len(lately) != 1 || !strings.HasPrefix(lately[0].Text, "Your server was off 3 times") {
		t.Fatal(lately)
	}
}

// Three cuts, and the first message could not go out before the last one.
func TestCutsWithoutInternet(t *testing.T) {
	h := newAway(t)
	h.phone.offline.Store(true)
	for range 2 {
		h.power(time.Hour, "", "pve", "media")
		h.pass(11 * time.Minute)
	}
	h.pass(20 * time.Minute)
	h.want(0)
	h.phone.offline.Store(false)
	h.pass(time.Minute)
	h.want(1, "Your server was off 2 times", "Everything is working again.")
}

func TestStoppedByHand(t *testing.T) {
	h := newAway(t)
	h.cut(5*time.Hour, true)
	h.pass(8 * time.Minute)
	h.want(1, "<b>Porchlight was off</b>", "For 5 hours")
	gaps := h.gaps()
	if h.app.wasOff(h.thing("media"), gaps[0]) {
		t.Fatal("media was never off")
	}
	if offs, _, unseen, _ := h.app.awayOf(h.thing("media"), gaps, 0); offs != 0 || unseen < 5*3600-60 {
		t.Fatal(offs, unseen)
	}
}

func TestUpdateSaysNothing(t *testing.T) {
	h := newAway(t)
	h.cut(2*time.Minute, true)
	h.pass(15 * time.Minute)
	h.want(0)
}

// Porchlight's server ran on, but another one restarted in that time.
func TestAnotherServerRestarted(t *testing.T) {
	h := newAway(t)
	h.boot["media"] = h.now.Add(3 * time.Hour)
	h.cut(5*time.Hour, true)
	h.pass(8 * time.Minute)
	h.want(1, "Porchlight was off", "Off too: media.")
}

func TestSomethingStaysDown(t *testing.T) {
	h := newAway(t)
	h.fail["site"] = true
	h.pass(12 * time.Minute)
	h.want(1, "example.com is down")
	h.fail["jelly"] = true
	h.power(5*time.Hour, "", "pve", "media")
	h.pass(12 * time.Minute)
	// Jellyfin has its own message with a sound. The other one was down before.
	h.want(3, "Your server was off", "Still down: Jellyfin.")
	if !strings.Contains(h.phone.messages[1], "Jellyfin is down") || !h.phone.silent[2] {
		t.Fatal(h.phone.messages)
	}
}

func TestDownBeforeAndStill(t *testing.T) {
	h := newAway(t)
	h.fail["site"] = true
	h.pass(12 * time.Minute)
	h.power(5*time.Hour, "", "pve", "media")
	h.pass(8 * time.Minute)
	h.want(2, "Everything that worked before is working again.")
	h.pass(5 * time.Minute)
	if len(h.app.problems) != 1 || h.app.problems[0].Thing != "site" || h.now.Unix()-h.app.problems[0].Start < 5*3600 {
		t.Fatal("it forgot what was down before")
	}
}

// A small computer without a battery starts with the time from before, until the internet
// tells it the right one.
func TestWrongClockAfterACut(t *testing.T) {
	for _, first := range []time.Duration{-50 * 365 * 24 * time.Hour, 30 * time.Second} {
		h := newAway(t)
		h.app.store.Lines("media", []string{"cpu"}, store.Spans["hour"], h.now)
		right := h.now.Add(5 * time.Hour)
		h.power(first, "", "pve", "media")
		h.pass(2 * time.Minute)
		h.want(0)
		h.now = right
		for _, id := range []string{"", "pve", "media"} {
			h.boot[id] = right.Add(-160 * time.Second)
		}
		h.pass(8 * time.Minute)
		h.want(1, "<b>Your server was off</b>", "Off too: pve.", "Everything is working again.")
		if n := strings.Count(h.phone.messages[0], "For 5 hours") + strings.Count(h.phone.messages[0], "For 4 hours 5"); n != 1 {
			t.Fatal(h.phone.messages)
		}
	}
}

// After the update to v1.20 nobody knows how long the server ran before.
func TestFirstStartGuessesNothing(t *testing.T) {
	h := newAway(t)
	h.app.store.Close()
	h.start()
	if _, err := h.app.store.DB.Exec("DELETE FROM seen"); err != nil {
		t.Fatal(err)
	}
	h.power(5*time.Hour, "", "pve", "media")
	h.pass(15 * time.Minute)
	h.want(0)
	if gaps := h.gaps(); len(gaps) != 1 || gaps[0].Why != "" {
		t.Fatal(gaps)
	}
}

func TestCutInQuietHours(t *testing.T) {
	h := newAway(t)
	h.app.settings.Zone = "Etc/GMT+6" // 10:11 PM
	h.app.settings.Quiet.From = 22
	h.app.files.SaveSettings(h.app.settings)
	h.power(5*time.Hour, "", "pve", "media")
	h.pass(12 * time.Minute)
	h.want(1, "from Saturday 10:", "to Sunday 3:1")
	h.quiet()
}

// The server is on again, and the internet comes 20 minutes later.
func TestInternetComesLater(t *testing.T) {
	h := newAway(t)
	h.fail[model.InternetID], h.fail["site"] = true, true
	h.phone.offline.Store(true)
	h.power(5*time.Hour, "", "pve", "media")
	h.pass(20 * time.Minute)
	h.want(0)
	h.fail[model.InternetID], h.fail["site"] = false, false
	h.phone.offline.Store(false)
	h.pass(10 * time.Minute)
	h.want(2)
	h.quiet()
	if h.app.away.calm < h.app.away.ran {
		t.Fatal("it does not wait with \"slower than usual\"")
	}
}

func TestNothingIsSlowAtTheStart(t *testing.T) {
	h := newHouse(t)
	if _, err := h.app.store.DB.Exec("INSERT INTO name VALUES (99, 'jelly'); WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 48) INSERT INTO history SELECT 3600, 99, ? / 3600 * 3600 - i * 3600, 200, NULL, NULL, NULL, NULL FROM n", h.now.Unix()); err != nil {
		t.Fatal(err)
	}
	slow := func(long time.Duration) {
		for end := h.now.Add(long); h.now.Before(end); {
			h.pass(20 * time.Second)
			st := h.app.state("jelly")
			for i := range st.Recent {
				st.Recent[i].ms = 2000
			}
		}
	}
	slow(28 * time.Minute)
	h.want(0)
	slow(8 * time.Minute)
	h.want(1, "slower than usual")
}

func TestSpellingIsNotToBlame(t *testing.T) {
	h := newHouse(t)
	no := map[string]check.Result{"jelly": check.Failed(check.NoSuchName)}
	h.app.judge(no, h.now)
	if why := h.app.state("jelly").Why; why != check.NotFoundNow {
		t.Fatal(why)
	}
	h.app.away.ran = time.Hour
	h.app.judge(no, h.now)
	if why := h.app.state("jelly").Why; why != check.NoSuchName {
		t.Fatal(why)
	}
}

// v1.19 did not save why it was off. Nobody can know who was off then, so nothing says "Off".
func TestGapFromBefore(t *testing.T) {
	h := newAway(t)
	now := h.now.Unix()
	old := []store.Gap{{Start: now - 9000, End: now - 600}, {Start: now - 500, End: now - 200}}
	for _, id := range []string{"jelly", "site", "pve"} {
		if got := h.app.gapsOf(h.thing(id), old); len(got) != 2 || got[0].Word != "Not checked" || got[1].Word != "" {
			t.Errorf("%s: %+v", id, got)
		}
	}
	if awayBox(old, h.now) != nil || len(nights(old)) != 0 {
		t.Error("it talks about an old one")
	}
	if offs, _, unseen, _ := h.app.awayOf(h.thing("jelly"), old, 0); offs != 0 || unseen != 0 {
		t.Error("it counts an old one", offs, unseen)
	}
}
