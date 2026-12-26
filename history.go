package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// History is kept in three sizes: every check for 2 days, 5 minutes for 9 days,
// and one hour for as long as the owner wants.
const (
	stepRaw  = 0
	stepFive = 300
	stepHour = 3600
)

type Store struct {
	db    *sql.DB
	dir   string
	last  int64 // when it wrote the last time
	often int64 // seconds between two checks
}

const tables = `
CREATE TABLE IF NOT EXISTS history (
  step INTEGER, thing TEXT, t INTEGER,
  ms REAL, cpu REAL, memory REAL, disk REAL, heat REAL,
  PRIMARY KEY (step, thing, t)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS outage (id INTEGER PRIMARY KEY, thing TEXT, start INTEGER, end INTEGER);
CREATE INDEX IF NOT EXISTS outage_thing ON outage (thing, start);
CREATE TABLE IF NOT EXISTS note (t INTEGER, thing TEXT, text TEXT);
CREATE INDEX IF NOT EXISTS note_thing ON note (thing, t);
CREATE TABLE IF NOT EXISTS past (thing TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS drive (thing TEXT, id TEXT, name TEXT, kind TEXT, PRIMARY KEY (thing, id));
CREATE TABLE IF NOT EXISTS gap (start INTEGER PRIMARY KEY, end INTEGER, filled INTEGER);
CREATE TABLE IF NOT EXISTS problem (id INTEGER PRIMARY KEY, open INTEGER, data TEXT);
`

// openStore opens the history. If the file is damaged it goes back to the newest good copy.
func openStore(dir string) (s *Store, repaired string, err error) {
	path := filepath.Join(dir, "history.db")
	if s, err = tryStore(dir, path); err == nil {
		return s, "", nil
	}
	log.Println("history is damaged:", err)
	stamp := time.Now().Format("2006-01-02-150405")
	for _, end := range []string{"", "-wal", "-shm"} {
		os.Rename(path+end, path+".damaged-"+stamp+end)
	}
	copies := listCopies(dir)
	slices.Reverse(copies)
	for _, name := range copies {
		data, readErr := os.ReadFile(filepath.Join(dir, "copies", name))
		if readErr != nil || os.WriteFile(path, data, 0o600) != nil {
			continue
		}
		if s, err = tryStore(dir, path); err == nil {
			return s, "The history file was damaged. Porchlight went back to the copy from " + strings.TrimSuffix(strings.TrimPrefix(name, "history-"), ".db") + ".", nil
		}
		os.Remove(path)
	}
	s, err = tryStore(dir, path)
	return s, "The history file was damaged and there was no copy, so the history starts again.", err
}

func tryStore(dir, path string) (*Store, error) {
	db, err := sql.Open("sqlite3", "file:"+path+"?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	var state string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&state); err != nil || state != "ok" {
		db.Close()
		return nil, fmt.Errorf("%s %v", state, err)
	}
	if _, err := db.Exec(tables); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, dir: dir}, nil
}

