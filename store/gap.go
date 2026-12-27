package store

import (
	"time"

	"github.com/dhanmina/porchlight/check"
)

// Gap is a time when Porchlight itself was off.
type Gap struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

func (s *Store) Gaps(since time.Time) ([]Gap, error) {
	return s.readGaps("SELECT start, end FROM gap WHERE end > ? ORDER BY start DESC LIMIT 200", since.Unix())
}

// EmptyGaps are not filled yet. Proxmox needs a moment to write down the last minutes.
func (s *Store) EmptyGaps(now time.Time) ([]Gap, error) {
	return s.readGaps("SELECT start, end FROM gap WHERE filled = 0 AND start > ? AND end < ?", now.Add(-23*time.Hour).Unix(), now.Add(-2*time.Minute).Unix())
}

func (s *Store) readGaps(query string, args ...any) ([]Gap, error) {
	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Gap{}
	for rows.Next() {
		var g Gap
		if err := rows.Scan(&g.Start, &g.End); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) GapFilled(g Gap) error {
	_, err := s.DB.Exec("UPDATE gap SET filled = 1 WHERE start = ?", g.Start)
	return err
}

// FillGap puts what Proxmox remembers into a gap. Between two of its moments the line is straight.
func (s *Store) FillGap(thing string, g Gap, past []check.Past, every int64) error {
	if err := s.flush(); err != nil {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	between := func(a, b *float64, part float64) *float64 {
		if a == nil || b == nil {
			return nil
		}
		v := *a + (*b-*a)*part
		return &v
	}
	for i := 1; i < len(past); i++ {
		from, to := int64(past[i-1].Time), int64(past[i].Time)
		if to <= g.Start || from >= g.End || to <= from || to-from > 300 {
			continue
		}
		c1, m1, d1 := past[i-1].Percents()
		c2, m2, d2 := past[i].Percents()
		for t := g.Start + every; t < g.End; t += every {
			if t < from || t >= to || (c1 == nil && m1 == nil) {
				continue
			}
			part := float64(t-from) / float64(to-from)
			if _, err := tx.Exec("INSERT OR IGNORE INTO history VALUES (0, ?, ?, NULL, ?, ?, ?, NULL)", thing, t, between(c1, c2, part), between(m1, m2, part), between(d1, d2, part)); err != nil {
				return err
			}
		}
	}
	// The bigger steps of that time may be finished already.
	for _, step := range []int64{StepFive, StepHour} {
		_, err := tx.Exec(`INSERT OR IGNORE INTO history
			SELECT ?1, thing, t / ?1 * ?1, avg(ms), avg(cpu), avg(memory), avg(disk), avg(heat)
			FROM history WHERE step = 0 AND thing = ?2 AND t >= ?3 / ?1 * ?1 AND t < ?4 AND t / ?1 * ?1 <= (SELECT max(t) FROM history WHERE step = ?1) GROUP BY t / ?1`,
			step, thing, g.Start, g.End)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
