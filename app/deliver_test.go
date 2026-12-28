package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

// at sets the clock of the pretend home. Manila is 8 hours ahead.
func (h *house) at(hour, minute int) {
	h.now = time.Date(2026, 12, 27, hour, minute, 0, 0, h.app.settings.Location())
}

func realHouse(t *testing.T) *house {
	h := newHouse(t)
	h.app.settings.Alerts.Back = ""
	h.app.files.SaveSettings(h.app.settings)
	h.pass(time.Minute)
	return h
}

func (h *house) loud() int {
	n := 0
	for _, s := range h.phone.silent {
		if !s {
			n++
		}
	}
	return n
}

func (h *house) sounds(want int) {
	h.t.Helper()
	if got := h.loud(); got != want {
		h.t.Fatalf("want %d sounds, got %d: %q %v", want, got, h.phone.messages, h.phone.silent)
	}
}

func TestBackIsANewMessageWithoutASound(t *testing.T) {
	for _, c := range []struct {
		back        string
		count, loud int
	}{{"", 2, 1}, {model.BackSound, 2, 2}, {model.BackChange, 1, 1}} {
		h := realHouse(t)
		h.app.settings.Alerts.Back = c.back
		h.fail["site"] = true
		h.pass(5 * time.Minute)
		h.want(1, "example.com is down")
		h.fail["site"] = false
		h.pass(5 * time.Minute)
		h.want(c.count, "example.com is working again", "It was down for")
		h.sounds(c.loud)
		if !strings.Contains(h.phone.messages[0], "working again") {
			t.Fatal("the first one must change too:", h.phone.messages[0])
		}
		if len(h.app.problems) != 0 {
			t.Fatal("not finished")
		}
	}
}

func TestPausedIsNotBack(t *testing.T) {
	h := realHouse(t)
	h.fail["site"] = true
	h.pass(5 * time.Minute)
	h.app.settings.Paused["site"] = h.now.Add(time.Hour).Unix()
	h.pass(5 * time.Minute)
	h.want(1, "example.com is paused")
}

func TestUpAndDownIsOneMessage(t *testing.T) {
	h := realHouse(t)
	for range 10 {
		h.fail["site"] = true
		h.pass(100 * time.Second)
		h.fail["site"] = false
		h.pass(100 * time.Second)
	}
	h.sounds(3)
	h.want(5, "goes up and down", "It went down 10 times since 12:01 PM.")
	h.pass(35 * time.Minute)
	h.want(6, "example.com is steady again", "It went down 10 times, from 12:01 PM to 12:")
	h.sounds(3)
	if len(h.app.problems) != 0 {
		t.Fatal("not finished")
	}
}

func TestUpAndDownThenStaysDown(t *testing.T) {
	h := realHouse(t)
	for range 3 {
		h.fail["site"] = true
		h.pass(100 * time.Second)
		h.fail["site"] = false
		h.pass(100 * time.Second)
	}
	h.start() // a restart in the middle changes nothing
	h.pass(time.Minute)
	h.fail["site"] = true
	h.pass(9 * time.Minute)
	h.want(5, "goes up and down", "4 times")
	h.pass(3 * time.Minute)
	h.want(6, "example.com is down")
	if m := h.phone.messages[4]; !strings.Contains(m, "example.com went up and down") {
		t.Fatal(m)
	}
	h.sounds(4)
	h.fail["site"] = false
	h.pass(5 * time.Minute)
	h.want(7, "example.com is working again")
}

func many(h *house) {
	for _, id := range []string{"a", "b", "c", "d"} {
		h.app.settings.Things = append(h.app.settings.Things, model.Thing{ID: id, Name: "app " + id, Kind: model.KindPort, Address: "10.0.0.9:80"})
	}
	h.app.files.SaveSettings(h.app.settings)
	h.pass(time.Minute)
}

func TestManyTogetherAreOneMessage(t *testing.T) {
	h := realHouse(t)
	many(h)
	for _, id := range []string{"a", "b", "c", "d"} {
		h.fail[id] = true
	}
	h.pass(5 * time.Minute)
	h.want(1, "4 things are down", "Down: app a, app b, app c, app d.", "Since 12:0")
	h.fail["b"] = false
	h.pass(2 * time.Minute)
	h.want(1, "3 of 4 things are still down", "Down: app a, app c, app d.", "Over: app b.")
	h.start()
	h.pass(time.Minute)
	h.fail["a"], h.fail["c"], h.fail["d"] = false, false, false
	h.pass(2 * time.Minute)
	h.want(2, "All 4 things are working again", "app a, app b, app c, app d.")
	h.sounds(1)
	if len(h.app.problems) != 0 {
		t.Fatal("not finished")
	}
}

func TestSomeAreLater(t *testing.T) {
	h := realHouse(t)
	many(h)
	h.fail["a"] = true
	h.pass(20 * time.Second)
	h.fail["b"], h.fail["c"] = true, true
	h.pass(5 * time.Minute)
	h.want(2, "2 things are down", "Down: app b, app c.")
	h.sounds(2)
}

