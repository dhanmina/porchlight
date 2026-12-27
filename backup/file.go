package backup

import (
	"archive/tar"
	"compress/gzip"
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

// Unfinished is how the folders begin where a backup is made.
const Unfinished = ".backup-"

const (
	aboutName = "about.json"
	readyName = "ready"
	mostBytes = 8 << 30
)

// About says where a backup comes from.
type About struct {
	Version string `json:"version"`
	At      int64  `json:"at"`
}

// Write puts the files into one locked file.
func Write(to io.Writer, password string, about About, files map[string]string) error {
	lock, err := Lock(to, password)
	if err != nil {
		return err
	}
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

// half keeps the errors of the disk, like a full one. Everything else is a damaged file.
func half(err error) error {
	if disk := new(os.PathError); errors.As(err, &disk) {
		return err
	}
	return ErrHalf
}

// Ready says that everything in the folder is right. The next start takes it.
func Ready(data string) error {
	return os.WriteFile(filepath.Join(data, Folder, readyName), nil, 0o600)
}

// Take puts a restored backup in the place of what was there. A power cut in the middle is
// fine, because the next start goes on with the files that are left.
func Take(data string) (bool, error) {
	// A power cut while somebody saved a backup leaves a folder behind.
	unfinished, _ := filepath.Glob(filepath.Join(data, Unfinished+"*"))
	for _, dir := range unfinished {
		os.RemoveAll(dir)
	}
	from := filepath.Join(data, Folder)
	if _, err := os.Stat(filepath.Join(from, readyName)); err != nil {
		return false, os.RemoveAll(from) // half a backup, or none
	}
	for _, name := range Files {
		if _, err := os.Stat(filepath.Join(from, name)); errors.Is(err, os.ErrNotExist) {
			continue // it moved before the power cut
		} else if err != nil {
			return false, err
		}
		// What belongs to the old file must not mix with the new one.
		for _, end := range []string{".spare", "-wal", "-shm"} {
			if err := os.Remove(filepath.Join(data, name+end)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return false, err
			}
		}
		if err := os.Rename(filepath.Join(from, name), filepath.Join(data, name)); err != nil {
			return false, err
		}
	}
	os.RemoveAll(filepath.Join(data, "copies"))
	return true, os.RemoveAll(from)
}
