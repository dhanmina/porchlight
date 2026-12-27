// Package store remembers: the numbers, the problems and the drives.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
	_ "github.com/mattn/go-sqlite3"
)

type Store struct {
	DB    *sql.DB
	Dir   string
	last  int64 // when the last check came
	Often int64 // seconds between two checks

	mu     sync.Mutex
	new    []row         // not on the disk yet
	blocks map[int]int64 // the newest finished block of each step
	swept  time.Time     // when old rows were removed
}

// row is one line of the history.
type row struct {
	thing                       string
	t                           int64
	ms, cpu, memory, disk, heat *float64
}

// Open opens the history. If the file is damaged it goes back to the newest good copy.
func Open(dir string) (s *Store, repaired string, err error) {
	path := filepath.Join(dir, "history.db")
	if s, err = tryStore(dir, path); err == nil {
		return s, "", nil
	}
	log.Println("history is damaged:", err)
	stamp := time.Now().Format("2006-01-02-150405")
	for _, end := range []string{"", "-wal", "-shm"} {
		os.Rename(path+end, path+".damaged-"+stamp+end)
	}
	copies := ListCopies(dir)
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
	defer func() {
		for _, end := range []string{"", "-wal", "-shm"} {
			os.Chmod(path+end, 0o600)
		}
	}()
	var state string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&state); err != nil || state != "ok" {
		db.Close()
		return nil, fmt.Errorf("%s %v", state, err)
	}
	if _, err := db.Exec(tables); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{DB: db, Dir: dir}, nil
}

// Add remembers one check. The rows wait in memory and go to the disk together every five
// minutes, or as soon as someone looks. One row at a time would write 500 MB a day.
func (s *Store) Add(now time.Time, results map[string]check.Result) error {
	if s.last == 0 {
		var last sql.NullInt64
		if err := s.DB.QueryRow("SELECT max(t) FROM history WHERE step = 0").Scan(&last); err != nil {
			return err
		}
		s.last = last.Int64
	}
	// No check came for a while, so Porchlight itself was off.
	if s.last != 0 && now.Unix()-s.last > max(90, 3*s.Often) {
		if _, err := s.DB.Exec("INSERT OR REPLACE INTO gap VALUES (?, ?, 0)", s.last, now.Unix()); err != nil {
			return err
		}
	}
	s.last = now.Unix()
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, r := range results {
		if r.Unknown || r.Bare {
			continue
		}
		s.new = append(s.new, row{id, now.Unix(), r.MS, r.CPU, r.Memory, r.Disk, r.Heat})
		for _, d := range r.Drives {
			if !d.Gone {
				s.new = append(s.new, row{thing: model.DriveKey(id, d.ID), t: now.Unix(), disk: d.Disk, heat: d.Heat})
			}
		}
	}
	if len(s.new) > 0 && now.Unix()-s.new[0].t > 2*StepFive {
		err := s.write()
		if err != nil {
			s.new = s.new[max(0, len(s.new)-maxWaiting):]
		}
		return err
	}
	return nil
}

// flush writes the waiting rows to the disk. Everything that reads the history calls it first.
// A full disk must not hide what is already there, so then the rows only wait longer.
func (s *Store) flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.write()
	if IsFull(err) {
		s.new = s.new[max(0, len(s.new)-maxWaiting):]
		return nil
	}
	return err
}

const maxWaiting = 50_000

