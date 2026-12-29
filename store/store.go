// Package store remembers: the numbers, the problems and the drives.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
	_ "github.com/mattn/go-sqlite3"
)

type Store struct {
	DB    *sql.DB
	Dir   string
	Often int64 // seconds between two checks

	clock sync.Mutex // for these, and it comes before mu
	last  int64      // when the last check came
	ahead int64      // the time before the clock went back, or 0
	leap  int64      // the first moment after a long jump of the clock, or 0
	leapt int64      // and the last one before it

	mu     sync.Mutex
	new    []row           // not on the disk yet
	seen   map[string]Seen // the same, how long each server ran
	number map[string]any  // the short number of each thing
	blocks map[int]int64   // the newest finished block of each step
	swept  time.Time       // when old rows were removed

	first bool // the format of v1.19 and before, because there was no space for the new one
}

// row is one line of the history.
type row struct {
	thing                       string
	t                           int64
	ms, cpu, memory, disk, heat *float64
}

// Open opens the history. If the file is damaged it goes back to the newest good copy.
func Open(dir string) (s *Store, repaired string, err error) {
	path := filepath.Join(dir, historyName)
	if err := finishUpgrade(dir); err != nil {
		return nil, "", err
	}
	if s, err = openNewest(dir, path); err == nil {
		return s, "", nil
	}
	if IsFull(err) {
		return nil, "", err // the file is fine, only the disk is not
	}
	end, what := ".damaged-", "The history file was damaged"
	if errors.Is(err, ErrNewer) {
		end, what = ".newer-", "The history was from a newer Porchlight"
	}
	logs.Warn("history", what, err)
	stamp := time.Now().Format("2006-01-02-150405")
	for _, part := range []string{"", "-wal", "-shm"} {
		os.Rename(path+part, path+end+stamp+part)
	}
	copies := ListCopies(dir)
	slices.Reverse(copies)
	for _, name := range copies {
		if err := takeCopy(filepath.Join(dir, copiesName, name), path); err != nil {
			os.Remove(path)
			continue
		}
		if s, err = openNewest(dir, path); err == nil {
			return s, what + ". Porchlight went back to the copy from " + DayOfCopy(name) + ".", nil
		}
		os.Remove(path)
	}
	s, err = tryStore(dir, path)
	return s, what + " and there was no copy, so the history starts again.", err
}

const (
	historyName = "history.db"
	copiesName  = "copies"
)

// Synchronous is how careful SQLite writes. Tests do not wait for the disk.
var Synchronous = "NORMAL"

// Two numbers in the head of the file say whose it is, and how it is written.
const (
	ours       = 0x506f7263 // "Porc"
	formFirst  = 1          // long names and numbers in every row, up to v1.19
	formShort  = 2
	markFormat = "PRAGMA application_id = %d; PRAGMA user_version = %d"
)

var (
	// ErrBroken means that a history cannot be read.
	ErrBroken = errors.New("the history is damaged")
	// ErrNewer means that a newer Porchlight wrote it.
	ErrNewer = errors.New("the history is from a newer Porchlight")
)

func openFile(path, more string) (*sql.DB, error) {
	db, err := sql.Open("sqlite3", "file:"+path+"?_busy_timeout=5000&_synchronous="+Synchronous+more)
	if err == nil {
		db.SetMaxOpenConns(1)
	}
	return db, err
}

// formOf looks at whose file it is, and how it is written. An empty file gives 0.
func formOf(db *sql.DB) (form int, err error) {
	var app int
	var state, kind string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&state); err != nil || state != "ok" {
		return 0, errors.Join(ErrBroken, fmt.Errorf("%s %v", state, err))
	}
	if err := errors.Join(db.QueryRow("PRAGMA application_id").Scan(&app), db.QueryRow("PRAGMA user_version").Scan(&form)); err != nil {
		return 0, err
	}
	err = db.QueryRow("SELECT type FROM pragma_table_info('history') WHERE name = 'thing'").Scan(&kind)
	switch {
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return 0, err
	case app != 0 && app != ours:
		return 0, errors.Join(ErrBroken, errors.New("this file belongs to another program"))
	case form > formShort:
		return 0, ErrNewer
	case kind == "TEXT":
		return formFirst, nil
	case kind == "":
		return 0, nil
	}
	return formShort, nil
}

func tryStore(dir, path string) (*Store, error) {
	db, err := openFile(path, "&_journal_mode=WAL")
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, end := range []string{"", "-wal", "-shm"} {
			os.Chmod(path+end, 0o600)
		}
	}()
	form, err := formOf(db)
	if err == nil {
		text := tables
		switch form {
		case formFirst:
			text += namesOfFirst
		case formShort:
			text += namesOfShort
		default: // a new file
			form = formShort
			text += namesOfShort + fmt.Sprintf(markFormat, ours, form)
		}
		_, err = db.Exec(text)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{DB: db, Dir: dir, first: form == formFirst}, nil
}

