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

// The two kinds of files: by hand with the password, and by itself with a kept key.
func bothLocks(t *testing.T) map[string]func(io.Writer) io.WriteCloser {
	key, err := MakeKey("a password")
	if err != nil {
		t.Fatal(err)
	}
	must := func(w io.WriteCloser, err error) io.WriteCloser {
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	return map[string]func(io.Writer) io.WriteCloser{
		"by hand":   func(to io.Writer) io.WriteCloser { return must(Lock(to, "a password")) },
		"by itself": func(to io.Writer) io.WriteCloser { return must(LockWith(to, key)) },
	}
}

func TestLock(t *testing.T) {
	for kind, lock := range bothLocks(t) {
		for _, size := range []int{0, 1, piece - 1, piece, piece + 1, 3 * piece, 200_001} {
			want := bytes.Repeat([]byte("light "), size/6+1)[:size]
			var file bytes.Buffer
			w := lock(&file)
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
				t.Fatal(kind, size, err)
			}
			if got, err := io.ReadAll(r); err != nil || !bytes.Equal(got, want) {
				t.Fatal(kind, size, len(got), err)
			}
		}
	}
}

// One key for two files would show what is in them without the password.
func TestEveryFileHasItsOwnKey(t *testing.T) {
	for kind, lock := range bothLocks(t) {
		var files [2][]byte
		for i, text := range []string{"a secret bot token", "aaaaaaaaaaaaaaaaaa"} {
			var file bytes.Buffer
			w := lock(&file)
			io.WriteString(w, text)
			w.Close()
			files[i] = file.Bytes()[file.Len()-len(text)-16:]
		}
		mixed := make([]byte, 18)
		for i := range mixed {
			mixed[i] = files[0][i] ^ files[1][i] ^ 'a'
		}
		if string(mixed) == "a secret bot token" {
			t.Fatal(kind, "can be read without the password")
		}
	}
	if _, err := LockWith(io.Discard, Key{}); err == nil {
		t.Fatal("an empty key locks nothing")
	}
}

func TestVerify(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{}
	for i, name := range Files {
		files[name] = filepath.Join(dir, name)
		os.WriteFile(files[name], bytes.Repeat([]byte{byte('a' + i)}, 100_000), 0o600)
	}
	key, _ := MakeKey("a password")
	var file bytes.Buffer
	w, _ := LockWith(&file, key)
	if err := Write(w, About{Version: "v1", At: 5}, files); err != nil {
		t.Fatal(err)
	}
	check := func(data []byte, key Key) error {
		r, err := OpenWith(bytes.NewReader(data), key)
		if err != nil {
			return err
		}
		return Verify(r, files)
	}
	if err := check(file.Bytes(), key); err != nil {
		t.Fatal(err)
	}
	other, _ := MakeKey("a password")
	if check(file.Bytes(), other) == nil || check(file.Bytes()[:file.Len()-9], key) == nil {
		t.Fatal("a wrong key or half a file is not fine")
	}
	os.WriteFile(files["history.db"], []byte("something else"), 0o600)
	if check(file.Bytes(), key) == nil {
		t.Fatal("it does not have what was in the file")
	}
	// The same file opens on another server, with only the password.
	r, err := Open(bytes.NewReader(file.Bytes()), "a password")
	if err != nil {
		t.Fatal(err)
	}
	if about, err := Unpack(r, t.TempDir()); err != nil || about.Version != "v1" {
		t.Fatal(about, err)
	}
}

func TestDamagedBackups(t *testing.T) {
	for kind, lock := range bothLocks(t) {
		var file bytes.Buffer
		w := lock(&file)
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
		head, block := len(good)-3*(piece+16), piece+16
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
				t.Errorf("%s, %s: got %v, want %v", kind, name, err, one.want)
			}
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
	if err := Ready(data, nil); err != nil {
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

// Every step of Take is one rename, so a power cut can only be between two of them.
func TestUndoAfterAPowerCut(t *testing.T) {
	ends := []string{"", ".spare", "-wal", "-shm"}
	steps := len(Files)*(len(ends)+1) + 1
	for cut := range steps + 1 {
		data := t.TempDir()
		for _, name := range Files {
			os.MkdirAll(filepath.Join(data, Folder), 0o700)
			os.WriteFile(filepath.Join(data, Folder, name), []byte("new"), 0o600)
			for _, end := range ends {
				os.WriteFile(filepath.Join(data, name+end), []byte("old"), 0o600)
			}
		}
		if err := Ready(data, &Kept{At: 5}); err != nil {
			t.Fatal(err)
		}
		os.Mkdir(filepath.Join(data, BeforeFolder), 0o700)
		n := 0
		move := func(from, to string) {
			if n++; n <= cut {
				if err := os.Rename(filepath.Join(data, from), filepath.Join(data, to)); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, name := range Files {
			for _, end := range ends {
				move(name+end, BeforeFolder+"/"+name+end)
			}
			move(Folder+"/"+name, name)
		}
		move(Folder+"/"+keptName, BeforeFolder+"/"+beforeName)
		if ok, err := Take(data); !ok || err != nil {
			t.Fatal(cut, ok, err)
		}
		look := func(where, name, want string) {
			if text, _ := os.ReadFile(filepath.Join(data, where, name)); string(text) != want {
				t.Fatalf("cut %d: %s/%s is %q, want %q", cut, where, name, text, want)
			}
		}
		for _, name := range Files {
			look("", name, "new")
			look(BeforeFolder, name+"-wal", "old")
			look(BeforeFolder, name, "old")
			look("", name+"-wal", "")
		}
		if kept := Before(data); kept == nil || kept.At != 5 {
			t.Fatal(cut, kept)
		}
		// And back again.
		if err := Undo(data, Kept{At: 6, Undone: true}); err != nil {
			t.Fatal(err)
		}
		if ok, err := Take(data); !ok || err != nil {
			t.Fatal(ok, err)
		}
		for _, name := range Files {
			look("", name, "old")
			look(BeforeFolder, name, "new")
		}
		if kept := Before(data); kept == nil || !kept.Undone {
			t.Fatal(kept)
		}
	}
}
