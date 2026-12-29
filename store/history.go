package store

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

// History is kept in four sizes: every check for 1 day, 5 minutes for 9 days, one hour for 35
// days, and one number a day for as long as the owner wants. The longest graph is a month.
const (
	StepRaw  = 0
	StepFive = 300
	StepHour = 3600
	StepDay  = 86400

	hourDays = 35
)

const tables = `
CREATE TABLE IF NOT EXISTS history (
  step INTEGER, thing INTEGER, t INTEGER,
  ms INTEGER, cpu INTEGER, memory INTEGER, disk INTEGER, heat INTEGER,
  PRIMARY KEY (step, thing, t)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS outage (id INTEGER PRIMARY KEY, thing TEXT, start INTEGER, end INTEGER);
CREATE INDEX IF NOT EXISTS outage_thing ON outage (thing, start);
CREATE TABLE IF NOT EXISTS note (t INTEGER, thing TEXT, text TEXT);
CREATE INDEX IF NOT EXISTS note_thing ON note (thing, t);
CREATE TABLE IF NOT EXISTS past (thing TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS drive (thing TEXT, id TEXT, name TEXT, kind TEXT, PRIMARY KEY (thing, id));
CREATE TABLE IF NOT EXISTS health (thing TEXT, id TEXT, data TEXT, PRIMARY KEY (thing, id));
CREATE TABLE IF NOT EXISTS gap (start INTEGER PRIMARY KEY, end INTEGER, filled INTEGER);
CREATE TABLE IF NOT EXISTS away (start INTEGER PRIMARY KEY, why TEXT, off TEXT, okay INTEGER);
CREATE TABLE IF NOT EXISTS seen (thing TEXT PRIMARY KEY, up INTEGER, t INTEGER);
CREATE TABLE IF NOT EXISTS problem (id INTEGER PRIMARY KEY, open INTEGER, data TEXT);
`

