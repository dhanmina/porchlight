package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Files are the only names that a backup may have. The history comes last, because it is big.
var Files = []string{"settings.json", "secrets.json", "history.db"}

// Folder is where a restored backup waits until Porchlight starts again, inside its data.
const Folder = "restored"

// BeforeFolder is where the things wait that a restore replaced, so it can be undone.
const BeforeFolder = "before"

// Unfinished is how the folders begin where a backup is made.
const Unfinished = ".backup-"

const (
	aboutName  = "about.json"
	readyName  = "ready"
	keptName   = "kept.json"
	beforeName = "before.json"
	mostBytes  = 8 << 30
)

// About says where a backup comes from.
type About struct {
	Version string `json:"version"`
	At      int64  `json:"at"`
}

// Write puts the files into the lock that Lock or LockWith gave, and closes it.
func Write(lock io.WriteCloser, about About, files map[string]string) error {
	zip := gzip.NewWriter(lock)
	pack := tar.NewWriter(zip)
	first, err := json.Marshal(about)
	if err != nil {
		return err
	}
	if err := pack.WriteHeader(&tar.Header{Name: aboutName, Mode: 0o600, Size: int64(len(first)), ModTime: time.Unix(about.At, 0)}); err != nil {
		return err
	}
	if _, err := pack.Write(first); err != nil {
		return err
	}
	for _, name := range Files {
		if err := add(pack, name, files[name], about.At); err != nil {
			return err
		}
	}
	return errors.Join(pack.Close(), zip.Close(), lock.Close())
}

func add(pack *tar.Writer, name, path string, at int64) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if err := pack.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: info.Size(), ModTime: time.Unix(at, 0)}); err != nil {
		return err
	}
	_, err = io.Copy(pack, file)
	return err
}

// Unpack puts what Open gives into a folder. Nothing in it counts before Ready.
func Unpack(open io.Reader, dir string) (about About, err error) {
	zip, err := gzip.NewReader(open)
	if err != nil {
		return about, ErrHalf
	}
	pack := tar.NewReader(io.LimitReader(zip, mostBytes))
	left := append([]string{aboutName}, Files...)
	for {
		head, err := pack.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return about, half(err)
		}
		i := slices.Index(left, head.Name)
		if i < 0 {
			return about, ErrHalf
		}
		left = slices.Delete(left, i, i+1)
		if head.Name == aboutName {
			if err := json.NewDecoder(io.LimitReader(pack, 1<<16)).Decode(&about); err != nil {
				return about, half(err)
			}
			continue
		}
		file, err := os.OpenFile(filepath.Join(dir, head.Name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return about, err
		}
		_, err = io.Copy(file, pack)
		if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
			return about, half(err)
		}
	}
	// The end of the file counts too, so read what is left of it.
	if _, err := io.Copy(io.Discard, io.LimitReader(zip, 1<<20)); err != nil {
		return about, half(err)
	}
	if _, err := io.Copy(io.Discard, io.LimitReader(open, 1<<20)); err != nil {
		return about, half(err)
	}
	if len(left) > 0 {
		return about, ErrHalf
	}
	return about, nil
}

// Verify reads a whole backup and compares it with the files it was made from. It needs no
// space, so a backup is never sent before somebody read it to the end.
func Verify(open io.Reader, files map[string]string) error {
	zip, err := gzip.NewReader(open)
	if err != nil {
		return ErrHalf
	}
	pack := tar.NewReader(zip)
	seen := 0
	for {
		head, err := pack.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return half(err)
		}
		if head.Name == aboutName {
			continue
		}
		got := sha256.New()
		if _, err := io.Copy(got, pack); err != nil {
			return half(err)
		}
		file, err := os.Open(files[head.Name])
		if err != nil {
			return err
		}
		want := sha256.New()
		_, err = io.Copy(want, file)
		file.Close()
		if err != nil {
			return err
		}
		if !bytes.Equal(got.Sum(nil), want.Sum(nil)) {
			return ErrHalf
		}
		seen++
	}
	if _, err := io.Copy(io.Discard, zip); err != nil {
		return half(err)
	}
	if _, err := io.Copy(io.Discard, open); err != nil {
		return half(err)
	}
	if seen != len(Files) {
		return ErrHalf
	}
	return nil
}