func (s *Store) write() error {
	if len(s.new) == 0 {
		return nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	put, err := tx.Prepare("INSERT OR REPLACE INTO history VALUES (0, ?, ?, ?, ?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer put.Close()
	for _, r := range s.new {
		if _, err := put.Exec(r.thing, r.t, r.ms, r.cpu, r.memory, r.disk, r.heat); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.new = s.new[:0]
	return nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return errors.Join(s.write(), s.DB.Close())
}

// Squeeze turns finished blocks of small steps into one bigger step, then removes what is too old.
func (s *Store) Squeeze(now time.Time, keepDays int) error {
	if err := s.flush(); err != nil {
		return err
	}
	if s.blocks == nil {
		blocks := map[int]int64{}
		for _, step := range []int{StepFive, StepHour} {
			var last sql.NullInt64
			if err := s.DB.QueryRow("SELECT max(t) FROM history WHERE step = ?", step).Scan(&last); err != nil {
				return err
			}
			blocks[step] = last.Int64
		}
		s.blocks = blocks
	}
	for _, step := range []struct{ from, to int }{{StepRaw, StepFive}, {StepFive, StepHour}} {
		size := int64(step.to)
		start, end := s.blocks[step.to], now.Unix()/size*size
		if start != 0 {
			start += size
		}
		if start >= end {
			continue
		}
		_, err := s.DB.Exec(`INSERT OR REPLACE INTO history
			SELECT ?, thing, t / ? * ?, avg(ms), avg(cpu), avg(memory), avg(disk), avg(heat)
			FROM history WHERE step = ? AND t >= ? AND t < ? GROUP BY thing, t / ?`,
			step.to, step.to, step.to, step.from, start, end, step.to)
		if err != nil {
			return err
		}
		s.blocks[step.to] = end - size
	}
	// Looking for old rows reads everything, so a few times a day is enough.
	if now.Sub(s.swept) < 6*time.Hour {
		return nil
	}
	s.swept = now
	days := func(n int) int64 { return now.AddDate(0, 0, -n).Unix() }
	for _, q := range []struct {
		query string
		days  int
	}{
		{"DELETE FROM history WHERE step = 0 AND t < ?", 2},
		{"DELETE FROM history WHERE step = 300 AND t < ?", 9},
		{"DELETE FROM history WHERE step = 3600 AND t < ?", keepDays},
		{"DELETE FROM outage WHERE end IS NOT NULL AND end < ?", keepDays},
		{"DELETE FROM note WHERE t < ?", keepDays},
		{"DELETE FROM gap WHERE end < ?", 31},
	} {
		if q.days == 0 {
			continue // keep it forever
		}
		if _, err := s.DB.Exec(q.query, days(q.days)); err != nil {
			return err
		}
	}
	return nil
}

// Copies are full and safe to read while Porchlight works. The newest three stay.
func (s *Store) Copy(now time.Time) error {
	dir := filepath.Join(s.Dir, "copies")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "history-"+now.Format("2006-01-02")+".db")
	os.Remove(path + ".new")
	if err := s.CopyTo(path+".new", Whole); err != nil {
		return err
	}
	if err := os.Rename(path+".new", path); err != nil {
		return err
	}
	all := ListCopies(s.Dir)
	for len(all) > 3 {
		os.Remove(filepath.Join(dir, all[0]))
		all = all[1:]
	}
	return nil
}

// How much of the history a copy has.
const (
	Whole    = iota
	OnlyHour // without the small steps of the last days
	NoGraphs // only what happened, without any numbers
)

// CopyTo writes the history to a new file.
func (s *Store) CopyTo(path string, less int) error {
	if err := s.flush(); err != nil {
		return err
	}
	if less == Whole {
		_, err := s.DB.Exec("VACUUM INTO ?", path)
		return err
	}
	// All of it on one connection, because the other file belongs to that.
	ctx := context.Background()
	line, err := s.DB.Conn(ctx)
	if err != nil {
		return err
	}
	defer line.Close()
	if _, err := line.ExecContext(ctx, "ATTACH ? AS small", path); err != nil {
		return err
	}
	defer line.ExecContext(ctx, "DETACH small")
	rows, err := line.QueryContext(ctx, "SELECT name, sql FROM main.sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'")
	if err != nil {
		return err
	}
	defer rows.Close()
	makes := map[string]string{}
	for rows.Next() {
		var name, text string
		if err := rows.Scan(&name, &text); err != nil {
			return err
		}
		makes[name] = text
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	step := StepHour
	if less == NoGraphs {
		step = -1
	}
	do := []string{"BEGIN"}
	for name, text := range makes {
		do = append(do, strings.Replace(text, "CREATE TABLE ", "CREATE TABLE small.", 1), "INSERT INTO small."+name+" SELECT * FROM main."+name)
		switch {
		case name == "history":
			do[len(do)-1] += fmt.Sprintf(" WHERE step = %d", step)
		case name == "past" && less == NoGraphs:
			do[len(do)-1] += " WHERE 0" // so Proxmox gives its old numbers again
		}
	}
	for _, one := range append(do, "COMMIT") {
		if _, err := line.ExecContext(ctx, one); err != nil {
			line.ExecContext(ctx, "ROLLBACK")
			return err
		}
	}
	return nil
}

// IsWhole reads a history file and tells if it is not damaged.
func IsWhole(path string) error {
	db, err := sql.Open("sqlite3", "file:"+path+"?mode=ro&immutable=1")
	if err != nil {
		return err
	}
	defer db.Close()
	var state string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&state); err != nil {
		return err
	}
	if state != "ok" {
		return ErrBroken
	}
	return nil
}

// ErrBroken means that a history cannot be read.
var ErrBroken = errors.New("the history is damaged")

// Settle checks the history of a backup, and ends what was wrong at that moment. Nobody
// watched after it, so nobody can say how long it really took.
func Settle(dir string, at time.Time) (err error) {
	s, err := tryStore(dir, filepath.Join(dir, "history.db"))
	if err != nil {
		return errors.Join(ErrBroken, err)
	}
	defer func() { err = errors.Join(err, s.DB.Close()) }()
	if _, err := s.DB.Exec("UPDATE outage SET end = max(start, ?) WHERE end IS NULL", at.Unix()); err != nil {
		return err
	}
	open, err := s.OpenProblems()
	if err != nil {
		return err
	}
	for _, p := range open {
		if p.End == 0 {
			p.End = max(p.Start, at.Unix())
		}
		p.Told = true // its message is old, so it stays as it is
		if err := s.SaveProblem(p); err != nil {
			return err
		}
	}
	return nil
}

// ListCopies gives the names of the copies, oldest first.
func ListCopies(dir string) []string {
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

// IsFull tells if saving failed because the disk has no space left.
func IsFull(err error) bool {
	return err != nil && (errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) || strings.Contains(err.Error(), "disk is full"))
}