func (s *Store) add(now time.Time, results map[string]Result) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.last == 0 {
		var last sql.NullInt64
		if err := tx.QueryRow("SELECT max(t) FROM history WHERE step = 0").Scan(&last); err != nil {
			return err
		}
		s.last = last.Int64
	}
	// Nothing was written for a while, so Porchlight itself was off.
	if s.last != 0 && now.Unix()-s.last > max(90, 3*s.often) {
		if _, err := tx.Exec("INSERT OR REPLACE INTO gap VALUES (?, ?, 0)", s.last, now.Unix()); err != nil {
			return err
		}
	}
	s.last = now.Unix()
	for id, r := range results {
		if r.Unknown {
			continue
		}
		if _, err := tx.Exec("INSERT OR REPLACE INTO history VALUES (?,?,?,?,?,?,?,?)", stepRaw, id, now.Unix(), r.MS, r.CPU, r.Memory, r.Disk, r.Heat); err != nil {
			return err
		}
		for _, d := range r.Drives {
			if d.Gone {
				continue
			}
			if _, err := tx.Exec("INSERT OR REPLACE INTO history VALUES (?,?,?,NULL,NULL,NULL,?,?)", stepRaw, driveKey(id, d.ID), now.Unix(), d.Disk, d.Heat); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// squeeze turns finished blocks of small steps into one bigger step, then removes what is too old.
func (s *Store) squeeze(now time.Time, keepDays int) error {
	for _, step := range []struct{ from, to, days int }{{stepRaw, stepFive, 2}, {stepFive, stepHour, 9}} {
		end := now.Unix() / int64(step.to) * int64(step.to)
		var last sql.NullInt64
		if err := s.db.QueryRow("SELECT max(t) FROM history WHERE step = ?", step.to).Scan(&last); err != nil {
			return err
		}
		start := int64(0)
		if last.Valid {
			start = last.Int64 + int64(step.to)
		}
		if start < end {
			_, err := s.db.Exec(`INSERT OR REPLACE INTO history
				SELECT ?, thing, t / ? * ?, avg(ms), avg(cpu), avg(memory), avg(disk), avg(heat)
				FROM history WHERE step = ? AND t >= ? AND t < ? GROUP BY thing, t / ?`,
				step.to, step.to, step.to, step.from, start, end, step.to)
			if err != nil {
				return err
			}
		}
		if _, err := s.db.Exec("DELETE FROM history WHERE step = ? AND t < ?", step.from, now.AddDate(0, 0, -step.days).Unix()); err != nil {
			return err
		}
	}
	if keepDays > 0 {
		old := now.AddDate(0, 0, -keepDays).Unix()
		for _, q := range []string{"DELETE FROM history WHERE step = 3600 AND t < ?", "DELETE FROM outage WHERE end IS NOT NULL AND end < ?", "DELETE FROM note WHERE t < ?"} {
			if _, err := s.db.Exec(q, old); err != nil {
				return err
			}
		}
	}
	return nil
}

// addPast puts old numbers from Proxmox into the history. Our own numbers always win.
func (s *Store) addPast(thing string, step int64, past []Past, now time.Time) error {
	// First finish our own blocks, so an old number never takes the place of a new one.
	if err := s.squeeze(now, 0); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Only the time before Porchlight. After that, a gap is a real gap, or fillGap knows it.
	last := now.Unix()
	var own sql.NullInt64
	if err := tx.QueryRow("SELECT min(t) FROM history WHERE step = 0 AND thing = ?", thing).Scan(&own); err != nil {
		return err
	}
	if own.Valid {
		last = min(last, own.Int64)
	}
	last = last / step * step
	for i, p := range past {
		if p.CPU == nil {
			continue // it was off, or Proxmox does not know
		}
		cpu, memory, disk := p.percents()
		// Proxmox may keep one number for a longer time than our step.
		start := int64(p.Time)
		end := start + step
		if i+1 < len(past) {
			end = min(int64(past[i+1].Time), start+13*3600)
		}
		for t := start / step * step; t < end && t < last; t += step {
			if _, err := tx.Exec("INSERT OR IGNORE INTO history VALUES (?,?,?,NULL,?,?,?,NULL)", step, thing, t, cpu, memory, disk); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (s *Store) hasPast(thing string) bool {
	var n int
	s.db.QueryRow("SELECT count(*) FROM past WHERE thing = ?", thing).Scan(&n)
	return n > 0
}

func (s *Store) markPast(thing string) error {
	_, err := s.db.Exec("INSERT OR IGNORE INTO past VALUES (?)", thing)
	return err
}

// Span is what the graphs need to know about a range.
type Span struct {
	Length time.Duration
	From   int   // which size of history to read
	Step   int64 // seconds between two points
}

var spans = map[string]Span{
	"hour":  {time.Hour, stepRaw, 20},
	"day":   {24 * time.Hour, stepFive, 300},
	"week":  {7 * 24 * time.Hour, stepHour, 3600},
	"month": {30 * 24 * time.Hour, stepHour, 4 * 3600},
}

// fit makes a range shorter when there is not enough history to fill it, so a
// new graph is never an empty box with a dot in the corner.
func (s *Store) fit(name string, things []string, often int, now time.Time) (Span, error) {
	span := spans[name]
	if name == "hour" {
		span.Step = int64(max(often, 20))
	}
	var first int64
	for _, id := range things {
		var t sql.NullInt64
		if err := s.db.QueryRow("SELECT min(t) FROM (SELECT min(t) AS t FROM history WHERE step = 0 AND thing = ?1 UNION ALL SELECT min(t) FROM history WHERE step = 300 AND thing = ?1 UNION ALL SELECT min(t) FROM history WHERE step = 3600 AND thing = ?1)", id).Scan(&t); err != nil {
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
		span.From, span.Step = stepRaw, int64(max(often, 20))
	case age < 48*time.Hour:
		span.From, span.Step = stepFive, stepFive
	}
	span.Length = max(age, 5*time.Duration(span.Step)*time.Second)
	return span, nil
}

var columns = map[string]string{"time": "ms", "cpu": "cpu", "memory": "memory", "disk": "disk", "heat": "heat"}

// line gives one value for every step. Empty steps are nil.
func (s *Store) line(thing, what string, span Span, now time.Time) ([]*float64, error) {
	column := columns[what]
	end := now.Unix()/span.Step*span.Step + span.Step
	count := int64(span.Length.Seconds()) / span.Step
	start := end - count*span.Step
	out, asked := make([]*float64, count), make([]bool, count)
	fill := func(step int) error {
		rows, err := s.db.Query("SELECT t / ?, avg("+column+") FROM history WHERE step = ? AND thing = ? AND t >= ? AND t < ? GROUP BY 1", span.Step, step, thing, start, end)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var at int64
			var v sql.NullFloat64
			if err := rows.Scan(&at, &v); err != nil {
				return err
			}
			i := at - start/span.Step
			if i < 0 || i >= count {
				continue
			}
			asked[i] = true
			if v.Valid && out[i] == nil {
				out[i] = &v.Float64
			}
		}
		return rows.Err()
	}
	if err := fill(span.From); err != nil {
		return nil, err
	}
	if span.From == stepRaw && span.Length >= time.Hour {
		if err := s.coarse(out, asked, thing, column, start, span.Step); err != nil {
			return nil, err
		}
	}
	// The newest block is not finished yet, so read it from the smaller steps.
	if span.From == stepHour {
		if err := fill(stepFive); err != nil {
			return nil, err
		}
	}
	if span.From != stepRaw {
		if err := fill(stepRaw); err != nil {
			return nil, err
		}
	}
	// A check that came a second late skips a step. That is not a gap.
	for i := int64(1); i < count; i++ {
		if !asked[i] && out[i-1] != nil && asked[i-1] && (i+1 == count || out[i+1] != nil) {
			out[i] = out[i-1]
		}
	}
	return out, nil
}

// coarse fills an hour with 5 minute numbers where there are no single checks,
// like the time before Porchlight was here.
func (s *Store) coarse(out []*float64, asked []bool, thing, column string, start, step int64) error {
	rows, err := s.db.Query("SELECT t, "+column+" FROM history WHERE step = 300 AND thing = ? AND t > ? AND "+column+" IS NOT NULL", thing, start-stepFive)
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
		for at := t; at < t+stepFive; at += step {
			if i := (at - start) / step; at >= start && i < int64(len(out)) && !asked[i] {
				out[i], asked[i] = &v, true
			}
		}
	}
	return rows.Err()
}

// average of one number between two moments, from every check.
func (s *Store) average(thing, what string, from, to time.Time) (float64, int, error) {
	var v sql.NullFloat64
	var n int
	c := columns[what]
	err := s.db.QueryRow("SELECT avg("+c+"), count("+c+") FROM history WHERE step = 0 AND thing = ? AND t >= ? AND t <= ?", thing, from.Unix(), to.Unix()).Scan(&v, &n)
	return v.Float64, n, err
}

// usual is the normal answer time of the last week, and how many hours it knows.
func (s *Store) usual(thing string, now time.Time) (float64, int, error) {
	rows, err := s.db.Query("SELECT ms FROM history WHERE step = 3600 AND thing = ? AND t >= ? AND ms IS NOT NULL ORDER BY ms", thing, now.AddDate(0, 0, -7).Unix())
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

func (s *Store) startOutage(thing string, at time.Time) error {
	_, err := s.db.Exec("INSERT INTO outage (thing, start) VALUES (?, ?)", thing, at.Unix())
	return err
}

func (s *Store) endOutage(thing string, at time.Time) error {
	_, err := s.db.Exec("UPDATE outage SET end = ? WHERE thing = ? AND end IS NULL", at.Unix(), thing)
	return err
}

// outages gives the times a thing was down since a moment, newest first.
func (s *Store) outages(thing string, since time.Time) ([]Outage, error) {
	rows, err := s.db.Query("SELECT start, end FROM outage WHERE thing = ? AND (end IS NULL OR end > ?) ORDER BY start DESC LIMIT 500", thing, since.Unix())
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

func (s *Store) openOutages() (map[string]time.Time, error) {
	rows, err := s.db.Query("SELECT thing, start FROM outage WHERE end IS NULL")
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

func (s *Store) addNote(thing, text string, at time.Time) error {
	_, err := s.db.Exec("INSERT INTO note VALUES (?, ?, ?)", at.Unix(), thing, text)
	return err
}

func (s *Store) notes(thing string) ([]Note, error) {
	rows, err := s.db.Query("SELECT t, text FROM note WHERE thing = ? ORDER BY t DESC LIMIT 100", thing)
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

func (s *Store) saveProblem(p *Problem) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	open := p.End == 0 || !p.Told
	if p.ID == 0 {
		res, err := s.db.Exec("INSERT INTO problem (open, data) VALUES (?, ?)", open, data)
		if err != nil {
			return err
		}
		p.ID, err = res.LastInsertId()
		return err
	}
	_, err = s.db.Exec("UPDATE problem SET open = ?, data = ? WHERE id = ?", open, data, p.ID)
	return err
}

func (s *Store) openProblems() ([]*Problem, error) {
	return s.readProblems("SELECT id, data FROM problem WHERE open")
}

func (s *Store) readProblems(query string) ([]*Problem, error) {
	rows, err := s.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Problem
	for rows.Next() {
		var id int64
		var data string
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		p := &Problem{}
		if err := json.Unmarshal([]byte(data), p); err != nil {
			continue
		}
		p.ID = id
		out = append(out, p)
	}
	return out, rows.Err()
}

// clear removes what happened to one thing. What is going on right now stays.
func (s *Store) clear(thing string) error {
	for _, q := range []string{
		"DELETE FROM history WHERE step IN (0, 300, 3600) AND (thing = ?1 OR thing LIKE ?1 || ':%')",
		"DELETE FROM outage WHERE thing = ? AND end IS NOT NULL",
		"DELETE FROM note WHERE thing = ?",
	} {
		if _, err := s.db.Exec(q, thing); err != nil {
			return err
		}
	}
	return s.markPast(thing) // old numbers from Proxmox do not come back
}

// forget removes everything about one thing.
func (s *Store) forget(thing string) error {
	if err := s.clear(thing); err != nil {
		return err
	}
	for _, q := range []string{"DELETE FROM outage WHERE thing = ?", "DELETE FROM past WHERE thing = ?", "DELETE FROM drive WHERE thing = ?"} {
		if _, err := s.db.Exec(q, thing); err != nil {
			return err
		}
	}
	return nil
}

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

// pastProblems gives the newest problems that are over.
func (s *Store) pastProblems() ([]*Problem, error) {
	return s.readProblems("SELECT id, data FROM problem WHERE NOT open ORDER BY id DESC LIMIT 40")
}

// restarts gives what restarted since then, newest first.
func (s *Store) restarts(since int64) ([]Event, error) {
	rows, err := s.db.Query("SELECT t, thing FROM note WHERE text = 'Restarted' AND t >= ? ORDER BY t DESC LIMIT 100", since)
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

func (s *Store) drives(thing string) ([]Drive, error) {
	rows, err := s.db.Query("SELECT id, name, kind FROM drive WHERE thing = ? ORDER BY name", thing)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Drive
	for rows.Next() {
		var d Drive
		if err := rows.Scan(&d.ID, &d.Name, &d.Kind); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) saveDrive(thing string, d Drive) error {
	_, err := s.db.Exec("INSERT OR REPLACE INTO drive VALUES (?, ?, ?, ?)", thing, d.ID, d.Name, d.Kind)
	return err
}

func (s *Store) forgetDrive(thing, id string) error {
	_, err := s.db.Exec("DELETE FROM drive WHERE thing = ? AND id = ?", thing, id)
	return err
}

// knows tells if there is any history of a thing.
func (s *Store) knows(thing string) bool {
	var n int
	s.db.QueryRow("SELECT count(*) FROM (SELECT 1 FROM history WHERE step IN (0, 300, 3600) AND thing = ? LIMIT 1)", thing).Scan(&n)
	return n > 0
}

func (s *Store) size() int64 {
	var total int64
	for _, end := range []string{"", "-wal"} {
		if info, err := os.Stat(filepath.Join(s.dir, "history.db"+end)); err == nil {
			total += info.Size()
		}
	}
	return total
}

// Copies are full and safe to read while Porchlight works. The newest three stay.
func (s *Store) copy(now time.Time) error {
	dir := filepath.Join(s.dir, "copies")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "history-"+now.Format("2006-01-02")+".db")
	os.Remove(path + ".new")
	if _, err := s.db.Exec("VACUUM INTO ?", path+".new"); err != nil {
		return err
	}
	if err := os.Rename(path+".new", path); err != nil {
		return err
	}
	all := listCopies(s.dir)
	for len(all) > 3 {
		os.Remove(filepath.Join(dir, all[0]))
		all = all[1:]
	}
	return nil
}

// listCopies gives the names of the copies, oldest first.
func listCopies(dir string) []string {
	files, _ := os.ReadDir(filepath.Join(dir, "copies"))
	var out []string
	for _, f := range files {
		if strings.HasPrefix(f.Name(), "history-") && strings.HasSuffix(f.Name(), ".db") {
			out = append(out, f.Name())
		}
	}
	slices.Sort(out)
	return out
}
