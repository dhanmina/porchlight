package app

import (
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/store"
)

func TestGap(t *testing.T) {
	h := newHouse(t)
	h.pass(5 * time.Minute)
	from := h.now
	h.now = h.now.Add(4 * time.Minute) // an update
	h.pass(5 * time.Minute)
	gaps, err := h.app.store.Gaps(from.Add(-time.Hour))
	if err != nil || len(gaps) != 1 || gaps[0].End-gaps[0].Start < 230 {
		t.Fatalf("%v %+v", err, gaps)
	}
	if empty, _ := h.app.store.EmptyGaps(h.now); len(empty) != 1 {
		t.Fatal("it does not want to fill it")
	}
	some := func(v float64) *check.Amount { a := check.Amount(v); return &a }
	var past []check.Past
	for i := range 10 {
		past = append(past, check.Past{Time: check.Amount(from.Unix() - 60 + int64(i)*60), CPU: some(0.1), Mem: some(40), MaxMem: some(100)})
	}
	if err := h.app.store.FillGap("media", gaps[0], past, 20); err != nil {
		t.Fatal(err)
	}
	line, _ := h.app.store.Line("media", "memory", store.Span{Length: 12 * time.Minute, From: store.StepRaw, Step: 20}, h.now)
	for i, v := range line {
		if v == nil {
			t.Fatal("there is still a hole at", i)
		}
	}
	h.app.store.GapFilled(gaps[0])
	if empty, _ := h.app.store.EmptyGaps(h.now); len(empty) != 0 {
		t.Fatal("it fills it again")
	}
}
