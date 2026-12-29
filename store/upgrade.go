package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/dhanmina/porchlight/logs"
)

// The history of v1.19 and before becomes a small one at the first start. The new file is
// written and compared beside the old one. Only then they change places, so a power cut at any
// moment leaves one of them whole.

const (
	firstName = "history-v1.db" // the old one, to go back by hand
	nextName  = "history.db.new"
	firstDays = 7 // so long the old one stays
)

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func removeAll(path string) {
	for _, end := range []string{"", "-wal", "-shm", "-journal"} {
		os.Remove(path + end)
	}
}

// finishUpgrade goes on after a power cut.
func finishUpgrade(dir string) error {
	path, first, next := filepath.Join(dir, historyName), filepath.Join(dir, firstName), filepath.Join(dir, nextName)
	if !exists(next) {
		return nil
	}
	if !exists(path) && exists(first) { // it stopped between the two new names
		db, err := openFile(next, "&mode=ro")
		if err != nil {
			return err
		}
		form, err := formOf(db)
		db.Close()
		if err == nil && form == formShort {
			return os.Rename(next, path)
		}
		if err := os.Rename(first, path); err != nil {
			return err
		}
	}
	removeAll(next)
	return nil
}

// openNewest opens a history, and makes it small first when it is an old one.
func openNewest(dir, path string) (*Store, error) {
	if !exists(path) {
		return tryStore(dir, path)
	}
	db, err := openFile(path, "")
	if err != nil {
		return nil, err
	}
	form, err := formOf(db)
	if err != nil || form != formFirst {
		db.Close()
		if err != nil {
			return nil, err
		}
		return tryStore(dir, path)
	}
	_, err = db.Exec("PRAGMA wal_checkpoint(TRUNCATE); PRAGMA journal_mode = DELETE")
	if err := errors.Join(err, db.Close()); err != nil {
		return nil, err
	}
	begin := time.Now()
	err = upgrade(dir, path)
	if err != nil {
		// The old way still works, so nobody loses anything. The next start tries again.
		logs.Warn("history", "could not make the history smaller, so it stays as it was", err)
		removeAll(filepath.Join(dir, nextName))
	} else {
		logs.Info("history", fmt.Sprintf("the history is small now, after %.1f seconds", time.Since(begin).Seconds()))
	}
	return tryStore(dir, path)
}

var errNoRoom = errors.New("there is not enough space on the disk")

// roomFor looks if a second history fits. The new one is about a fifth of the old one.
func roomFor(path string) bool {
	var disk syscall.Statfs_t
	if syscall.Statfs(filepath.Dir(path), &disk) != nil {
		return true
	}
	return int64(disk.Bavail)*int64(disk.Bsize) > sizeOf(path)/2+20<<20
}

var hasRoom = roomFor // a test has less

func upgrade(dir, path string) error {
	if !hasRoom(path) {
		return errNoRoom
	}
	next := filepath.Join(dir, nextName)
	removeAll(next)
	// Nothing in this file counts before it is finished, so SQLite does not need to be careful.
	db, err := sql.Open("sqlite3", "file:"+next+"?_journal_mode=OFF&_synchronous=OFF")
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	err = fillShort(db, path)
	if err := errors.Join(err, db.Close()); err != nil {
		return err
	}
	if err := errors.Join(os.Chmod(next, 0o600), syncFile(next)); err != nil {
		return err
	}
	now, first := time.Now(), filepath.Join(dir, firstName)
	os.Chtimes(path, now, now) // its days count from now
	if err := os.Rename(path, first); err != nil {
		return err
	}
	removeAll(path) // what belongs to the old file must not mix with the new one
	if err := os.Rename(next, path); err != nil {
		return errors.Join(err, os.Rename(first, path))
	}
	return syncFile(dir)
}

func syncFile(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}

// kept are the tables that are the same in both.
var kept = []string{"outage", "note", "past", "drive", "health", "gap", "problem"}