func TestManyAndTheButtons(t *testing.T) {
	h := realHouse(t)
	many(h)
	h.fail["a"], h.fail["b"], h.fail["c"] = true, true, true
	h.pass(5 * time.Minute)
	of := func(name string) *model.Problem {
		for _, p := range h.app.problems {
			if p.Name == name {
				return p
			}
		}
		t.Fatal("no problem", name)
		return nil
	}
	h.app.decide(of("Many things"), model.DoKnow, "", h.now)
	if !of("app a").Known || !of("app c").Known {
		t.Fatal("who knows all of them knows each one")
	}
	h.app.decide(of("Many things"), model.DoUndo, "", h.now)
	h.app.decide(of("Many things"), model.DoKnow, "", h.now)
	h.app.decide(of("app a"), model.DoHour, "", h.now)
	h.pass(70 * time.Minute)
	h.want(2, "app a is down") // only the one that somebody asked for
}

func TestNightAndMorning(t *testing.T) {
	h := realHouse(t)
	h.at(23, 30)
	h.pass(time.Minute)
	h.fail["site"], h.fail["media"] = true, true
	h.pass(10 * time.Minute)
	h.fail["media"] = false
	h.pass(6*time.Hour + 10*time.Minute)
	h.sounds(0)
	h.want(3) // two are down, one is back, and no reminder
	h.pass(20 * time.Minute)
	h.want(4, "Still wrong this morning", "example.com is down, since 11:31 PM.")
	h.sounds(1)
	if strings.Contains(h.phone.messages[3], "media") {
		t.Fatal("media works:", h.phone.messages[3])
	}
	h.start()
	h.pass(3 * time.Hour)
	h.want(4)
	h.sounds(1)
}

func TestNothingInTheMorning(t *testing.T) {
	h := realHouse(t)
	h.at(23, 30)
	h.fail["site"] = true
	h.pass(10 * time.Minute)
	h.app.decide(h.app.problems[0], model.DoKnow, "", h.now)
	h.pass(8 * time.Hour)
	h.want(1, "example.com is down")
	h.sounds(0)
}

func TestWhatCanWait(t *testing.T) {
	h := realHouse(t)
	h.app.settings.Quiet.On = false
	h.at(2, 0)
	h.app.openProblem(&model.Problem{Thing: "media", Name: "Backups", Kind: model.IsSlow, Start: h.now.Unix()})
	h.app.sendAll(t.Context(), h.now)
	h.want(0)
	h.at(8, 59)
	h.app.sendAll(t.Context(), h.now)
	h.want(0)
	h.at(9, 0)
	h.app.sendAll(t.Context(), h.now)
	h.want(1, "slower than usual")
	h.sounds(0)
}

func TestDiskGetsWorse(t *testing.T) {
	h := realHouse(t)
	thing := mustThing(t, h.app, "media")
	full := func(v float64) {
		for range 5 {
			h.app.judgeNumber(thing, model.IsDisk, "", "media", &v, 85, 30*time.Second, h.now)
			h.app.sendAll(t.Context(), h.now)
			h.now = h.now.Add(20 * time.Second)
		}
	}
	full(86)
	h.want(1, "almost full (86%)")
	full(93)
	h.want(1, "almost full (93%)")
	h.app.decide(h.app.problems[0], model.DoKnow, "", h.now)
	full(96)
	h.want(2, "almost full (96%)")
	full(98)
	h.want(2, "almost full (98%)")
	h.sounds(2)
}

func TestSafetyMessageWaitsForTheInternet(t *testing.T) {
	h := realHouse(t)
	h.at(2, 0)
	h.phone.offline.Store(true)
	h.app.mu.Lock()
	h.app.post(model.Letter{Title: "A new device signed in", Lines: []string{"iPhone"}, Loud: true}, h.now)
	h.app.mu.Unlock()
	h.pass(5 * time.Minute)
	h.want(0)
	h.start() // a power cut
	h.pass(30 * time.Hour)
	h.phone.offline.Store(false)
	h.pass(time.Minute)
	h.want(1, "A new device signed in", "iPhone")
	h.sounds(1)
	h.pass(time.Hour)
	h.want(1)
	if len(h.app.secrets.Letters) != 0 {
		t.Fatal("still waiting")
	}
}

func TestTheOtherWaySaysThatOneIsBroken(t *testing.T) {
	h := realHouse(t)
	o, _ := startOutside(t)
	h.app.secrets.Discord = "123/abcdefghijklmnopqrstuvwxyz"
	o.code = 404
	h.fail["site"] = true
	h.pass(50 * time.Minute)
	h.want(1, "example.com is down")
	h.pass(30 * time.Minute)
	i := slices.IndexFunc(h.phone.messages, func(m string) bool { return strings.Contains(m, "Discord does not work") })
	if i < 0 || !strings.Contains(h.phone.messages[i], "Your messages come here until it is fixed.") {
		t.Fatalf("%q", h.phone.messages)
	}
	h.pass(5 * time.Hour)
	if n := len(h.phone.messages); n != 3 { // and the reminder
		t.Fatalf("%d: %q", n, h.phone.messages)
	}
}

