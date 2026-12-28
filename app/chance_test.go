package app

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/model"
)

// Things break and come back by chance, Telegram is away now and then, and Porchlight
// restarts. Every real break is one message, a short one is none, and in the end each
// message says that it works again.
func TestAlarmsByChance(t *testing.T) {
	for seed := range uint64(12) {
		r := rand.New(rand.NewPCG(seed, 7))
		h := newHouse(t)
		for i := range 6 {
			h.app.settings.Things = append(h.app.settings.Things, model.Thing{ID: fmt.Sprint("t", i), Name: fmt.Sprint("thing", i), Kind: model.KindPort, Address: "10.0.0.9:80"})
		}
		h.app.files.SaveSettings(h.app.settings)
		h.pass(3 * time.Minute)
		type fault struct{ until, from time.Time }
		now, real := map[string]fault{}, map[string]int{}
		steps := 1500 // of 20 seconds
		for step := range steps {
			for i := range 6 {
				id := fmt.Sprint("t", i)
				f, broken := now[id]
				switch {
				case broken && !h.now.Before(f.until):
					delete(now, id)
					h.fail[id] = false
				case !broken && step < steps-100 && r.IntN(120) == 0:
					long := time.Duration(1+r.IntN(2)) * 20 * time.Second // nobody needs to hear about it
					if r.IntN(2) == 0 {
						long = time.Duration(12+r.IntN(200)) * 20 * time.Second
						real[fmt.Sprint("thing", i)]++
					}
					now[id] = fault{h.now.Add(long), h.now}
					h.fail[id] = true
				}
			}
			if step > steps-90 {
				for id := range now {
					delete(now, id)
					h.fail[id] = false
				}
				h.phone.offline.Store(false)
			} else if r.IntN(80) == 0 {
				h.phone.offline.Store(!h.phone.offline.Load())
			} else if r.IntN(150) == 0 {
				if err := h.app.store.Close(); err != nil {
					t.Fatal(err)
				}
				h.start()
			}
			h.pass(20 * time.Second)
		}
		h.pass(50 * time.Minute)
		if len(h.app.problems) != 0 {
			t.Fatalf("seed %d: still %d problems", seed, len(h.app.problems))
		}
		// A reminder is a second message about the same break, and it says "still".
		got, flapped := map[string]int{}, map[string]bool{}
		for _, m := range h.phone.messages {
			first, _, _ := strings.Cut(m, "\n")
			if !strings.Contains(first, "working again") && !strings.Contains(first, "steady again") && !strings.Contains(first, "went up and down") {
				t.Errorf("seed %d: never finished: %q", seed, m)
			}
			for name := range real {
				flapped[name] = flapped[name] || strings.Contains(m, name) && (strings.Contains(m, "steady again") || strings.Contains(m, "went up and down")) || strings.Contains(m, name) && strings.Contains(first, "things are working")
				if strings.Contains(first, name) && strings.Contains(m, "It was down for") {
					got[name]++
				}
			}
		}
		sum := 0
		for name, n := range real {
			sum += n
			if got[name] != n && !flapped[name] || got[name] > n {
				t.Errorf("seed %d: %s broke %d times, and %d messages came", seed, name, n, got[name])
			}
		}
		if sum < 10 {
			t.Errorf("seed %d: only %d breaks, that proves nothing", seed, sum)
		}
	}
}
