package main

import (
	"context"
	"log"
	"slices"
	"time"
)

// Gap is a time when Porchlight itself was off.
type Gap struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

func (s *Store) gaps(since time.Time) ([]Gap, error) {
	return s.readGaps("SELECT start, end FROM gap WHERE end > ? ORDER BY start DESC LIMIT 200", since.Unix())
}

// emptyGaps are not filled yet. Proxmox needs a moment to write down the last minutes.
func (s *Store) emptyGaps(now time.Time) ([]Gap, error) {
	return s.readGaps("SELECT start, end FROM gap WHERE filled = 0 AND start > ? AND end < ?", now.Add(-23*time.Hour).Unix(), now.Add(-2*time.Minute).Unix())
}

func (s *Store) readGaps(query string, args ...any) ([]Gap, error) {
	rows, err := s.db.Query(query, args...)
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

func (s *Store) gapFilled(g Gap) error {
	_, err := s.db.Exec("UPDATE gap SET filled = 1 WHERE start = ?", g.Start)
	return err
}

// fillGap puts what Proxmox remembers into a gap. Between two of its moments the line is straight.
func (s *Store) fillGap(thing string, g Gap, past []Past, every int64) error {
	if err := s.flush(); err != nil {
		return err
	}
	tx, err := s.db.Begin()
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
		c1, m1, d1 := past[i-1].percents()
		c2, m2, d2 := past[i].percents()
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
	for _, step := range []int64{stepFive, stepHour} {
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

// fillGaps asks Proxmox what happened while Porchlight was off, like during an update.
func (a *App) fillGaps(ctx context.Context, now time.Time) {
	gaps, err := a.store.emptyGaps(now)
	if err != nil || len(gaps) == 0 {
		return
	}
	a.mu.Lock()
	link, secret, every := a.settings.Proxmox, a.secrets.Proxmox, int64(a.settings.Often)
	guests, things := slices.Clone(a.guests), slices.Clone(a.settings.Things)
	a.mu.Unlock()
	if link.Address != "" && len(guests) == 0 {
		return // not connected yet, try again later
	}
	for _, t := range things {
		i := slices.IndexFunc(guests, func(g Guest) bool { return g.Ref == t.Address })
		if t.Kind != KindProxmox || i < 0 {
			continue
		}
		var past []Past
		if _, err := proxmoxGet(ctx, link, secret, rrdPath(guests[i])+"?timeframe=day&cf=AVERAGE", &past); err != nil {
			return
		}
		for _, g := range gaps {
			if g.Start < t.Cleared {
				continue
			}
			if err := a.store.fillGap(t.ID, g, past, every); err != nil {
				log.Println("could not fill a gap:", err)
			}
		}
	}
	for _, g := range gaps {
		a.store.gapFilled(g)
	}
}