func TestNoInternetIsNotABrokenWay(t *testing.T) {
	h := realHouse(t)
	startOutside(t)
	h.app.secrets.Discord = "123/abcdefghijklmnopqrstuvwxyz"
	h.phone.offline.Store(true)
	h.fail[model.InternetID] = true
	h.pass(3 * time.Hour)
	h.phone.offline.Store(false)
	h.fail[model.InternetID] = false
	h.pass(10 * time.Minute)
	for _, m := range h.phone.messages {
		if strings.Contains(m, "does not work") {
			t.Fatal(m)
		}
	}
}

func TestNotTooManySounds(t *testing.T) {
	h := realHouse(t)
	for i := range 14 {
		h.app.openProblem(&model.Problem{Thing: "media", Name: "thing " + string(rune('a'+i)), Kind: model.IsHeat, Start: h.now.Unix(), Value: 90})
	}
	h.app.sendAll(t.Context(), h.now)
	h.sounds(10)
	if n := len(h.phone.messages); n != 15 || !strings.Contains(h.phone.messages[14], "Many things are changing") {
		t.Fatalf("%d %q", n, h.phone.messages)
	}
}

func TestStillPaused(t *testing.T) {
	h := realHouse(t)
	h.app.settings.Paused[""] = forever
	h.app.sendAll(t.Context(), h.now)
	h.now = h.now.AddDate(0, 0, 6)
	h.app.sendAll(t.Context(), h.now)
	h.want(0)
	h.now = h.now.AddDate(0, 0, 1)
	h.app.sendAll(t.Context(), h.now)
	h.want(1, "Everything is still paused")
	h.sounds(0)
}

func TestLostContainersAndHelper(t *testing.T) {
	h, tell := dockerHome(t, box("web", "running"), box("db", "running"))
	tell(6*time.Minute, box("web", "running"), box("db", "running"))
	tell(9*time.Minute, box("db", "running"))
	if got := openTitles(h.app); got != "" {
		t.Fatal("too early:", got)
	}
	tell(3*time.Minute, box("db", "running"))
	if got := openTitles(h.app); !strings.HasPrefix(got, "web is gone") || !strings.Contains(got, "remove it in Porchlight too") {
		t.Fatal(got)
	}
	tell(time.Minute, box("db", "running"), box("web", "running"))
	if got := openTitles(h.app); got != "" {
		t.Fatal("it is back:", got)
	}
	quiet := func(long time.Duration) {
		for end := h.now.Add(long); h.now.Before(end); h.now = h.now.Add(20 * time.Second) {
			r := map[string]check.Result{model.InternetID: {OK: true}}
			h.app.addContainers(r, h.now)
			h.app.judge(r, h.now)
		}
	}
	quiet(20 * time.Minute)
	if got := openTitles(h.app); got != "" {
		t.Fatal("too early:", got)
	}
	quiet(3 * time.Minute)
	if got := openTitles(h.app); !strings.HasPrefix(got, "Porchlight cannot see your containers / Its helper") {
		t.Fatal(got)
	}
	tell(time.Minute, box("db", "running"), box("web", "running"))
	if got := openTitles(h.app); got != "" {
		t.Fatal(got)
	}
	// Both are gone, and the owner says that it was on purpose.
	tell(12 * time.Minute)
	if got := openTitles(h.app); !strings.HasPrefix(got, "2 containers are gone / web, db.") && !strings.HasPrefix(got, "2 containers are gone / db, web.") {
		t.Fatal(got)
	}
	if _, err := h.app.decide(h.app.problems[len(h.app.problems)-1], model.DoOut, "", h.now); err != nil || containerNames(h.app) != "" {
		t.Fatal(err, containerNames(h.app))
	}
}

func TestAContainerThatNeverComesBack(t *testing.T) {
	h, tell := dockerHome(t, box("web", "running"), box("db", "running"))
	tell(6*time.Minute, box("web", "running"), box("db", "running"))
	for range 7 {
		tell(12*time.Minute, box("db", "running"))
		if containerNames(h.app) != "web db" {
			t.Fatal(containerNames(h.app))
		}
		h.now = h.now.Add(23 * time.Hour)
	}
	h.now = h.now.Add(23 * time.Hour)
	tell(time.Minute, box("db", "running"))
	if containerNames(h.app) != "db" || openTitles(h.app) != "" {
		t.Fatal(containerNames(h.app), openTitles(h.app))
	}
}

func TestWatcherStopped(t *testing.T) {
	h := realHouse(t)
	was := started
	started = h.now.Add(-24 * time.Hour)
	defer func() { started = was }()
	h.app.secrets.Watchers = map[string]int64{"router": h.now.Unix(), "nas": h.now.Unix()}
	h.pass(50 * time.Minute)
	h.want(0)
	h.app.secrets.Watchers["nas"] = h.now.Unix()
	h.pass(15 * time.Minute)
	h.want(1, "router does not watch Porchlight any more", "Another device still watches it.")
	h.sounds(0)
	h.app.secrets.Watchers["router"] = h.now.Unix()
	h.pass(time.Minute)
	h.want(1, "router watches Porchlight again")
}