// AddPast puts old numbers from Proxmox into the history. Our own numbers always win.
func (s *Store) AddPast(thing string, step int64, past []check.Past, now time.Time) error {
	// First finish our own blocks, so an old number never takes the place of a new one.
	if err := s.Squeeze(now, 0); err != nil {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Only the time before Porchlight. After that, a gap is a real gap, or fillGap knows it.
	last := now.Unix()
	var own sql.NullInt64
	if err := tx.QueryRow("SELECT min(t) FROM history WHERE step = 0 AND thing = "+short, thing).Scan(&own); err != nil {
		return err
	}
	if own.Valid {
		last = min(last, own.Int64)
	}
	last = last / step * step
	n, err := s.numberOf(tx, thing)
	if err != nil {
		return err
	}
	for i, p := range past {
		if p.CPU == nil {
			continue // it was off, or Proxmox does not know
		}
		cpu, memory, disk := p.Percents()
		// Proxmox may keep one number for a longer time than our step.
		start := int64(p.Time)
		end := start + step
		if i+1 < len(past) {
			end = min(int64(past[i+1].Time), start+13*3600)
		}
		for t := start / step * step; t < end && t < last; t += step {
			if _, err := tx.Exec("INSERT OR IGNORE INTO history VALUES (?,?,?,NULL,?,?,?,NULL)", step, n, t, s.small("cpu", cpu), s.small("memory", memory), s.small("disk", disk)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (s *Store) HasPast(thing string) bool {
	var n int
	s.DB.QueryRow("SELECT count(*) FROM past WHERE thing = ?", thing).Scan(&n)
	return n > 0
}

func (s *Store) MarkPast(thing string) error {
	_, err := s.DB.Exec("INSERT OR IGNORE INTO past VALUES (?)", thing)
	return err
}

// Span is what the graphs need to know about a range.
type Span struct {
	Length time.Duration
	From   int   // which size of history to read
	Step   int64 // seconds between two points
}

var Spans = map[string]Span{
	"hour":  {time.Hour, StepRaw, 20},
	"day":   {24 * time.Hour, StepFive, 300},
	"week":  {7 * 24 * time.Hour, StepHour, 3600},
	"month": {30 * 24 * time.Hour, StepHour, 4 * 3600},
}

// Fit makes a range shorter when there is not enough history to fill it, so a
// new graph is never an empty box with a dot in the corner.
func (s *Store) Fit(name string, things []string, often int, now time.Time) (Span, error) {
	if err := s.flush(); err != nil {
		return Spans[name], err
	}
	span := Spans[name]
	if name == "hour" {
		span.Step = int64(max(often, 20))
	}
	var first int64
	for _, id := range things {
		var t sql.NullInt64
		if err := s.DB.QueryRow("SELECT min((SELECT min(t) FROM history WHERE step = s.step AND thing = n.id)) FROM name n, (SELECT 0 AS step UNION ALL SELECT 300 UNION ALL SELECT 3600 UNION ALL SELECT 86400) s WHERE n.thing = ?", id).Scan(&t); err != nil {
			return span, err
		}
		if t.Valid && (first == 0 || t.Int64 < first) {
			first = t.Int64
		}
	}
	age := now.Sub(time.Unix(first, 0))
	if first == 0 || age >= span.Length {
		return span, nil
	}
	switch {
	case age < 2*time.Hour:
		span.From, span.Step = StepRaw, int64(max(often, 20))
	case age < 48*time.Hour:
		span.From, span.Step = StepFive, StepFive
	}
	span.Length = max(age, 5*time.Duration(span.Step)*time.Second)
	return span, nil
}

// HasHeat tells if there is any temperature of this thing.
func (s *Store) HasHeat(thing string) bool {
	var one int
	return s.DB.QueryRow("SELECT 1 FROM history WHERE step IN (0, 300, 3600, 86400) AND thing = "+short+" AND heat IS NOT NULL LIMIT 1", thing).Scan(&one) == nil
}

// Line gives one value for every step. Empty steps are nil.
func (s *Store) Line(thing, what string, span Span, now time.Time) ([]*float64, error) {
	lines, err := s.Lines(thing, []string{what}, span, now)
	return lines[what], err
}

// Lines reads several numbers of one thing at once.
func (s *Store) Lines(thing string, whats []string, span Span, now time.Time) (map[string][]*float64, error) {
	if err := s.flush(); err != nil {
		return nil, err
	}
	end := now.Unix()/span.Step*span.Step + span.Step
	count := int64(span.Length.Seconds()) / span.Step
	start := end - count*span.Step
	out, asked := map[string][]*float64{}, make([]bool, count)
	average, values, into := "", make([]sql.NullFloat64, len(whats)), []any{new(int64)}
	for i, what := range whats {
		out[what] = make([]*float64, count)
		average += ", avg(" + s.column(what) + ")"
		into = append(into, &values[i])
	}
	fill := func(step int, from int64) error {
		rows, err := s.DB.Query("SELECT t / ?"+average+" FROM history WHERE step = ? AND thing = "+short+" AND t >= ? AND t < ? GROUP BY 1", span.Step, step, thing, from, end)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := rows.Scan(into...); err != nil {
				return err
			}
			i := *into[0].(*int64) - start/span.Step
			if i < 0 || i >= count {
				continue
			}
			asked[i] = true
			for n, what := range whats {
				if v := values[n]; v.Valid && out[what][i] == nil {
					out[what][i] = &v.Float64
				}
			}
		}
		return rows.Err()
	}
	// The newest block is not finished yet, so read it from the smaller steps too.
	from := start
	for _, step := range []int{StepHour, StepFive, StepRaw} {
		if step > span.From {
			continue
		}
		if err := fill(step, from); err != nil {
			return nil, err
		}
		if done := s.finished(step); done != 0 {
			from = max(from, done)
		}
	}
	for _, what := range whats {
		line, seen := out[what], slices.Clone(asked)
		if span.From == StepRaw && span.Length >= time.Hour {
			if err := s.coarse(line, seen, thing, s.column(what), start, span.Step); err != nil {
				return nil, err
			}
		}
		// A check that came a second late skips a step. That is not a gap.
		for i := int64(1); i < count; i++ {
			if !seen[i] && line[i-1] != nil && seen[i-1] && (i+1 == count || line[i+1] != nil) {
				line[i] = line[i-1]
			}
		}
	}
	return out, nil
}

// coarse fills an hour with 5 minute numbers where there are no single checks,
// like the time before Porchlight was here.
func (s *Store) coarse(out []*float64, asked []bool, thing, column string, start, step int64) error {
	rows, err := s.DB.Query("SELECT t, "+column+" FROM history WHERE step = 300 AND thing = "+short+" AND t > ? AND "+column+" IS NOT NULL", thing, start-StepFive)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var t int64
		var v float64
		if err := rows.Scan(&t, &v); err != nil {
			return err
		}
		for at := t; at < t+StepFive; at += step {
			if i := (at - start) / step; at >= start && i < int64(len(out)) && !asked[i] {
				out[i], asked[i] = &v, true
			}
		}
	}
	return rows.Err()
}

// Usual is the normal answer time of the last week, and how many hours it knows.
func (s *Store) Usual(thing string, now time.Time) (float64, int, error) {
	rows, err := s.DB.Query("SELECT "+s.column("time")+" FROM history WHERE step = 3600 AND thing = "+short+" AND t >= ? AND ms IS NOT NULL ORDER BY ms", thing, now.AddDate(0, 0, -7).Unix())
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	var all []float64
	for rows.Next() {
		var v float64
		if err := rows.Scan(&v); err != nil {
			return 0, 0, err
		}
		all = append(all, v)
	}
	if len(all) == 0 {
		return 0, 0, rows.Err()
	}
	return all[len(all)/2], len(all), rows.Err()
}

type Outage struct {
	Start int64  `json:"start"`
	End   *int64 `json:"end"`
}

func (s *Store) StartOutage(thing string, at time.Time) error {
	_, err := s.DB.Exec("INSERT INTO outage (thing, start) VALUES (?, ?)", thing, at.Unix())
	return err
}

func (s *Store) EndOutage(thing string, at time.Time) error {
	_, err := s.DB.Exec("UPDATE outage SET end = ? WHERE thing = ? AND end IS NULL", at.Unix(), thing)
	return err
}

// Outages gives the times a thing was down since a moment, newest first.
func (s *Store) Outages(thing string, since time.Time) ([]Outage, error) {
	rows, err := s.DB.Query("SELECT start, end FROM outage WHERE thing = ? AND (end IS NULL OR end > ?) ORDER BY start DESC LIMIT 500", thing, since.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Outage{}
	for rows.Next() {
		var o Outage
		if err := rows.Scan(&o.Start, &o.End); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// AllOutages is Outages for everything at once, because the overview needs them all.
func (s *Store) AllOutages(since time.Time) (map[string][]Outage, error) {
	rows, err := s.DB.Query("SELECT thing, start, end FROM outage WHERE end IS NULL OR end > ? ORDER BY start DESC", since.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]Outage{}
	for rows.Next() {
		var id string
		var o Outage
		if err := rows.Scan(&id, &o.Start, &o.End); err != nil {
			return nil, err
		}
		out[id] = append(out[id], o)
	}
	return out, rows.Err()
}

func (s *Store) OpenOutages() (map[string]time.Time, error) {
	rows, err := s.DB.Query("SELECT thing, start FROM outage WHERE end IS NULL")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var id string
		var start int64
		if err := rows.Scan(&id, &start); err != nil {
			return nil, err
		}
		out[id] = time.Unix(start, 0)
	}
	return out, rows.Err()
}

type Note struct {
	T    int64  `json:"t"`
	Text string `json:"text"`
}

func (s *Store) AddNote(thing, text string, at time.Time) error {
	_, err := s.DB.Exec("INSERT INTO note VALUES (?, ?, ?)", at.Unix(), thing, text)
	return err
}

func (s *Store) Notes(thing string) ([]Note, error) {
	rows, err := s.DB.Query("SELECT t, text FROM note WHERE thing = ? ORDER BY t DESC LIMIT 100", thing)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Note{}
	for rows.Next() {
		var n Note
		if err := rows.Scan(&n.T, &n.Text); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) SaveProblem(p *model.Problem) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	open := p.End == 0 || !p.Told
	if p.ID == 0 {
		res, err := s.DB.Exec("INSERT INTO problem (open, data) VALUES (?, ?)", open, data)
		if err != nil {
			return err
		}
		p.ID, err = res.LastInsertId()
		return err
	}
	_, err = s.DB.Exec("UPDATE problem SET open = ?, data = ? WHERE id = ?", open, data, p.ID)
	return err
}

func (s *Store) OpenProblems() ([]*model.Problem, error) {
	return s.readProblems("SELECT id, data FROM problem WHERE open")
}

func (s *Store) readProblems(query string) ([]*model.Problem, error) {
	rows, err := s.DB.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Problem
	for rows.Next() {
		var id int64
		var data string
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		p := &model.Problem{}
		if err := json.Unmarshal([]byte(data), p); err != nil {
			continue
		}
		p.ID = id
		out = append(out, p)
	}
	return out, rows.Err()
}

// Clear removes what happened to one thing. What is going on right now stays.
func (s *Store) Clear(thing string) error {
	if err := s.flush(); err != nil {
		return err
	}
	for _, q := range []string{
		"DELETE FROM history WHERE step IN (0, 300, 3600, 86400) AND thing IN (SELECT id FROM name WHERE thing = ?1 OR thing LIKE ?1 || ':%')",
		"DELETE FROM outage WHERE thing = ? AND end IS NOT NULL",
		"DELETE FROM note WHERE thing = ?",
	} {
		if _, err := s.DB.Exec(q, thing); err != nil {
			return err
		}
	}
	return s.MarkPast(thing) // old numbers from Proxmox do not come back
}

// Forget removes everything about one thing.
func (s *Store) Forget(thing string) error {
	if err := s.Clear(thing); err != nil {
		return err
	}
	for _, q := range []string{"DELETE FROM outage WHERE thing = ?", "DELETE FROM past WHERE thing = ?", "DELETE FROM drive WHERE thing = ?", "DELETE FROM health WHERE thing = ?", "DELETE FROM seen WHERE thing = ?", "DELETE FROM name WHERE thing = ?1 OR thing LIKE ?1 || ':%'"} {
		if _, err := s.DB.Exec(q, thing); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.number = nil
	delete(s.seen, thing)
	return nil
}

// PastProblems gives the newest problems that are over.
func (s *Store) PastProblems() ([]*model.Problem, error) {
	return s.readProblems("SELECT id, data FROM problem WHERE NOT open ORDER BY id DESC LIMIT 40")
}

// Restarts gives what restarted since then, newest first.
func (s *Store) Restarts(since int64) ([]Event, error) {
	rows, err := s.DB.Query("SELECT t, thing FROM note WHERE text = 'Restarted' AND t >= ? ORDER BY t DESC LIMIT 100", since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.T, &e.Thing); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) Drives(thing string) ([]model.Drive, error) {
	rows, err := s.DB.Query("SELECT id, name, kind FROM drive WHERE thing = ? ORDER BY name", thing)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Drive
	for rows.Next() {
		var d model.Drive
		if err := rows.Scan(&d.ID, &d.Name, &d.Kind); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) SaveDrive(thing string, d model.Drive) error {
	_, err := s.DB.Exec("INSERT OR REPLACE INTO drive VALUES (?, ?, ?, ?)", thing, d.ID, d.Name, d.Kind)
	return err
}

func (s *Store) ForgetDrive(thing, id string) error {
	for _, q := range []string{"DELETE FROM drive WHERE thing = ? AND id = ?", "DELETE FROM health WHERE thing = ? AND id = ?"} {
		if _, err := s.DB.Exec(q, thing, id); err != nil {
			return err
		}
	}
	return nil
}

// Knows tells if there is any history of a thing.
func (s *Store) Knows(thing string) bool {
	s.flush()
	var n int
	s.DB.QueryRow("SELECT count(*) FROM (SELECT 1 FROM history WHERE step IN (0, 300, 3600, 86400) AND thing = "+short+" LIMIT 1)", thing).Scan(&n)
	return n > 0
}

// Size is the history itself.
func (s *Store) Size() int64 {
	return sizeOf(filepath.Join(s.Dir, historyName)) + sizeOf(filepath.Join(s.Dir, historyName+"-wal"))
}

// WholeSize also has the copies, and the one from before the update.
func (s *Store) WholeSize() int64 {
	total := s.Size() + sizeOf(filepath.Join(s.Dir, firstName))
	for _, name := range ListCopies(s.Dir) {
		total += sizeOf(filepath.Join(s.Dir, copiesName, name))
	}
	return total
}

func sizeOf(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

// Event is one line of "Lately".
type Event struct {
	T     int64  `json:"t"`
	Thing string `json:"thing,omitempty"`
	Text  string `json:"text"`
}

// Range is the lowest, the highest and the middle of a number between two moments, and how many
// hours it knows.
func (s *Store) Range(thing, what string, from, to time.Time) (low, high, middle float64, hours int, err error) {
	if err := s.flush(); err != nil {
		return 0, 0, 0, 0, err
	}
	var values [3]sql.NullFloat64
	column := s.column(what)
	err = s.DB.QueryRow("SELECT min(v), max(v), avg(v), count(v) FROM (SELECT "+column+" AS v FROM history WHERE step = 3600 AND thing = "+short+" AND t >= ? AND t < ?)", thing, from.Unix(), to.Unix()).Scan(&values[0], &values[1], &values[2], &hours)
	return values[0].Float64, values[1].Float64, values[2].Float64, hours, err
}
