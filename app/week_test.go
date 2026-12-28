package app

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/model"
)

// Ten days with 50 things, and something breaks all the time. Porchlight must not get
// bigger, and every message must be about something that really happened.
func TestTenDays(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	h := newHouse(t)
	for i := range 46 {
		h.app.settings.Things = append(h.app.settings.Things, model.Thing{ID: fmt.Sprint("t", i), Name: fmt.Sprint("thing ", i), Kind: model.KindPort, Address: "10.0.0.9:80"})
	}
	size := func() float64 {
		runtime.GC()
		runtime.GC()
		return feel().memory
	}
	var first float64
	broken := 0
	for day := range 10 {
		for hour := range 24 {
			id := fmt.Sprint("t", (day*24+hour)%46)
			h.fail[id] = true
			broken++
			h.pass(3 * time.Minute)
			h.fail[id] = false
			h.pass(5 * time.Minute)
			// The rest of the hour is quiet, and nobody needs to see every check of it.
			h.now = h.now.Add(52 * time.Minute)
			if err := h.app.store.Squeeze(h.now, 365); err != nil {
				t.Fatal(err)
			}
			if _, err := h.app.view(); err != nil {
				t.Fatal(err)
			}
		}
		if day == 1 {
			first = size()
		}
	}
	if last := size(); last > first+4 {
		t.Errorf("from %.1f to %.1f MB", first, last)
	}
	if n := len(h.phone.messages); n != broken {
		t.Errorf("%d messages for %d problems", n, broken)
	}
	if len(h.app.problems) != 0 || len(h.app.over) > 500 {
		t.Errorf("%d problems and %d numbers stay", len(h.app.problems), len(h.app.over))
	}
	var raw int
	h.app.store.DB.QueryRow("SELECT count(*) FROM history WHERE step = 0").Scan(&raw)
	if most := 51 * 25 * 24 * 9 / 3; raw > most {
		t.Errorf("%d single checks are still there, more than %d", raw, most)
	}
}
