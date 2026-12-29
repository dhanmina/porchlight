package store

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
)

// Squeeze and the graphs jump over rows to be fast. The plain and slow way must give the same.
func TestFastWayIsRight(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	s, _, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Date(2026, 3, 1, 0, 0, 7, 0, time.UTC)
	for i := range 4000 {
		now = now.Add(time.Duration(25+r.IntN(20)) * time.Second)
		if i == 2000 {
			now = now.Add(5 * time.Hour) // it was off
		}
		results := map[string]check.Result{}
		for n := range 5 {
			if r.IntN(10) == 0 || n == 4 && i < 3000 { // some are missing, and one is new
				continue
			}
			ms, cpu := r.Float64()*500, r.Float64()*100
			one := check.Result{OK: true, MS: &ms}
			if n%2 == 0 {
				one.CPU = &cpu
			}
			results[fmt.Sprint("thing", n)] = one
		}
		if err := s.Add(now, results); err != nil {
			t.Fatal(err)
		}
		if i%11 == 0 {
			if err := s.Squeeze(now, 365); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, step := range []struct{ from, to int }{{StepRaw, StepFive}, {StepFive, StepHour}, {StepHour, StepDay}} {
		var wrong, all int
		err := s.DB.QueryRow(`WITH plain AS (SELECT thing, t / ?2 * ?2 AS b, avg(ms) AS ms, avg(cpu) AS cpu FROM history WHERE step = ?1 AND t < ?3 AND t >= (SELECT min(t) / ?2 * ?2 + ?2 FROM history WHERE step = ?1) GROUP BY 1, 2)
			SELECT count(*), total(h.t IS NULL OR abs(ifnull(plain.ms, -1) - ifnull(h.ms, -1)) > 0.501 OR abs(ifnull(plain.cpu, -1) - ifnull(h.cpu, -1)) > 0.501)
			FROM plain LEFT JOIN history h ON h.step = ?2 AND h.thing = plain.thing AND h.t = plain.b`, step.from, step.to, s.finished(step.to)).Scan(&all, &wrong)
		if err != nil || wrong != 0 || step.to != StepDay && all < 30 {
			t.Fatalf("%d of %d blocks of %d s are wrong: %v", wrong, all, step.to, err)
		}
	}
	for _, name := range []string{"day", "week", "month"} {
		for n := range 5 {
			id := fmt.Sprint("thing", n)
			fast, err := s.Lines(id, []string{"time", "cpu"}, Spans[name], now)
			if err != nil {
				t.Fatal(err)
			}
			s.mu.Lock()
			keep := s.blocks
			s.blocks = nil // now it reads everything from all steps
			s.mu.Unlock()
			slow, err := s.Lines(id, []string{"time", "cpu"}, Spans[name], now)
			if err != nil {
				t.Fatal(err)
			}
			s.blocks = keep
			for what := range fast {
				for i := range fast[what] {
					a, b := fast[what][i], slow[what][i]
					if (a == nil) != (b == nil) || a != nil && *a != *b {
						t.Fatalf("%s %s %s: step %d is not the same", name, id, what, i)
					}
				}
			}
		}
	}
	// What is too old goes, and nothing else.
	var before, after int
	count := func(n *int) {
		s.DB.QueryRow("SELECT count(*) FROM history WHERE step = 0 AND t >= ?", now.AddDate(0, 0, -1).Unix()).Scan(n)
	}
	count(&before)
	s.swept = time.Time{}
	if err := s.Squeeze(now, 365); err != nil {
		t.Fatal(err)
	}
	count(&after)
	var left int
	s.DB.QueryRow("SELECT count(*) FROM history WHERE step = 0 AND t < ?", now.AddDate(0, 0, -1).Unix()).Scan(&left)
	if left != 0 || before != after || after == 0 {
		t.Fatalf("%d old ones left, %d before, %d after", left, before, after)
	}
}
