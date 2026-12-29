package store

import (
	"encoding/json"
	"time"

	"github.com/dhanmina/porchlight/check"
)

// Gap is a time when Porchlight itself was off.
type Gap struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`

	// Only when it took long enough to talk about it.
	Why  string   `json:"why,omitempty"`
	Off  []string `json:"off,omitempty"` // servers that were off too
	Okay bool     `json:"-"`
}

func (s *Store) Gaps(since time.Time) ([]Gap, error) {
	return s.readGaps(selectGap+"end > ? ORDER BY gap.start DESC LIMIT 200", since.Unix())
}

// EmptyGaps are not filled yet. Proxmox needs a moment to write down the last minutes.
func (s *Store) EmptyGaps(now time.Time) ([]Gap, error) {
	return s.readGaps(selectGap+"filled = 0 AND gap.start > ? AND end < ?", now.Add(-23*time.Hour).Unix(), now.Add(-2*time.Minute).Unix())
}

const selectGap = "SELECT gap.start, end, ifnull(why, ''), ifnull(off, 'null'), ifnull(okay, 0) FROM gap LEFT JOIN away ON away.start = gap.start WHERE "

func (s *Store) readGaps(query string, args ...any) ([]Gap, error) {
	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Gap{}
	for rows.Next() {
		var g Gap
		var off string
		if err := rows.Scan(&g.Start, &g.End, &g.Why, &off, &g.Okay); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(off), &g.Off); err != nil {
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
	n, err := s.numberOf(tx, thing)
	if err != nil {
		return err
	}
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
			if _, err := tx.Exec("INSERT OR IGNORE INTO history VALUES (0, ?, ?, NULL, ?, ?, ?, NULL)", n, t, s.small("cpu", between(c1, c2, part)), s.small("memory", between(m1, m2, part)), s.small("disk", between(d1, d2, part))); err != nil {
				return err
			}
		}
	}
	// The bigger steps of that time may be finished already.
	for _, step := range []int64{StepFive, StepHour, StepDay} {
		_, err := tx.Exec(`INSERT OR IGNORE INTO history
			SELECT ?1, thing, t / ?1 * ?1, `+s.averages()+`
			FROM history WHERE step = 0 AND thing = ?2 AND t >= ?3 / ?1 * ?1 AND t < ?4 AND t / ?1 * ?1 <= (SELECT max(t) FROM history WHERE step = ?1) GROUP BY t / ?1`,
			step, n, g.Start, g.End)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
