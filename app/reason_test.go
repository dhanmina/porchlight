package app

import (
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

// past writes hours of one number, the newest last. It goes from low to high again and again.
func (h *house) past(key, column string, hours int, low, high float64) {
	h.t.Helper()
	times := 10.0
	if column == "disk" {
		times = 100
	}
	db := h.app.store.DB
	if _, err := db.Exec("INSERT OR IGNORE INTO name (thing) VALUES (?)", key); err != nil {
		h.t.Fatal(err)
	}
	for i := 1; i <= hours; i++ {
		v := low
		if i%2 == 0 {
			v = high
		}
		at := h.now.Add(-time.Duration(i)*time.Hour).Unix() / 3600 * 3600
		if _, err := db.Exec("INSERT INTO history (step, thing, t, "+column+") VALUES (3600, (SELECT id FROM name WHERE thing = ?), ?, ?) ON CONFLICT DO UPDATE SET "+column+" = excluded."+column, key, at, int(v*times)); err != nil {
			h.t.Fatal(err)
		}
	}
}

func f(v float64) *float64 { return &v }

func hotServer(t *testing.T, cpu, d1, d2 float64) *house {
	h := newHouse(t)
	st := h.app.state("pve")
	st.Heat = f(cpu)
	st.Drives = []model.Drive{{ID: "d1", Name: "TOSHIBA", Kind: model.DriveHDD, Heat: f(d1)}, {ID: "d2", Name: "WD", Kind: model.DriveHDD, Heat: f(d2)}}
	for _, key := range []string{"pve", model.DriveKey("pve", "d1"), model.DriveKey("pve", "d2")} {
		h.past(key, "heat", 100, 45, 48)
	}
	return h
}

func (h *house) why(kind string, drives []string, value, limit float64) string {
	h.app.mu.Lock()
	defer h.app.mu.Unlock()
	t, _ := h.app.settings.Thing("pve")
	return h.app.reason(t, kind, drives, value, limit, h.now)
}

func TestWhyHot(t *testing.T) {
	first := "Your limit is 50 °C. In the last week it was 45 to 48 °C.\n"
	only := []string{"d1"}

	h := hotServer(t, 47, 51, 47)
	if got := h.why(model.IsHeat, only, 51, 50); got != first+"Only this drive is warmer. Look if air gets to it." {
		t.Error(got)
	}
	if got := h.why(model.IsHeat, []string{"d1", "d2"}, 52, 50); strings.Contains(got, "limit") || strings.Contains(got, "last week") {
		t.Error("two drives do not have one normal:", got)
	}
	h = hotServer(t, 55, 53, 54)
	if got := h.why(model.IsHeat, only, 53, 50); got != first+"The whole server is warmer, so look at the room and the fan." {
		t.Error(got)
	}

	// One container reads a lot, and it is not a short moment.
	h = hotServer(t, 47, 51, 47)
	for i := range 40 {
		h.now = h.now.Add(20 * time.Second)
		guests := []check.Guest{{Ref: "node/pve", Name: "pve", Type: "node", Node: "pve", Up: true}, {Ref: "lxc/104", Name: "work", Type: "lxc", Node: "pve", Up: true, Moved: int64(i) * 20 * (40 << 20)}, {Ref: "lxc/105", Name: "calm", Type: "lxc", Node: "pve", Up: true, Moved: int64(i) << 20}}
		h.app.guests = guests
		h.app.rememberFlow(guests, h.now)
	}
	if got := h.why(model.IsHeat, only, 51, 50); !strings.HasPrefix(got, first+"work reads and writes a lot since 12:0") {
		t.Error(got)
	}

	// The limit is low, and nothing is different.
	h = hotServer(t, 47, 48, 47)
	if got := h.why(model.IsHeat, only, 48, 46); !strings.HasSuffix(got, "That is not warmer than usual.") {
		t.Error(got)
	}

	// The CPU works hard.
	h = hotServer(t, 85, 47, 47)
	h.past("pve", "cpu", 100, 5, 8)
	h.app.state("pve").CPU = f(95)
	if got := h.why(model.IsHeat, nil, 85, 80); !strings.HasSuffix(got, "The CPU works more than usual, 95%.") {
		t.Error(got)
	}

	// No other temperature to look at.
	h = hotServer(t, 47, 51, 47)
	st := h.app.state("pve")
	st.Heat, st.Drives = nil, st.Drives[:1]
	if got := h.why(model.IsHeat, only, 51, 50); got != first+cannotSee {
		t.Error(got)
	}

	// Little history: no normal, no reason.
	h = newHouse(t)
	h.app.state("pve").Heat = f(85)
	h.past("pve", "heat", 10, 45, 48)
	if got := h.why(model.IsHeat, nil, 85, 80); got != "Your limit is 80 °C." {
		t.Error(got)
	}
}

func TestWhoUsesIt(t *testing.T) {
	h := newHouse(t)
	h.past("pve", "memory", 100, 60, 64)
	st := h.app.state("pve")
	st.MemUsed = 11 << 30
	guest := func(name string, gb int64) check.Guest {
		g := check.Guest{Ref: "lxc/" + name, Name: name, Type: "lxc", Node: "pve", Up: true}
		g.Result.MemUsed = gb << 30
		return g
	}
	h.app.guests = []check.Guest{guest("media", 6), guest("work", 2)}
	if got := h.why(model.IsMemory, nil, 92, 90); got != "Your limit is 90%. In the last week it was 60 to 64%.\nMost of it is media, 6 GB." {
		t.Error(got)
	}
	h.app.guests[0] = guest("media", 4)
	if got := h.why(model.IsMemory, nil, 92, 90); !strings.HasSuffix(got, "media uses the most, 4 GB.") {
		t.Error(got)
	}
	h.app.guests = nil
	if got := h.why(model.IsMemory, nil, 92, 90); !strings.HasSuffix(got, cannotSee) {
		t.Error(got)
	}

	st.DiskTotal = 100 << 30
	h.past("pve", "disk", 24*8, 70, 70)
	if got := h.why(model.IsDisk, nil, 87, 85); !strings.HasSuffix(got, "\n17 GB more since yesterday.") {
		t.Error(got)
	}
	if got := h.why(model.IsDisk, nil, 70.2, 65); strings.Contains(got, "more") {
		t.Error("nothing grew:", got)
	}
}

// The lines arrive in the message, each one on its own.
func TestWhyIsInTheMessage(t *testing.T) {
	h := newHouse(t)
	h.past("pve", "memory", 100, 60, 64)
	h.app.guests = nil
	h.mem = 95
	h.pass(15 * time.Minute)
	all := strings.Join(h.phone.messages, "\n---\n")
	if !strings.Contains(all, "Your limit is 90%. In the last week it was") {
		t.Error(all)
	}
}

func TestLongMessageFits(t *testing.T) {
	names := make([]string, 90)
	for i := range names {
		names[i] = strings.Repeat("long name ", 6)
	}
	if got := model.Names(names); len(got) > 1200 || !strings.Contains(got, " more") {
		t.Error(len(got), got[max(0, len(got)-80):])
	}
}
