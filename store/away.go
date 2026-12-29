package store

import (
	"encoding/json"
	"slices"
	"time"
)

// Why Porchlight did not check for a while.
const (
	ServerOff = "server"     // its server started after that
	OnlyOff   = "porchlight" // an update, or somebody stopped it
)

// Seen is how long a server ran at one moment. After a time without checks this tells if it
// restarted.
type Seen struct {
	Up int64 // seconds
	At int64
}

// Seen gives what the last Porchlight knew.
func (s *Store) Seen() (map[string]Seen, error) {
	rows, err := s.DB.Query("SELECT thing, up, t FROM seen")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Seen{}
	for rows.Next() {
		var thing string
		var one Seen
		if err := rows.Scan(&thing, &one.Up, &one.At); err != nil {
			return nil, err
		}
		out[thing] = one
	}
	return out, rows.Err()
}

// Saw remembers it. It goes to the disk together with the next rows.
func (s *Store) Saw(thing string, one Seen) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saw(thing, one)
}

func (s *Store) saw(thing string, one Seen) {
	if s.seen == nil {
		s.seen = map[string]Seen{}
	}
	s.seen[thing] = one
}

// SetAway says why nobody checked in a gap, and what was off.
func (s *Store) SetAway(g Gap) error {
	off, err := json.Marshal(g.Off)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec("INSERT INTO away VALUES (?, ?, ?, 0) ON CONFLICT (start) DO UPDATE SET why = excluded.why, off = excluded.off", g.Start, g.Why, off)
	return err
}

// OkayAway is when the owner saw all of them.
func (s *Store) OkayAway() error {
	_, err := s.DB.Exec("UPDATE away SET okay = 1")
	return err
}

// WasOff tells if this thing, or something that it runs on, was off in the gap.
func (g Gap) WasOff(things ...string) bool {
	return slices.ContainsFunc(things, func(id string) bool { return slices.Contains(g.Off, id) })
}

// Long is how many seconds it took.
func (g Gap) Long() time.Duration { return time.Duration(g.End-g.Start) * time.Second }
