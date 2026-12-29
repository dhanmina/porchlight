package store

import (
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
)

// YEARS=5 go test ./store -run Years -v tells what each step costs with that much history.
// Without it, one small year with few things proves that the answers are right.
func TestYears(t *testing.T) {
	years, things := 1, 3
	if n, err := strconv.Atoi(os.Getenv("YEARS")); err == nil {
		years, things = n, 50
	}
	dir, now := t.TempDir(), time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	took := func(what string, do func() error) {
		start := time.Now()
		if err := do(); err != nil {
			t.Fatal(what, err)
		}
		t.Logf("%-34s %8.1f ms", what, float64(time.Since(start).Microseconds())/1000)
	}
	s, _, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	fill := func(step, seconds int, length time.Duration) {
		_, err := s.DB.Exec(`WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < ?), k(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM k WHERE i < ?)
			INSERT INTO history SELECT ?, k.i + 1, ? - n.i * ?, 203 + n.i % 70, 52 + n.i % 110, 405, 3001 + n.i % 30, 450 FROM k, n`,
			int(length.Seconds())/seconds-1, things-1, step, now.Unix()/int64(seconds)*int64(seconds), seconds)
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := range things {
		if _, err := s.DB.Exec("INSERT INTO name VALUES (?, ?)", i+1, fmt.Sprintf("thing-%02d", i)); err != nil {
			t.Fatal(err)
		}
	}
	fill(StepRaw, 30, 24*time.Hour)
	fill(StepFive, 300, 9*24*time.Hour)
	fill(StepHour, 3600, hourDays*24*time.Hour)
	fill(StepDay, 86400, time.Duration(years)*365*24*time.Hour)
	if _, err := s.DB.Exec("WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < ?) INSERT INTO outage (thing, start, end) SELECT 'thing-' || printf('%02d', i % ?), ? - i * 7200, ? - i * 7200 + 600 FROM n", years*4000, things, now.Unix(), now.Unix()); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(dir + "/history.db")
	t.Logf("%d years, %d things: %d MB", years, things, info.Size()>>20)

	took("open", func() (err error) { s, _, err = Open(dir); return })
	ids := make([]string, things)
	results := map[string]check.Result{}
	v := 12.5
	for i := range ids {
		ids[i] = fmt.Sprintf("thing-%02d", i)
		r := check.Result{OK: true, MS: &v}
		r.CPU = &v
		results[ids[i]] = r
	}
	later := now.Add(30 * time.Second)
	took("first check", func() error { return s.Add(later, results) })
	took("first squeeze and sweep", func() error { return s.Squeeze(later, 365*years) })
	for i := 1; i <= 25; i++ {
		later = later.Add(30 * time.Second)
		if err := s.Add(later, results); err != nil {
			t.Fatal(err)
		}
	}
	took("write 12 minutes", s.flush)
	took("squeeze, every 5 minutes", func() error { return s.Squeeze(later, 365*years) })
	for _, name := range []string{"hour", "day", "week", "month"} {
		took("40 lines of a "+name, func() error {
			span, err := s.Fit(name, ids, 30, later)
			for _, id := range ids[:min(40, len(ids))] {
				if line, e := s.Line(id, "cpu", span, later); e != nil || line[len(line)/2] == nil {
					return fmt.Errorf("%s: %v %v", id, e, line)
				}
			}
			return err
		})
	}
	took("outages for the overview", func() error {
		all, err := s.AllOutages(later.AddDate(0, 0, -30))
		if len(all) != things {
			return fmt.Errorf("%d things", len(all))
		}
		return err
	})
	took("sweep", func() error { s.swept = time.Time{}; return s.Squeeze(later, 365*years) })
	took("nightly copy", func() error { return s.Copy(later) })
	took("close", s.Close)
}