// half keeps the errors of the disk, like a full one. Everything else is a damaged file.
func half(err error) error {
	if disk := new(os.PathError); errors.As(err, &disk) {
		return err
	}
	return ErrHalf
}

// Kept says what waits in BeforeFolder.
type Kept struct {
	At     int64 `json:"at"`               // when it was replaced
	Undone bool  `json:"undone,omitempty"` // the owner went back, so this is what the backup had
}

// Ready says that everything in the folder is right. The next start takes it. What is here
// now waits in BeforeFolder, or goes away when kept is nil.
func Ready(data string, kept *Kept) error {
	// Only the last one can be undone.
	if err := os.RemoveAll(filepath.Join(data, BeforeFolder)); err != nil {
		return err
	}
	return ready(filepath.Join(data, Folder), kept)
}

func ready(dir string, kept *Kept) error {
	if kept != nil {
		text, err := json.Marshal(kept)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, keptName), text, 0o600); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dir, readyName), nil, 0o600)
}

// Undo makes the next start take what waits in BeforeFolder. It is ready before it moves, so
// a power cut finds it in one of the two places, and always whole.
func Undo(data string, kept Kept) error {
	from, to := filepath.Join(data, BeforeFolder), filepath.Join(data, Folder)
	if err := errors.Join(ready(from, &kept), os.RemoveAll(to)); err != nil {
		return err
	}
	return os.Rename(from, to)
}

// Before tells what waits in BeforeFolder, or nil.
func Before(data string) *Kept {
	text, err := os.ReadFile(filepath.Join(data, BeforeFolder, beforeName))
	kept := &Kept{}
	if err != nil || json.Unmarshal(text, kept) != nil {
		return nil
	}
	return kept
}

// Take puts a restored backup in the place of what was there. A power cut in the middle is
// fine: a file that still waits in the folder did not have its turn, so the next start goes on.
func Take(data string) (bool, error) {
	// A power cut while somebody saved a backup leaves a folder behind.
	unfinished, _ := filepath.Glob(filepath.Join(data, Unfinished+"*"))
	for _, dir := range unfinished {
		os.RemoveAll(dir)
	}
	from, before := filepath.Join(data, Folder), filepath.Join(data, BeforeFolder)
	if _, err := os.Stat(filepath.Join(from, readyName)); err != nil {
		return false, os.RemoveAll(from) // half a backup, or none
	}
	_, err := os.Stat(filepath.Join(from, keptName))
	keep := err == nil
	if keep {
		if err := os.MkdirAll(before, 0o700); err != nil {
			return false, err
		}
	}
	for _, name := range Files {
		if _, err := os.Stat(filepath.Join(from, name)); errors.Is(err, os.ErrNotExist) {
			continue // it moved before the power cut
		} else if err != nil {
			return false, err
		}
		// What belongs to the old file must not mix with the new one.
		for _, end := range []string{"", ".spare", "-wal", "-shm"} {
			old := filepath.Join(data, name+end)
			var err error
			if keep {
				err = os.Rename(old, filepath.Join(before, name+end))
			} else {
				err = os.Remove(old)
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return false, err
			}
		}
		if err := os.Rename(filepath.Join(from, name), filepath.Join(data, name)); err != nil {
			return false, err
		}
	}
	os.RemoveAll(filepath.Join(data, "copies"))
	if keep {
		if err := os.Rename(filepath.Join(from, keptName), filepath.Join(before, beforeName)); err != nil {
			return false, err
		}
	}
	return true, os.RemoveAll(from)
}
