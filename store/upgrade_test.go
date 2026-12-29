package store

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
)

const firstTables = `
CREATE TABLE history (step INTEGER, thing TEXT, t INTEGER, ms REAL, cpu REAL, memory REAL, disk REAL, heat REAL, PRIMARY KEY (step, thing, t)) WITHOUT ROWID;
CREATE TABLE outage (id INTEGER PRIMARY KEY, thing TEXT, start INTEGER, end INTEGER);
CREATE TABLE note (t INTEGER, thing TEXT, text TEXT);
CREATE TABLE past (thing TEXT PRIMARY KEY);
CREATE TABLE drive (thing TEXT, id TEXT, name TEXT, kind TEXT, PRIMARY KEY (thing, id));
CREATE TABLE health (thing TEXT, id TEXT, data TEXT, PRIMARY KEY (thing, id));
CREATE TABLE gap (start INTEGER PRIMARY KEY, end INTEGER, filled INTEGER);
CREATE TABLE problem (id INTEGER PRIMARY KEY, open INTEGER, data TEXT);`

var firstThings = []string{"media", "site", "nas:d1"}

// firstHistory writes what v1.19 left behind: a year of three things.
func firstHistory(t *testing.T, dir string, now time.Time) {
	t.Helper()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(dir, historyName)+"?_journal_mode=WAL&_synchronous=OFF")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	tx, _ := db.Begin()
	if _, err := tx.Exec(firstTables); err != nil {
		t.Fatal(err)
	}
	for n, thing := range firstThings {
		for _, s := range []struct {
			step int
			long time.Duration
		}{{StepRaw, 48 * time.Hour}, {StepFive, 9 * 24 * time.Hour}, {StepHour, 365 * 24 * time.Hour}} {
			every := int64(max(s.step, 60))
			for at := (now.Unix() - int64(s.long.Seconds())) / every * every; at < now.Unix(); at += every {
				v := 40 + 9*math.Sin(float64(at)/9000+float64(n))
				var ms, heat any
				if thing == "site" {
					ms = v * 3.33333
				} else {
					heat = v
				}
				if _, err := tx.Exec("INSERT INTO history VALUES (?, ?, ?, ?, ?, NULL, ?, ?)", s.step, thing, at, ms, v/7, v/3, heat); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for i := range 40 {
		tx.Exec("INSERT INTO outage (thing, start, end) VALUES ('site', ?, ?)", now.Unix()-int64(i+1)*86400*8, now.Unix()-int64(i+1)*86400*8+600)
	}
	tx.Exec("INSERT INTO note VALUES (?, 'media', 'Restarted')", now.Unix()-5000)
	tx.Exec("INSERT INTO gap VALUES (?, ?, 1)", now.Unix()-9000, now.Unix()-8000)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func linesOf(t *testing.T, s *Store, now time.Time) map[string][]*float64 {
	t.Helper()
	out := map[string][]*float64{}
	for _, thing := range firstThings {
		for _, name := range []string{"hour", "day", "week", "month"} {
			lines, err := s.Lines(thing, []string{"time", "cpu", "disk", "heat"}, Spans[name], now)
			if err != nil {
				t.Fatal(err)
			}
			for what, line := range lines {
				out[thing+" "+name+" "+what] = line
			}
		}
	}
	return out
}

func sameLines(t *testing.T, before, after map[string][]*float64) {
	t.Helper()
	some := 0
	for key, line := range before {
		for i := range line {
			a, b := line[i], after[key][i]
			if (a == nil) != (b == nil) || a != nil && math.Abs(*a-*b) > 0.06 {
				t.Fatalf("%s: step %d is not the same: %v %v", key, i, a, b)
			}
			if a != nil {
				some++
			}
		}
	}
	if some < 1000 {
		t.Fatal("there is almost nothing to compare:", some)
	}
}

func count(t *testing.T, s *Store, query string) (n int) {
	t.Helper()
	if err := s.DB.QueryRow(query).Scan(&n); err != nil {
		t.Fatal(query, err)
	}
	return n
}

func mustOpen(t *testing.T, dir, want string) *Store {
	t.Helper()
	s, repaired, err := Open(dir)
	if err != nil || !strings.Contains(repaired, want) || want == "" && repaired != "" {
		t.Fatalf("%v %q", err, repaired)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestUpgrade(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	firstHistory(t, dir, now)
	before := sizeOf(filepath.Join(dir, historyName))

	// Without space everything goes on in the old way, with the same graphs.
	hasRoom = func(string) bool { return false }
	s := mustOpen(t, dir, "")
	hasRoom = roomFor
	if !s.IsFirst() {
		t.Fatal("where did it find the space?")
	}
	old := linesOf(t, s, now)
	v := 12.345
	if err := s.Add(now, map[string]check.Result{"new": {OK: true, MS: &v}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Squeeze(now, 365); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, "SELECT count(*) FROM history WHERE thing = 'new' AND ms = 12.345"); n != 1 {
		t.Fatal("the old way does not remember", n)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s = mustOpen(t, dir, "")
	if s.IsFirst() {
		t.Fatal("it is still the old one")
	}
	sameLines(t, old, linesOf(t, s, now))
	if n := count(t, s, "SELECT count(*) FROM outage"); n != 40 {
		t.Fatal("outages:", n)
	}
	if n := count(t, s, "SELECT count(*) FROM history WHERE step = 86400"); n < 3*360 {
		t.Fatal("days:", n)
	}
	if count(t, s, "PRAGMA application_id") != ours || count(t, s, "PRAGMA user_version") != formShort {
		t.Fatal("the file has no marks")
	}
	if after := s.Size(); after > before/3 {
		t.Fatalf("%d bytes before, %d after", before, after)
	}
	if s.WholeSize() < before {
		t.Fatal("the old file is not counted")
	}
	// The old one stays for a week, and v1.19 can read it.
	s.DropFirst(now.Add(6*24*time.Hour), false)
	first := filepath.Join(dir, firstName)
	if err := IsWhole(first); err != nil {
		t.Fatal(err)
	}
	s.DropFirst(now.Add(8*24*time.Hour), false)
	if exists(first) {
		t.Fatal("the old one stays forever")
	}
	// Copies are packed, and they still work when the history breaks.
	if err := s.Copy(now); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, historyName), []byte("garbage, garbage, garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	s = mustOpen(t, dir, "went back to the copy from "+now.Format("2006-01-02")+".")
	sameLines(t, old, linesOf(t, s, now))
}

// A power cut can come at any moment while the file changes.
func TestUpgradeAfterAPowerCut(t *testing.T) {
	now := time.Now()
	good := t.TempDir()
	firstHistory(t, good, now)
	done := t.TempDir()
	os.CopyFS(filepath.Join(done, "x"), os.DirFS(good))
	mustOpen(t, filepath.Join(done, "x"), "").Close()
	read := func(dir, name string) []byte {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	old, small := read(good, historyName), read(filepath.Join(done, "x"), historyName)
	for name, files := range map[string]map[string][]byte{
		"half of the new one":                    {historyName: old, nextName: small[:len(small)/2]},
		"the new one is ready":                   {historyName: old, nextName: small},
		"between the two names":                  {firstName: old, nextName: small},
		"between the two names, and the new bad": {firstName: old, nextName: small[:len(small)/2]},
		"after both":                             {firstName: old, historyName: small},
	} {
		dir := t.TempDir()
		for file, data := range files {
			if err := os.WriteFile(filepath.Join(dir, file), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		s := mustOpen(t, dir, "")
		if s.IsFirst() || count(t, s, "SELECT count(*) FROM outage") != 40 || count(t, s, "SELECT count(*) FROM history WHERE step = 3600") < 3*34*24 {
			t.Fatal(name, "lost something")
		}
		if exists(filepath.Join(dir, nextName)) {
			t.Fatal(name, "leaves a file behind")
		}
	}
}

func TestStrangeFiles(t *testing.T) {
	for _, one := range []struct{ do, want string }{
		{fmt.Sprintf("CREATE TABLE history (thing INTEGER); PRAGMA application_id = %d; PRAGMA user_version = 3", ours), "from a newer Porchlight"},
		{"CREATE TABLE x (y); PRAGMA application_id = 77", "was damaged"},
	} {
		dir := t.TempDir()
		db, _ := sql.Open("sqlite3", filepath.Join(dir, historyName))
		if _, err := db.Exec(one.do); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if err := Settle(dir, time.Now()); err == nil || strings.Contains(one.want, "newer") != errors.Is(err, ErrNewer) {
			t.Fatal(err)
		}
		mustOpen(t, dir, one.want)
		if kept, _ := filepath.Glob(filepath.Join(dir, historyName+".*-*")); len(kept) == 0 {
			t.Fatal("the strange file is gone")
		}
	}
}
