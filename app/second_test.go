package app

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/model"
)

const word = "the owner is here"

// codeNow gives a code that works, also when another one was just used.
func codeNow(t *testing.T, a *App) string {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.secrets.Second.Last = 0
	return codeOf(t, a.secrets.Second.Key)
}

func codeOf(_ *testing.T, key string) string {
	return (&model.Second{Key: key}).CodeAt(time.Now())
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func turnOn(t *testing.T, b *browser, a *App) (spare []string) {
	t.Helper()
	b.call("POST", "/api/second", map[string]string{"password": "wrong one"}, 400)
	b.call("POST", "/api/second", map[string]string{"password": word}, 200)
	b.call("POST", "/api/second/on", nil, 410) // not before a code worked
	b.call("POST", "/api/second/code", map[string]string{"code": "12"}, 400)
	var out struct{ Spare []string }
	json.Unmarshal([]byte(b.call("POST", "/api/second/code", map[string]string{"code": codeOf(t, a.trySecond.Key)}, 200)), &out)
	if len(out.Spare) != 8 || a.secrets.Second != nil {
		t.Fatal("it is on before the owner saved the spare codes", out)
	}
	b.call("POST", "/api/second/on", nil, 200)
	return out.Spare
}

func ticketOf(t *testing.T, b *browser) string {
	t.Helper()
	var out struct{ Ticket string }
	json.Unmarshal([]byte(b.call("POST", "/api/login", map[string]string{"password": word}, 200)), &out)
	if out.Ticket == "" {
		t.Fatal("no ticket")
	}
	return out.Ticket
}

func TestCodeAtSignIn(t *testing.T) {
	h := newHouse(t)
	b, other := openBrowser(t, h.app), openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": word}, 200)
	other.call("POST", "/api/login", map[string]string{"password": word}, 200)
	other.call("GET", "/api/state", nil, 200)
	spare := turnOn(t, b, h.app)
	b.call("GET", "/api/state", nil, 200)
	other.call("GET", "/api/state", nil, 401) // the others sign in again

	stranger := openBrowser(t, h.app)
	ticket := ticketOf(t, stranger)
	stranger.call("GET", "/api/state", nil, 401) // the password alone opens nothing
	stranger.call("POST", "/api/login/code", map[string]string{"ticket": "x", "code": codeNow(t, h.app)}, 410)
	stranger.call("POST", "/api/login/code", map[string]string{"ticket": ticket, "code": "12"}, 400)
	stranger.call("POST", "/api/login/code", map[string]string{"ticket": ticket, "code": codeNow(t, h.app)}, 200)
	stranger.call("GET", "/api/state", nil, 200)
	openBrowser(t, h.app).call("POST", "/api/login/code", map[string]string{"ticket": ticket, "code": codeNow(t, h.app)}, 410) // a ticket works once

	// A spare code works once, also after a restart.
	h.start()
	b = openBrowser(t, h.app)
	b.call("POST", "/api/login/code", map[string]string{"ticket": ticketOf(t, b), "code": spare[0]}, 200)
	b.call("POST", "/api/login/code", map[string]string{"ticket": ticketOf(t, b), "code": spare[0]}, 400)
	if state := b.call("GET", "/api/state", nil, 200); !strings.Contains(state, `"second":{"left":7,"on":true}`) || strings.Contains(state, h.app.secrets.Second.Key) {
		t.Fatal("wrong words about the code, or the key is in the page")
	}

	b.call("POST", "/api/second/off", map[string]string{"password": word, "code": "1"}, 400)
	b.call("GET", "/api/state", nil, 200) // a wrong code signs nobody out
	b.call("POST", "/api/second/spare", map[string]string{"password": word, "code": spare[1]}, 200)
	b.call("POST", "/api/second/off", map[string]string{"password": word, "code": spare[2]}, 400) // the old ones are gone
	b.call("POST", "/api/second/off", map[string]string{"password": word, "code": codeNow(t, h.app)}, 200)
	openBrowser(t, h.app).call("POST", "/api/login", map[string]string{"password": word}, 200)
}

func TestGuessingCodes(t *testing.T) {
	h := newHouse(t)
	h.app.secrets.Password, _ = hashPassword(word)
	h.app.secrets.Second = &model.Second{Key: model.NewKey()}
	spare := h.app.secrets.Second.NewSpare()
	now := time.Now()
	h.app.mu.Lock()
	for n := range 30 {
		err := h.app.checkCode("1", false, now)
		if want := error(errCode); n >= wrongPerDay {
			if want = errManyBad; err != want {
				t.Fatal(n, err)
			}
		} else if err != want {
			t.Fatal(n, err)
		}
	}
	if err := h.app.checkCode("1", true, now); err != errCode {
		t.Fatal("strangers locked out the owner's own device:", err)
	}
	if err := h.app.checkCode(spare[3], false, now); err != nil {
		t.Fatal("a spare code must still work:", err)
	}
	if err := h.app.checkCode("1", false, now.Add(24*time.Hour)); err != errCode {
		t.Fatal("the next day it goes on:", err)
	}
	h.app.mu.Unlock()
	h.app.sendLetters(context.Background(), time.Now())
	h.want(1, "<b>Somebody has your password</b>", "3 times, but not the right code", "change your password")
}

func TestTicket(t *testing.T) {
	h := newHouse(t)
	now := time.Now()
	id := h.app.newTicket(now)
	for range 500 {
		h.app.newTicket(now)
	}
	if len(h.app.tickets) > mostTickets {
		t.Fatal(len(h.app.tickets), "tickets")
	}
	h.app.secrets.Second = &model.Second{Key: model.NewKey()}
	id = h.app.newTicket(now)
	b := openBrowser(t, h.app)
	for range ticketTries {
		b.call("POST", "/api/login/code", map[string]string{"ticket": id, "code": "1"}, 400)
	}
	b.call("POST", "/api/login/code", map[string]string{"ticket": id, "code": "1"}, 410)
}

func TestVisitor(t *testing.T) {
	for _, c := range [][3]string{
		{"203.0.113.9:1", "1.2.3.4", "203.0.113.9"}, // not a proxy at home, so it may lie
		{"172.17.0.1:1", "", "172.17.0.1"},
		{"172.17.0.1:1", "9.9.9.9, 198.51.100.7", "198.51.100.7"},
		{"172.17.0.1:1", "junk", "172.17.0.1"},
		{"[fd00::1]:1", "2001:db8:1:2:3::4", "2001:db8:1:2::"},
		{"127.0.0.1:1", "198.51.100.7:5555", "198.51.100.7"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c[0]
		if c[1] != "" {
			r.Header.Set("X-Forwarded-For", c[1])
		}
		if got := visitor(r); got != c[2] {
			t.Errorf("%v gives %s", c, got)
		}
	}
}

// A stranger who guesses through the same tunnel does not lock out the owner.
func TestOwnerBehindTheSameProxy(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": word}, 200)
	b.call("POST", "/api/logout", nil, 200)
	stranger := openBrowser(t, h.app)
	for range maxTries - 1 { // choosing the password was the first try
		stranger.call("POST", "/api/login", map[string]string{"password": "guess"}, 401)
	}
	stranger.call("POST", "/api/login", map[string]string{"password": word}, 429)
	b.call("POST", "/api/login", map[string]string{"password": word}, 200)
	// With a new false address for each try, all of them together still have a limit.
	passed := 0
	for n := range 200 {
		r := httptest.NewRequest("POST", "/api/login", nil)
		r.RemoteAddr = "172.17.0.1:5"
		r.Header.Set("X-Forwarded-For", "198.51.100."+itoa(n))
		if h.app.mayTry(r, time.Now()) {
			passed++
		}
	}
	if passed > 60 {
		t.Fatal(passed, "tries from one connection")
	}
}

func TestDevices(t *testing.T) {
	h := newHouse(t)
	mac, phone := openBrowser(t, h.app), openBrowser(t, h.app)
	mac.call("POST", "/api/start", map[string]string{"password": word}, 200)
	phone.call("POST", "/api/login", map[string]string{"password": word}, 200)
	h.app.secrets.Sessions["old0000000000000000"] = time.Now().Unix() + 1000 // from a version before
	var list []DeviceView
	json.Unmarshal([]byte(mac.call("GET", "/api/devices", nil, 200)), &list)
	if len(list) != 3 || !list[0].Here || list[1].Here || list[2].Name != "" {
		t.Fatalf("%+v", list)
	}
	mac.call("DELETE", "/api/devices/"+list[1].ID, nil, 200)
	mac.call("DELETE", "/api/devices/"+list[1].ID, nil, 404)
	mac.call("DELETE", "/api/devices/a", nil, 404)
	mac.call("DELETE", "/api/devices/"+list[0].ID, nil, 404) // not itself, that is "Sign out"
	phone.call("GET", "/api/state", nil, 401)
	mac.call("DELETE", "/api/devices/others", nil, 200)
	if mac.call("GET", "/api/state", nil, 200); len(h.app.secrets.Sessions) != 1 {
		t.Fatal(h.app.secrets.Sessions)
	}
	for agent, want := range map[string]string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1": "iPhone, Safari",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36":                   "Mac, Chrome",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36 Edg/140.0":               "Windows, Edge",
		"curl/8": "Another device",
	} {
		if got := deviceName(agent); got != want {
			t.Errorf("%s: %s", got, agent)
		}
	}
}

// The key never leaves this server, and a restore on it does not turn the code off.
func TestCodeAndBackup(t *testing.T) {
	h := newHouse(t)
	h.app.secrets.Password, _ = hashPassword(word)
	h.app.secrets.Second = &model.Second{Key: model.NewKey()}
	h.app.secrets.Known["k"], h.app.secrets.Devices["d"] = 1<<40, model.Device{Name: "Mac"}
	paths, forget, err := h.app.packBackup(time.Now(), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer forget()
	text, _ := os.ReadFile(paths["secrets.json"])
	if strings.Contains(string(text), h.app.secrets.Second.Key) || strings.Contains(string(text), "devices") {
		t.Fatal("the backup has the key")
	}
	dir := filepath.Dir(paths["secrets.json"])
	read := func() (model.Settings, model.Secrets) {
		settings, secrets, _, err := (model.Files{Dir: dir}).Load()
		if err != nil {
			t.Fatal(err)
		}
		return settings, secrets
	}
	if _, err := h.app.prepare(dir, word, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if settings, secrets := read(); secrets.Second == nil || secrets.Known["k"] == 0 || settings.HadCode {
		t.Fatal("a restore on the same server turned the code off")
	}
	// On a new server there is no key, and the page can say that it was on.
	paths, forget, _ = h.app.packBackup(time.Now(), 0)
	defer forget()
	dir = filepath.Dir(paths["secrets.json"])
	h.app.secrets.Second, h.app.secrets.Known = nil, map[string]int64{}
	if _, err := h.app.prepare(dir, word, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if settings, secrets := read(); secrets.Second != nil || !settings.HadCode {
		t.Fatal("wrong after a move")
	}
	// The command for a lost password also turns the code off.
	h.app.secrets.Second = &model.Second{Key: model.NewKey()}
	hash, _ := hashPassword("another good one here")
	model.WriteFile(h.app.files.NewPasswordFile(), []byte(hash+"\n"))
	if err := h.app.takeNewPassword(); err != nil || h.app.secrets.Second != nil {
		t.Fatal("the way back does not work", err)
	}
}

// The owner hears about a new device, and only once.
func TestNewDeviceMessage(t *testing.T) {
	h := newHouse(t)
	mac := openBrowser(t, h.app)
	mac.call("POST", "/api/start", map[string]string{"password": word}, 200)
	h.app.sendLetters(context.Background(), time.Now())
	h.want(0) // the first one is the owner
	mac.call("POST", "/api/logout", nil, 200)
	mac.call("POST", "/api/login", map[string]string{"password": word}, 200)
	h.app.sendLetters(context.Background(), time.Now())
	h.want(0)
	other := openBrowser(t, h.app)
	other.call("POST", "/api/login", map[string]string{"password": word}, 200)
	h.app.sendLetters(context.Background(), time.Now())
	h.want(1, "<b>A new device signed in</b>", "Another device signed in to Porchlight.", "If it was not you")
	other.call("POST", "/api/login", map[string]string{"password": word}, 200)
	h.app.sendLetters(context.Background(), time.Now())
	h.want(1)
	// With the code on, the password alone is not a sign-in yet.
	turnOn(t, mac, h.app)
	third := openBrowser(t, h.app)
	ticket := ticketOf(t, third)
	h.app.sendLetters(context.Background(), time.Now())
	h.want(1)
	third.call("POST", "/api/login/code", map[string]string{"ticket": ticket, "code": codeNow(t, h.app)}, 200)
	h.app.sendLetters(context.Background(), time.Now())
	h.want(2, "<b>A new device signed in</b>")
}
