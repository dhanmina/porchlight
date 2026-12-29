package store

import (
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/logs"
)

const packed = ".gz"

// CopyName is the copy of one day.
func CopyName(day time.Time) string { return "history-" + day.Format("2006-01-02") + ".db" + packed }

// DayOfCopy is the day in the name of a copy.
func DayOfCopy(name string) string {
	return strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(name, "history-"), packed), ".db")
}

// Copy makes a full one, packed, while Porchlight works. The newest three stay.
func (s *Store) Copy(now time.Time) error {
	dir := filepath.Join(s.Dir, copiesName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, CopyName(now))
	plain := strings.TrimSuffix(path, packed) + ".new"
	os.Remove(plain)
	defer os.Remove(plain)
	if err := s.CopyTo(plain, Whole); err != nil {
		return err
	}
	if err := packFile(plain, path); err != nil {
		return err
	}
	all := ListCopies(s.Dir)
	for ; len(all) > 3; all = all[1:] {
		os.Remove(filepath.Join(dir, all[0]))
	}
	// The ones of v1.19 were not packed.
	for _, name := range all {
		old := filepath.Join(dir, name)
		if strings.HasSuffix(name, packed) {
			continue
		}
		if exists(old + packed) { // a newer one of the same day
			os.Remove(old)
			continue
		}
		if err := packFile(old, old+packed); err != nil {
			logs.Warn("history", "could not pack an old copy", err)
			continue
		}
		os.Remove(old)
	}
	return nil
}

// ListCopies gives the names of the copies, oldest first.
func ListCopies(dir string) []string {
	files, _ := os.ReadDir(filepath.Join(dir, copiesName))
	var out []string
	for _, f := range files {
		if name := f.Name(); strings.HasPrefix(name, "history-") && (strings.HasSuffix(name, ".db") || strings.HasSuffix(name, ".db"+packed)) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func packFile(from, to string) error {
	return rewrite(from, to, func(in io.Reader, out io.Writer) error {
		zip := gzip.NewWriter(out)
		_, err := io.Copy(zip, in)
		return errors.Join(err, zip.Close())
	})
}

// takeCopy puts a copy in the place of a damaged history.
func takeCopy(from, to string) error {
	return rewrite(from, to, func(in io.Reader, out io.Writer) error {
		if strings.HasSuffix(from, packed) {
			zip, err := gzip.NewReader(in)
			if err != nil {
				return err
			}
			in = zip
		}
		_, err := io.Copy(out, in)
		return err
	})
}

// rewrite makes one file out of another. The new one gets its name when it is whole.
func rewrite(from, to string, how func(in io.Reader, out io.Writer) error) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	half := to + ".half"
	out, err := os.OpenFile(half, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(half)
	if err := errors.Join(how(in, out), out.Sync(), out.Close()); err != nil {
		return err
	}
	return os.Rename(half, to)
}