// weeksOff is how long Porchlight may be off before we ask if the clock is wrong.
const weeksOff = 7 * 24 * 3600

// tick looks at the clock before a check is remembered. Some computers start in 1970, and
// some jump to a far year. That must not delete a history or stop a new one.
//
// It gives the time when Porchlight was off, when that just ended.
func (s *Store) Tick(now time.Time) (*Gap, error) {
	s.clock.Lock()
	defer s.clock.Unlock()
	t := now.Unix()
	if s.last == 0 {
		for _, moment := range []struct {
			into *int64
			to   int64
		}{{&s.last, t}, {&s.ahead, math.MaxInt64}} {
			var last sql.NullInt64
			if err := s.DB.QueryRow(newest, StepRaw, moment.to).Scan(&last); err != nil {
				return nil, err
			}
			*moment.into = last.Int64
		}
		if s.ahead <= t {
			s.ahead = 0
		}
	}
	defer func() { s.last = t }()
	if s.last == 0 {
		return nil, nil
	}
	if t < s.last-60 {
		if s.leap != 0 && t < s.leap {
			// The far year was wrong, so what we wrote there goes away.
			if err := s.flush(); err != nil {
				return nil, err
			}
			// The blocks of the moment before it were not finished either.
			if _, err := s.DB.Exec("DELETE FROM history WHERE t >= ? OR step > 0 AND t > ? - step", s.leap, s.leapt); err != nil {
				return nil, err
			}
		} else {
			s.ahead = s.last
		}
		s.leap = 0
		s.forgetBlocks()
		return nil, nil
	}
	if t-s.last <= max(90, 3*s.Often) {
		return nil, nil
	}
	// No check came for a while, so Porchlight itself was off.
	from := s.last
	if s.ahead != 0 && s.ahead < t {
		from = s.ahead // the clock was behind for a moment
		s.forgetBlocks()
	}
	s.ahead = 0
	if t-from > weeksOff {
		s.leap, s.leapt = t, from
	}
	_, err := s.DB.Exec("INSERT OR REPLACE INTO gap VALUES (?, ?, 0)", from, t)
	return &Gap{Start: from, End: t}, err
}

func (s *Store) forgetBlocks() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blocks = nil
}