func fillShort(db *sql.DB, path string) error {
	if _, err := db.Exec(tables + namesOfShort); err != nil {
		return err
	}
	if _, err := db.Exec("ATTACH ? AS first", "file:"+path+"?mode=ro"); err != nil {
		return err
	}
	pick := "CAST(round(ms * 10) AS INTEGER), CAST(round(cpu * 10) AS INTEGER), CAST(round(memory * 10) AS INTEGER), CAST(round(disk * 100) AS INTEGER), CAST(round(heat * 10) AS INTEGER)"
	var last sql.NullInt64
	if err := db.QueryRow("SELECT max(t) FROM first.history WHERE step = 0").Scan(&last); err != nil {
		return err
	}
	// When the clock is wrong now, the newest check knows better what is old.
	now := time.Now().Unix()
	if last.Valid && last.Int64 < now {
		now = last.Int64
	}
	do := []string{
		"INSERT INTO name (thing) SELECT DISTINCT thing FROM first.history ORDER BY thing",
		// SQLite is fastest when the rows come in the order of the new table.
		fmt.Sprintf("INSERT INTO history SELECT step, n.id, t, %s FROM name n CROSS JOIN first.history h ON h.step = 0 AND h.thing = n.thing AND h.t >= %d", pick, now-86400),
		fmt.Sprintf("INSERT INTO history SELECT step, n.id, t, %s FROM name n CROSS JOIN first.history h ON h.step = 300 AND h.thing = n.thing", pick),
		fmt.Sprintf("INSERT INTO history SELECT step, n.id, t, %s FROM name n CROSS JOIN first.history h ON h.step = 3600 AND h.thing = n.thing AND h.t >= %d", pick, now-hourDays*86400),
		fmt.Sprintf("INSERT INTO history SELECT step, n.id, t, %s FROM name n CROSS JOIN first.history h ON h.step = 86400 AND h.thing = n.thing", pick),
		// Only whole days, because Squeeze goes on after the last one.
		fmt.Sprintf(`INSERT OR IGNORE INTO history SELECT 86400, thing, day, %s FROM (SELECT n.id AS thing, h.t / 86400 * 86400 AS day, avg(ms) AS ms, avg(cpu) AS cpu, avg(memory) AS memory, avg(disk) AS disk, avg(heat) AS heat
			FROM name n CROSS JOIN first.history h ON h.step = 3600 AND h.thing = n.thing AND h.t < %d GROUP BY 1, 2) WHERE true`, pick, now/86400*86400),
	}
	for _, name := range kept {
		var there int
		if err := db.QueryRow("SELECT count(*) FROM first.sqlite_master WHERE type = 'table' AND name = ?", name).Scan(&there); err != nil {
			return err
		}
		if there > 0 {
			do = append(do, "INSERT INTO main."+name+" SELECT * FROM first."+name)
		}
	}
	for _, one := range do {
		if _, err := db.Exec(one); err != nil {
			return err
		}
	}
	if err := compare(db, now); err != nil {
		return err
	}
	// The mark comes last. Without it, the file is not finished.
	_, err := db.Exec("DETACH first; " + fmt.Sprintf(markFormat, ours, formShort))
	return err
}

// compare looks if everything arrived: each number of the last month, and everything that happened.
func compare(db *sql.DB, now int64) error {
	var wrong int64
	differs := ""
	for _, name := range []string{"ms", "cpu", "memory", "disk", "heat"} {
		differs += fmt.Sprintf(" OR (h.%[1]s IS NULL) != (o.%[1]s IS NULL) OR abs(h.%[1]s / %.1[2]f - o.%[1]s) > %[3]g", name, parts[name], 0.51/parts[name])
	}
	err := db.QueryRow(fmt.Sprintf(`SELECT count(*) FROM name n CROSS JOIN (SELECT 0 AS step, %d AS least UNION ALL SELECT 300, 0 UNION ALL SELECT 3600, %d) s
		CROSS JOIN first.history o ON o.step = s.step AND o.thing = n.thing AND o.t >= s.least
		LEFT JOIN history h ON h.step = o.step AND h.thing = n.id AND h.t = o.t WHERE h.t IS NULL%s`, now-86400, now-hourDays*86400, differs)).Scan(&wrong)
	if err != nil {
		return err
	}
	if wrong > 0 {
		return fmt.Errorf("%d numbers did not arrive", wrong)
	}
	for _, name := range kept {
		var before, after int64
		if db.QueryRow("SELECT count(*) FROM first."+name).Scan(&before) != nil {
			continue // a very old version did not have it
		}
		if err := db.QueryRow("SELECT count(*) FROM main." + name).Scan(&after); err != nil {
			return err
		}
		if before != after {
			return fmt.Errorf("%s: %d rows before and %d after", name, before, after)
		}
	}
	return nil
}

// IsFirst tells if this is still the old format, because there was no space for another one.
func (s *Store) IsFirst() bool { return s.first }

// DropFirst removes the old history after some good days, and at once when the disk is full.
func (s *Store) DropFirst(now time.Time, full bool) {
	path := filepath.Join(s.Dir, firstName)
	info, err := os.Stat(path)
	if err != nil || !full && now.Sub(info.ModTime()) < firstDays*24*time.Hour {
		return
	}
	if err := os.Remove(path); err != nil {
		logs.Warn("history", "could not remove the old history", err)
	}
}
