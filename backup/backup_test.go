package backup

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func init() { repeats = 10 }

func TestLock(t *testing.T) {
	for _, size := range []int{0, 1, piece - 1, piece, piece + 1, 3 * piece, 200_001} {
		want := bytes.Repeat([]byte("light "), size/6+1)[:size]
		var file bytes.Buffer
		w, err := Lock(&file, "a password")
		if err != nil {
			t.Fatal(err)
		}
		w.Write(want[:size/3])
		w.Write(want[size/3:])
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if size > 100 && bytes.Contains(file.Bytes(), []byte("light light")) {
			t.Fatal("it is not locked")
		}
		r, err := Open(bytes.NewReader(file.Bytes()), "a password")
		if err != nil {
			t.Fatal(size, err)
		}
		if got, err := io.ReadAll(r); err != nil || !bytes.Equal(got, want) {
			t.Fatal(size, len(got), err)
		}
	}
}

func TestDamagedBackups(t *testing.T) {
	var file bytes.Buffer
	w, _ := Lock(&file, "a password")
	w.Write(make([]byte, 3*piece))
	w.Close()
	good := file.Bytes()
	read := func(data []byte, password string) error {
		r, err := Open(bytes.NewReader(data), password)
		if err != nil {
			return err
		}
		_, err = io.Copy(io.Discard, r)
		return err
	}
	head, block := len(firstLine)+saltSize, piece+16
	changed := bytes.Clone(good)
	changed[head+block+5] ^= 1
	swapped := append(bytes.Clone(good[:head+block]), good[head+2*block:]...)
	for name, one := range map[string]struct {
		data     []byte
		password string
		want     error
	}{
		"wrong password": {good, "another one", ErrLock},
		"not a backup":   {[]byte("hello"), "a password", ErrOther},
		"empty":          {nil, "a password", ErrOther},
		"cut":            {good[:len(good)-5], "a password", ErrHalf},
		"cut at a piece": {good[:head+block], "a password", ErrLock},
		"cut later":      {good[:head+2*block], "a password", ErrHalf},
		"changed":        {changed, "a password", ErrHalf},
		"piece missing":  {swapped, "a password", ErrHalf},
		"more at end":    {append(bytes.Clone(good), 'x'), "a password", ErrHalf},
	} {
		if err := read(one.data, one.password); !errors.Is(err, one.want) {
			t.Errorf("%s: got %v, want %v", name, err, one.want)
		}
	}
}

func TestTakeAfterAPowerCut(t *testing.T) {
	data := t.TempDir()
	put := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(data, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(data, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"settings.json", "settings.json.spare", "secrets.json", "secrets.json.spare", "history.db", "history.db-wal", "copies/history-1.db", ".backup-1/secrets.json"} {
		put(name, "old")
	}
	put("restored/settings.json", "half")
	if ok, err := Take(data); ok || err != nil {
		t.Fatal("half a backup must not count", ok, err)
	}
	// The settings moved already, then the power went away.
	put("settings.json", "new")
	put("restored/secrets.json", "new")
	put("restored/history.db", "new")
	if err := Ready(data); err != nil {
		t.Fatal(err)
	}
	if ok, err := Take(data); !ok || err != nil {
		t.Fatal(ok, err)
	}
	files, _ := filepath.Glob(filepath.Join(data, "*"))
	hidden, _ := filepath.Glob(filepath.Join(data, Unfinished+"*"))
	if len(hidden) != 0 {
		t.Fatal("a copy of the secrets stays behind")
	}
	for _, path := range files {
		if text, _ := os.ReadFile(path); string(text) != "new" && filepath.Base(path) != "settings.json.spare" {
			t.Fatal(path, string(text))
		}
	}
	for _, name := range Files {
		if text, _ := os.ReadFile(filepath.Join(data, name)); string(text) != "new" {
			t.Fatal(name, string(text))
		}
	}
}