// Add remembers one check. The rows wait in memory and go to the disk together every five
// minutes, or as soon as someone looks. One row at a time would write 500 MB a day.
func (s *Store) Add(now time.Time, results map[string]check.Result) error {
	if _, err := s.Tick(now); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, r := range results {
		if r.OK && r.Uptime > 0 {
			s.saw(id, Seen{r.Uptime, now.Unix()})
		}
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
	fresh := map[string]any{}
	for _, r := range s.new {
		n, ok := s.number[r.thing]
		if !ok {
			n, ok = fresh[r.thing]
		}
		if !ok {
			if n, err = s.numberOf(tx, r.thing); err != nil {
				return err
			}
			fresh[r.thing] = n
		}
		if _, err := put.Exec(n, r.t, s.small("ms", r.ms), s.small("cpu", r.cpu), s.small("memory", r.memory), s.small("disk", r.disk), s.small("heat", r.heat)); err != nil {
			return err
		}
	}
	for thing, one := range s.seen {
		if _, err := tx.Exec("INSERT OR REPLACE INTO seen VALUES (?, ?, ?)", thing, one.Up, one.At); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if s.number == nil {
		s.number = map[string]any{}
	}
	maps.Copy(s.number, fresh)
	s.new, s.seen = s.new[:0], nil
	return nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return errors.Join(s.write(), s.DB.Close())
}

// finished is the moment where the blocks of a step end. After it, only smaller steps know more.
func (s *Store) finished(step int) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if last := s.blocks[step]; last != 0 {
		return last + int64(step)
	}
	return 0
}

// The rows are sorted by step, thing and time. So a question about one moment of all things
// would read everything. names jumps from one thing to the next, and then SQLite finds the
// moment of each thing directly. With years of history this is many times faster.
const names = `WITH RECURSIVE names(thing) AS (
	SELECT min(thing) FROM history WHERE step = ?1
	UNION ALL
	SELECT (SELECT min(thing) FROM history WHERE step = ?1 AND thing > names.thing) FROM names WHERE names.thing IS NOT NULL
) `

const newest = names + "SELECT max((SELECT max(t) FROM history WHERE step = ?1 AND thing = names.thing AND t <= ?2)) FROM names"

// old removes the rows of one size that are older than a moment.
func old(step int) string {
	return strings.ReplaceAll(names, "?1", strconv.Itoa(step)) + "DELETE FROM history WHERE step = " + strconv.Itoa(step) +
		" AND thing IN (SELECT thing FROM names WHERE thing IS NOT NULL) AND t < ?"
}

// Squeeze turns finished blocks of small steps into one bigger step, then removes what is too old.
func (s *Store) Squeeze(now time.Time, keepDays int) error {
	s.clock.Lock()
	defer s.clock.Unlock()
	if err := s.flush(); err != nil {
		return err
	}
	if s.blocks == nil {
		blocks := map[int]int64{}
		for _, step := range []int{StepFive, StepHour, StepDay} {
			var last sql.NullInt64
			if err := s.DB.QueryRow(newest, step, now.Unix()).Scan(&last); err != nil {
				return err
			}
			blocks[step] = last.Int64
		}
		s.mu.Lock()
		s.blocks = blocks
		s.mu.Unlock()
	}
	for _, step := range []struct{ from, to int }{{StepRaw, StepFive}, {StepFive, StepHour}, {StepHour, StepDay}} {
		size := int64(step.to)
		start, end := s.blocks[step.to], now.Unix()/size*size
		if start != 0 {
			start += size
		}
		if start >= end {
			continue
		}
		_, err := s.DB.Exec(names+`INSERT OR REPLACE INTO history
			SELECT ?2, h.thing, h.t / ?2 * ?2, `+s.averages()+`
			FROM names CROSS JOIN history h ON h.step = ?1 AND h.thing = names.thing AND h.t >= ?3 AND h.t < ?4
			GROUP BY h.thing, h.t / ?2`,
			step.from, step.to, start, end)
		if err != nil {
			return err
		}
		s.mu.Lock()
		s.blocks[step.to] = end - size
		s.mu.Unlock()
	}
	// A few times a day is enough for old rows. After weeks of nothing, wait a day: maybe
	// only the clock is wrong, and then everything would look old.
	if since := now.Sub(s.swept); since >= 0 && since < 6*time.Hour || s.leap != 0 && now.Unix()-s.leap < 24*3600 {
		return nil
	}
	if s.last == 0 {
		return nil // no check came yet, so nobody looked at the clock
	}
	s.swept = now
	days := func(n int) int64 { return now.AddDate(0, 0, -n).Unix() }
	for _, q := range []struct {
		query string
		days  int
	}{
		{old(StepRaw), 1},
		{old(StepFive), 9},
		{old(StepHour), hourDays},
		{old(StepDay), keepDays},
		{"DELETE FROM outage WHERE end IS NOT NULL AND end < ?", keepDays},
		{"DELETE FROM note WHERE t < ?", keepDays},
		{"DELETE FROM gap WHERE end < ? AND start NOT IN (SELECT start FROM away)", 31},
		{"DELETE FROM gap WHERE end < ?", keepDays},
	} {
		if q.days == 0 {
			continue // keep it forever
		}
		if _, err := s.DB.Exec(q.query, days(q.days)); err != nil {
			return err
		}
	}
	_, err := s.DB.Exec("DELETE FROM away WHERE start NOT IN (SELECT start FROM gap)")
	return err
}

// How much of the history a copy has.
const (
	Whole    = iota
	OnlyHour // only hours and days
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
		step = math.MaxInt32
	}
	var app, form int
	if err := errors.Join(line.QueryRowContext(ctx, "PRAGMA main.application_id").Scan(&app), line.QueryRowContext(ctx, "PRAGMA main.user_version").Scan(&form)); err != nil {
		return err
	}
	do := []string{fmt.Sprintf("PRAGMA small.application_id = %d", app), fmt.Sprintf("PRAGMA small.user_version = %d", form), "BEGIN"}
	for name, text := range makes {
		do = append(do, strings.Replace(text, "CREATE TABLE ", "CREATE TABLE small.", 1), "INSERT INTO small."+name+" SELECT * FROM main."+name)
		switch {
		case name == "history":
			do[len(do)-1] += fmt.Sprintf(" WHERE step >= %d", step)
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

// Settle checks the history of a backup, and ends what was wrong at that moment. Nobody
// watched after it, so nobody can say how long it really took.
func Settle(dir string, at time.Time) (err error) {
	s, err := tryStore(dir, filepath.Join(dir, "history.db"))
	if errors.Is(err, ErrNewer) {
		return err
	}
	if err != nil {
		return errors.Join(ErrBroken, err)
	}
	defer func() { err = errors.Join(err, s.DB.Close()) }()
	if _, err := s.DB.Exec("UPDATE outage SET end = max(start, ?) WHERE end IS NULL", at.Unix()); err != nil {
		return err
	}
	// Maybe it goes to another server, so nobody can compare how long that one runs.
	if _, err := s.DB.Exec("DELETE FROM seen"); err != nil {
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

// IsFull tells if saving failed because the disk has no space left.
func IsFull(err error) bool {
	return err != nil && (errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) || strings.Contains(err.Error(), "disk is full"))
}
