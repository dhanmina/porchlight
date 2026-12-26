package main

import (
	"testing"
	"time"
)

func TestGap(t *testing.T) {
	h := newHouse(t)
	h.pass(5 * time.Minute)
	from := h.now
	h.now = h.now.Add(4 * time.Minute) // an update
	h.pass(5 * time.Minute)
	gaps, err := h.app.store.gaps(from.Add(-time.Hour))
	if err != nil || len(gaps) != 1 || gaps[0].End-gaps[0].Start < 230 {
		t.Fatalf("%v %+v", err, gaps)
	}
	if empty, _ := h.app.store.emptyGaps(h.now); len(empty) != 1 {
		t.Fatal("it does not want to fill it")
	}
	some := func(v float64) *amount { a := amount(v); return &a }
	var past []Past
	for i := range 10 {
		past = append(past, Past{Time: amount(from.Unix() - 60 + int64(i)*60), CPU: some(0.1), Mem: some(40), MaxMem: some(100)})
	}
	if err := h.app.store.fillGap("media", gaps[0], past, 20); err != nil {
		t.Fatal(err)
	}
	line, _ := h.app.store.line("media", "memory", Span{12 * time.Minute, stepRaw, 20}, h.now)
	for i, v := range line {
		if v == nil {
			t.Fatal("there is still a hole at", i)
		}
	}
	h.app.store.gapFilled(gaps[0])
	if empty, _ := h.app.store.emptyGaps(h.now); len(empty) != 0 {
		t.Fatal("it fills it again")
	}
}
