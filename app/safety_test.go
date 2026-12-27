package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/model"
)

func TestForgottenPasswordWhileItRuns(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "the old one"}, 200)
	hash, _ := hashPassword("the new one")
	if err := model.WriteFile(h.app.files.NewPasswordFile(), []byte(hash+"\n")); err != nil {
		t.Fatal(err)
	}
	b.call("POST", "/api/login", map[string]string{"password": "the old one"}, 401)
	b.call("GET", "/api/state", nil, 401) // every device is signed out
	b.call("POST", "/api/login", map[string]string{"password": "the new one"}, 200)
	h.start()
	if !rightPassword("the new one", h.app.secrets.Password) {
		t.Fatal("the new password did not survive a restart")
	}
	if _, err := os.Stat(h.app.files.NewPasswordFile()); err == nil {
		t.Fatal("the file with the new password is still there")
	}
}

func TestSettingsFromAStranger(t *testing.T) {
	h := newHouse(t)
	h.app.secrets.Proxmox = "secret"
	h.app.settings.Proxmox = model.ProxmoxLink{Address: "https://10.0.0.1:8006", User: "a@pve!b", Print: "abc"}
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	var file map[string]any
	json.Unmarshal([]byte(b.call("GET", "/api/settings/file", nil, 200)), &file)
	file["proxmox"] = map[string]string{"address": "https://evil.example:8006", "user": "a@pve!b"}
	file["telegram"] = map[string]any{"bot": "evil", "chat": 666}
	b.call("POST", "/api/settings/file", file, 200)
	if s := h.app.settings; s.Proxmox.Address != "https://10.0.0.1:8006" || s.Proxmox.Print != "abc" || s.Telegram.Chat != 7 {
		t.Fatalf("the stranger decides where secrets go: %+v %+v", s.Proxmox, s.Telegram)
	}
}

func TestManyGuessesAtOnce(t *testing.T) {
	var g guesses
	now := time.Now()
	var group sync.WaitGroup
	var lock sync.Mutex
	passed := 0
	for range 200 {
		group.Go(func() {
			if g.allow("10.0.0.9:1234", now) {
				lock.Lock()
				passed++
				lock.Unlock()
			}
		})
	}
	group.Wait()
	if passed != maxTries {
		t.Fatal(passed, "guesses went through")
	}
	if !g.allow("10.0.0.5:99", now) {
		t.Fatal("the guesser locked out the owner")
	}
	if !g.allow("10.0.0.9:1234", now.Add(61*time.Second)) {
		t.Fatal("a minute later it must work again")
	}
	if network("[2001:db8:1:2:3:4:5:6]:80") != network("[2001:db8:1:2:ffff::1]:80") {
		t.Fatal("one home counts as many")
	}
	for i := range 2 * maxPeople {
		g.allow(fmt.Sprintf("10.%d.%d.%d:1", i>>16, i>>8&255, i&255), now)
	}
	if len(g.tries) > maxPeople {
		t.Fatal("it remembers too many:", len(g.tries))
	}
}

func TestLostPasswordFile(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	// Only the real file is gone: the spare one takes over.
	os.Remove(filepath.Join(h.dir, "secrets.json"))
	h.start()
	if h.app.secrets.Password == "" {
		t.Fatal("the spare file was not used")
	}
	// Both are gone: nobody on the network may choose a new one.
	os.Remove(filepath.Join(h.dir, "secrets.json"))
	os.Remove(filepath.Join(h.dir, "secrets.json.spare"))
	h.start()
	b = openBrowser(t, h.app)
	if hello := b.call("GET", "/api/hello", nil, 200); !strings.Contains(hello, `"closed":"lost"`) {
		t.Fatal(hello)
	}
	b.call("POST", "/api/start", map[string]string{"password": "a stranger"}, 403)
}

// A new Porchlight waits for its password as long as needed, and takes only one.
func TestFirstPassword(t *testing.T) {
	app, err := newApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	was := started
	defer func() { started = was }()
	started = time.Now().Add(-48 * time.Hour)
	b := openBrowser(t, app)
	b.call("POST", "/api/start", map[string]string{"password": "short"}, 400)
	b.call("POST", "/api/start", map[string]string{"password": "the owner"}, 200)
	openBrowser(t, app).call("POST", "/api/start", map[string]string{"password": "too late"}, 403)
}

func TestDamagedSettings(t *testing.T) {
	h := newHouse(t)
	path := filepath.Join(h.dir, "settings.json")
	os.WriteFile(path, []byte(`{"things":[`), 0o600)
	h.start()
	if _, ok := h.app.settings.Thing("media"); !ok {
		t.Fatal("the spare settings were not used")
	}
	if data, _ := os.ReadFile(path); !json.Valid(data) {
		t.Fatal("the damaged file was not replaced")
	}
	// A removed token must not stay in the spare file.
	h.app.secrets.Telegram = ""
	h.app.files.SaveSecrets(h.app.secrets)
	if data, _ := os.ReadFile(filepath.Join(h.dir, "secrets.json.spare")); strings.Contains(string(data), "1:x") {
		t.Fatal("the spare file still has the old token")
	}
}
