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
	"time"

	"github.com/dhanmina/porchlight/backup"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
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

// useIt puts a backup in, and starts Porchlight again like a real one.
func useIt(t *testing.T, a *App, b *browser, call func()) *App {
	t.Helper()
	call()
	select {
	case <-a.restart:
	default:
		t.Fatal("it does not start again")
	}
	a.store.Close()
	if ok, err := backup.Take(a.files.Dir); !ok || err != nil {
		t.Fatal(ok, err)
	}
	next, err := newApp(a.files.Dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { next.store.Close() })
	now := openBrowser(t, next)
	now.http.Jar.SetCookies(mustURL(now.base), b.http.Jar.Cookies(mustURL(b.base)))
	*b = *now
	return next
}

func (b *browser) useFile(password, file string) {
	b.t.Helper()
	var found struct{ ID string }
	json.Unmarshal([]byte(b.restore(password, []byte(file), 200)), &found)
	b.call("POST", "/api/restore/use", map[string]string{"id": found.ID}, 200)
}

func TestUndoARestore(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	_, file := b.backup("long enough")
	b.call("POST", "/api/restore/undo", nil, 400) // there is nothing yet
	b.call("DELETE", "/api/things/site", nil, 200)
	b.call("POST", "/api/password", map[string]string{"old": "long enough", "new": "another mango tree"}, 200)
	h.app.store.AddNote("media", "only before", time.Now())
	h.app.secrets.UpdateKey = "helper"

	app := useIt(t, h.app, b, func() { b.useFile("long enough", file) })
	if _, ok := app.settings.Thing("site"); !ok || app.before == nil || app.before.Undone || !app.holds(time.Now()) {
		t.Fatal("not restored", app.before, app.settings.HoldUntil)
	}
	// Nobody else may do it, and not in the middle of an update.
	openBrowser(t, app).call("POST", "/api/restore/undo", nil, 401)
	app.secrets.Updating = &model.Updating{Version: "v9"}
	if text := b.call("POST", "/api/restore/undo", nil, 400); !strings.Contains(text, "updating") {
		t.Fatal(text)
	}
	app.secrets.Updating = nil

	app = useIt(t, app, b, func() { b.call("POST", "/api/restore/undo", nil, 200) })
	if _, ok := app.settings.Thing("site"); ok || !app.before.Undone || app.holds(time.Now()) || !app.settings.Restored.Undone || app.secrets.UpdateKey != "helper" {
		t.Fatal("not undone")
	}
	if notes, _ := app.store.Notes("media"); len(notes) == 0 {
		t.Fatal("the history is gone")
	}
	b.call("GET", "/api/state", nil, 200)
	openBrowser(t, app).call("POST", "/api/login", map[string]string{"password": "another mango tree"}, 200)

	app = useIt(t, app, b, func() { b.call("POST", "/api/restore/undo", nil, 200) })
	if _, ok := app.settings.Thing("site"); !ok || app.before.Undone {
		t.Fatal("the undo cannot be taken back")
	}
	openBrowser(t, app).call("POST", "/api/login", map[string]string{"password": "long enough"}, 200)

	app.dropBefore(time.Now().Add(6 * 24 * time.Hour))
	if app.before == nil {
		t.Fatal("too early")
	}
	app.dropBefore(time.Now().Add(8 * 24 * time.Hour))
	if _, err := os.Stat(filepath.Join(app.files.Dir, backup.BeforeFolder)); err == nil || app.before != nil {
		t.Fatal("it stays forever")
	}
}

func TestOldProblemsEndWithTheBackup(t *testing.T) {
	h := newHouse(t)
	h.now = time.Now().Add(-14 * 24 * time.Hour)
	h.fail["site"] = true
	h.pass(5 * time.Minute)
	h.want(1, "example.com")
	h.app.store.Close()
	if err := store.Settle(h.dir, h.now); err != nil {
		t.Fatal(err)
	}
	saved := h.now
	h.now = time.Now()
	h.start()
	h.fail["site"] = false
	h.pass(5 * time.Minute)
	h.want(1) // the old message stays as it is
	out, _ := h.app.store.Outages("site", saved.Add(-time.Hour))
	if len(out) != 1 || out[0].End == nil || *out[0].End > saved.Unix() {
		t.Fatalf("%+v", out)
	}
	h.fail["site"] = true
	h.pass(5 * time.Minute)
	h.want(2, "example.com")
}

func TestMessagesWaitAfterARestore(t *testing.T) {
	h := newHouse(t)
	h.app.settings.HoldUntil = h.now.Add(time.Hour).Unix()
	h.app.files.SaveSettings(h.app.settings)
	h.fail["site"] = true
	h.pass(10 * time.Minute)
	h.fail["site"] = false
	h.fail["media"] = true
	h.pass(10 * time.Minute)
	h.app.store.Close()
	h.start() // the hour does not begin again
	h.pass(35 * time.Minute)
	h.want(0)
	h.pass(10 * time.Minute)
	h.want(1, "media")
}

func TestLooksRight(t *testing.T) {
	h := newHouse(t)
	h.app.settings.HoldUntil, h.app.settings.Restored = h.now.Add(time.Hour).Unix(), &model.Restored{}
	h.fail["site"] = true
	h.pass(5 * time.Minute)
	h.want(0)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	b.call("PATCH", "/api/settings", map[string]any{"often": 60}, 200)
	if h.app.settings.HoldUntil == 0 {
		t.Fatal("another setting ends the wait")
	}
	b.call("POST", "/api/no", map[string]bool{"restored": true}, 200)
	h.pass(time.Minute)
	h.want(1, "example.com")
}

func TestNoRestoreDuringAnUpdate(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	_, file := b.backup("long enough")
	var found struct{ ID string }
	json.Unmarshal([]byte(b.restore("long enough", []byte(file), 200)), &found)
	h.app.secrets.Updating = &model.Updating{Version: "v9"}
	b.call("POST", "/api/restore/use", map[string]string{"id": found.ID}, 400)
	h.app.secrets.Updating = nil
	b.call("POST", "/api/restore/use", map[string]string{"id": found.ID}, 200)
	if h.app.orderUpdate(true, time.Now()) == nil {
		t.Fatal("an update starts while a backup is put in")
	}
}
