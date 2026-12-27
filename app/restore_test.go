package app

import (
	"bytes"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhanmina/porchlight/backup"
	"github.com/dhanmina/porchlight/model"
)

func (b *browser) restore(password string, file []byte, want int) string {
	b.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("password", password)
	part, _ := form.CreateFormFile("file", "x.backup")
	part.Write(file)
	form.Close()
	res, err := b.http.Post(b.base+"/api/restore", form.FormDataContentType(), &body)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		b.t.Fatalf("got %d, want %d: %s", res.StatusCode, want, out)
	}
	return string(out)
}

func (b *browser) backup(password string) (link, file string) {
	b.t.Helper()
	var out struct{ Link string }
	json.Unmarshal([]byte(b.call("POST", "/api/backup", map[string]string{"password": password}, 200)), &out)
	return out.Link, b.call("GET", out.Link, nil, 200)
}

func TestBackupMovesEverything(t *testing.T) {
	old := newHouse(t)
	old.app.secrets.Proxmox = "proxmox-key"
	old.app.secrets.UpdateKey = "old-helper"
	old.app.settings.Docker = model.Docker{Watch: true, Host: "10.0.0.5"}
	b := openBrowser(t, old.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	b.call("POST", "/api/backup", map[string]string{"password": "wrong"}, 400)
	link, file := b.backup("long enough")
	b.call("GET", link, nil, 404) // it works once
	for _, secret := range []string{"proxmox-key", "media", "SQLite"} {
		if strings.Contains(file, secret) {
			t.Fatal("anybody can read", secret)
		}
	}
	if old.app.settings.SavedAt == 0 {
		t.Fatal("it does not remember the backup")
	}
	if left, _ := filepath.Glob(filepath.Join(old.dir, backup.Unfinished+"*")); len(left) != 0 {
		t.Fatal(left)
	}

	dir := t.TempDir()
	app, err := newApp(dir)
	if err != nil {
		t.Fatal(err)
	}
	app.secrets.UpdateKey = "new-helper"
	n := openBrowser(t, app)
	if text := n.restore("wrong one", []byte(file), 400); !strings.Contains(text, "password") {
		t.Fatal(text)
	}
	n.restore("long enough", []byte("hello"), 400)
	n.restore("long enough", []byte(file[:len(file)-100]), 400)
	if _, err := os.Stat(filepath.Join(dir, backup.Folder)); err == nil {
		t.Fatal("a bad backup stays on the disk")
	}
	id := func() string {
		var found struct {
			ID     string
			Things int
		}
		json.Unmarshal([]byte(n.restore("long enough", []byte(file), 200)), &found)
		if found.Things == 0 {
			t.Fatal("it does not say what is in it")
		}
		return found.ID
	}
	// Nothing happens before a yes, and a no removes it.
	n.call("POST", "/api/restore/use", map[string]string{"id": "guess"}, 400)
	n.call("POST", "/api/restore/use", map[string]any{"id": id(), "no": true}, 200)
	if _, err := os.Stat(filepath.Join(dir, backup.Folder)); err == nil || len(app.restart) != 0 {
		t.Fatal("no means no")
	}
	n.call("POST", "/api/restore/use", map[string]string{"id": id()}, 200)
	select {
	case <-app.restart:
	default:
		t.Fatal("it does not start again")
	}
	app.store.Close()
	if ok, err := backup.Take(dir); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if app, err = newApp(dir); err != nil {
		t.Fatal(err)
	}
	defer app.store.Close()
	if _, ok := app.settings.Thing("media"); !ok || app.secrets.Proxmox != "proxmox-key" || app.secrets.UpdateKey != "new-helper" || app.settings.Docker.Host != "" || !app.settings.Docker.Watch || app.settings.Restored == nil {
		t.Fatalf("%+v %+v", app.settings.Docker, app.secrets.UpdateKey)
	}
	// This device is signed in, the ones of the old server are not.
	again := openBrowser(t, app)
	again.http.Jar.SetCookies(mustURL(again.base), n.http.Jar.Cookies(mustURL(n.base)))
	again.call("GET", "/api/state", nil, 200)
	if len(app.secrets.Sessions) != 1 {
		t.Fatal(len(app.secrets.Sessions))
	}
}

func TestStrangersCannotRestore(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	link := ""
	var out struct{ Link string }
	json.Unmarshal([]byte(b.call("POST", "/api/backup", map[string]string{"password": "long enough"}, 200)), &out)
	link = out.Link
	stranger := openBrowser(t, h.app)
	stranger.call("GET", link, nil, 401)
	_, file := b.backup("long enough")
	stranger.restore("long enough", []byte(file), 401)
	b.restore("long enough", []byte(file), 200)
	stranger.call("POST", "/api/restore/use", map[string]string{"id": h.app.waiting.id}, 401)
	res, err := stranger.http.Post(stranger.base+"/api/restore", "text/plain", strings.NewReader("x"))
	if err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatal(res, err)
	}
}

func TestNewerBackup(t *testing.T) {
	asVersion(t, "v9.0")
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	_, file := b.backup("long enough")
	Version = "v1.14"
	if text := b.restore("long enough", []byte(file), 400); !strings.Contains(text, "Update this Porchlight first") {
		t.Fatal(text)
	}
}

func mustURL(text string) *url.URL {
	u, err := url.Parse(text)
	if err != nil {
		panic(err)
	}
	return u
}

func TestWeakPasswordOfABackup(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "12345678"}, 400)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	// Somebody who chose it before the check still gets in.
	h.app.secrets.Password = weakHash("dhan1234")
	b.call("POST", "/api/login", map[string]string{"password": "dhan1234"}, 200)
	if out := b.call("POST", "/api/backup", map[string]any{"password": "dhan1234"}, 200); !strings.Contains(out, "weak") {
		t.Fatal(out)
	}
	if out := b.call("POST", "/api/backup", map[string]any{"password": "dhan1234", "anyway": true}, 200); !strings.Contains(out, "link") {
		t.Fatal(out)
	}
}

func weakHash(password string) string {
	salt := make([]byte, 16)
	key, _ := pbkdf2.Key(sha256.New, password, salt, hashRepeats, 32)
	return fmt.Sprintf("%d$%s$%s", hashRepeats, hex.EncodeToString(salt), hex.EncodeToString(key))
}
