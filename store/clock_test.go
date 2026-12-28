package store

import (
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
)

// clock plays a server with a wrong clock.
type clock struct {
	*testing.T
	s   *Store
	now time.Time
}

func (c *clock) run(long time.Duration) {
	c.Helper()
	ms := 12.0
	for end := c.now.Add(long); c.now.Before(end); c.now = c.now.Add(time.Minute) {
		if err := c.s.Add(c.now, map[string]check.Result{"web": {OK: true, MS: &ms}}); err != nil {
			c.Fatal(err)
		}
		if c.now.Minute()%5 == 0 {
			if err := c.s.Squeeze(c.now, 365); err != nil {
				c.Fatal(err)
			}
		}
	}
}

func (c *clock) count(query string, args ...any) (n int) {
	c.Helper()
	if err := c.s.flush(); err != nil {
		c.Fatal(err)
	}
	if err := c.s.DB.QueryRow(query, args...).Scan(&n); err != nil {
		c.Fatal(err)
	}
	return n
}

func newClock(t *testing.T) *clock {
	s, _, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	c := &clock{t, s, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}
	c.run(30 * time.Hour)
	return c
}

func (c *clock) again() {
	c.Helper()
	dir := c.s.Dir
	if err := c.s.Close(); err != nil {
		c.Fatal(err)
	}
	s, _, err := Open(dir)
	if err != nil {
		c.Fatal(err)
	}
	c.s = s
	c.Cleanup(func() { s.Close() })
}

const hours = "SELECT count(*) FROM history WHERE step = 3600 AND t < ?"

func TestClockJumpsToAFarYear(t *testing.T) {
	for _, restart := range []bool{false, true} {
		c := newClock(t)
		right, had := c.now, c.count(hours, c.now.Unix())
		if restart {
			c.again()
		}
		c.now = time.Date(2038, 1, 1, 0, 0, 0, 0, time.UTC)
		c.run(3 * time.Hour)
		if n := c.count(hours, right.Unix()); n < had || n < 25 {
			t.Fatalf("restart %v: %d hours before, %d after", restart, had, n)
		}
		if restart {
			c.again()
		}
		c.now = right.Add(3 * time.Hour)
		c.run(6 * time.Hour)
		if n := c.count(hours, c.now.Unix()); n < had+5 {
			t.Fatalf("restart %v: no new hours, %d and %d", restart, had, n)
		}
	}
}

// A small computer without a battery starts in the past, until the internet tells it the time.
func TestClockStartsInThePast(t *testing.T) {
	c := newClock(t)
	right, had := c.now, c.count(hours, c.now.Unix())
	c.again()
	c.now = time.Date(1970, 1, 1, 0, 5, 0, 0, time.UTC)
	c.run(4 * time.Minute)
	c.now = right.Add(20 * time.Minute)
	c.run(3 * time.Hour)
	gaps, err := c.s.Gaps(time.Unix(0, 0))
	if err != nil || len(gaps) != 1 || gaps[0].End-gaps[0].Start > 25*60 {
		t.Fatal(gaps, err)
	}
	if n := c.count(hours, c.now.Unix()); n < had+2 {
		t.Fatal(had, n)
	}
}

// Off for three weeks is not a wrong clock. What is too old goes, a day later.
func TestOffForWeeks(t *testing.T) {
	c := newClock(t)
	c.again()
	c.now = c.now.AddDate(0, 0, 21)
	c.run(32 * time.Hour)
	if n := c.count("SELECT count(*) FROM history WHERE step = 0 AND t < ?", c.now.AddDate(0, 0, -3).Unix()); n != 0 {
		t.Fatal(n, "old rows are still there")
	}
}
