package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

func writeGarbage(path string) error {
	return os.WriteFile(path, bytes.Repeat([]byte("not a database "), 999), 0o600)
}

type browser struct {
	t    *testing.T
	base string
	http http.Client
}

func openBrowser(t *testing.T, app *App) *browser {
	server := httptest.NewServer(app.routes())
	t.Cleanup(server.Close)
	jar, _ := cookiejar.New(nil)
	return &browser{t, server.URL, http.Client{Jar: jar}}
}

func (b *browser) call(method, path string, body any, want int) string {
	b.t.Helper()
	data, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, b.base+path, bytes.NewReader(data))
	res, err := b.http.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		b.t.Fatalf("%s %s: got %d, want %d: %s", method, path, res.StatusCode, want, out)
	}
	return string(out)
}

func TestNothingIsOpenWithoutThePassword(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	for _, path := range []string{"GET /api/state", "GET /api/things/media", "GET /api/history", "POST /api/things", "PATCH /api/things/media", "DELETE /api/things/media", "POST /api/things/media/script",
		"POST /api/order", "POST /api/pause", "POST /api/things/media/clear", "DELETE /api/things/media/drives/x", "POST /api/problems/1/know", "PATCH /api/settings", "GET /api/settings/file", "POST /api/settings/file", "GET /api/copy", "POST /api/try", "POST /api/look",
		"POST /api/proxmox", "GET /api/proxmox", "DELETE /api/proxmox", "POST /api/telegram", "POST /api/telegram/code", "POST /api/ways/discord", "POST /api/ways/telegram/test", "DELETE /api/ways/telegram", "GET /api/ways/ntfy/name", "POST /api/update", "POST /api/update/now", "POST /api/updater/key", "DELETE /api/watchers/x", "POST /api/logout", "POST /api/password"} {
		method, path, _ := strings.Cut(path, " ")
		b.call(method, path, nil, 401)
	}
	b.call("POST", "/api/report", model.Numbers{}, 401)
	b.call("GET", "/script/nope", nil, 404)
}

func TestFirstDay(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "short"}, 400)
	b.call("POST", "/api/start", map[string]string{"password": "long enough", "zone": "Asia/Manila"}, 200)
	b.call("POST", "/api/start", map[string]string{"password": "someone else"}, 403)
	state := b.call("GET", "/api/state", nil, 200)
	if strings.Contains(state, "1:x") {
		t.Fatal("the bot token is in the page")
	}

	b.call("POST", "/api/things", []model.Thing{{Name: "Router", Kind: model.KindPort, Address: "10.0.0.1"}}, 400)
	b.call("POST", "/api/things", []model.Thing{{Name: "Router", Kind: model.KindPort, Address: "10.0.0.1:80"}}, 200)
	b.call("POST", "/api/things", []model.Thing{{Name: "Again", Kind: model.KindPort, Address: "10.0.0.1:80"}}, 400)
	b.call("PATCH", "/api/things/pve", map[string]string{"runsOn": "jelly"}, 400) // a circle
	b.call("PATCH", "/api/things/media", map[string]any{"own": map[string]int{"disk": 95}}, 200)
	b.call("PATCH", "/api/things/media", map[string]any{"own": map[string]int{"disk": 195}}, 400)
	if m, _ := h.app.settings.Thing("media"); model.Or(m.Own.Disk, 85) != 95 || m.Name != "media" {
		t.Fatalf("%+v", m)
	}
	b.call("PATCH", "/api/things/media", map[string]any{"own": map[string]any{"disk": nil}}, 200)
	if m, _ := h.app.settings.Thing("media"); m.Own.Disk != nil {
		t.Fatal("it did not go back to normal")
	}
	b.call("PATCH", "/api/settings", map[string]any{"alerts": map[string]int{"disk": 70}, "things": []model.Thing{}, "telegram": map[string]int{"chat": 1}}, 200)
	if s := h.app.settings; s.Alerts.Disk != 70 || s.Alerts.Memory != 90 || len(s.Things) != 6 || s.Telegram.Chat != 7 {
		t.Fatalf("%+v", s)
	}
	b.call("DELETE", "/api/things/internet", nil, 400)
	b.call("DELETE", "/api/things/jelly", nil, 200)
	b.call("GET", "/api/things/jelly", nil, 404)

	// A server sends its own numbers.
	key := b.call("POST", "/api/things/pve/script", nil, 200)
	key = strings.Split(key, `"`)[3]
	if script := b.call("GET", "/script/"+key, nil, 200); !strings.Contains(script, `key="`+key+`"`) || !strings.Contains(script, `address="http://127.0.0.1`) {
		t.Fatal(script[:400])
	}
	req, _ := http.NewRequest("POST", b.base+"/api/report", strings.NewReader(`{"heat":51.5,"cpu":3}`))
	req.Header.Set("Authorization", "Bearer "+key)
	if res, err := b.http.Do(req); err != nil || res.StatusCode != 200 {
		t.Fatal(res, err)
	}
	if h.app.reports["pve"].Heat == nil {
		t.Fatal("the heat did not arrive")
	}

	// Settings go out and come back. Secrets do not go out.
	file := b.call("GET", "/api/settings/file", nil, 200)
	if strings.Contains(file, key) || strings.Contains(file, "1:x") {
		t.Fatal("a secret is in the settings file")
	}
	b.call("DELETE", "/api/things/media", nil, 200)
	b.call("POST", "/api/settings/file", json.RawMessage(file), 200)
	if _, ok := h.app.settings.Thing("media"); !ok {
		t.Fatal("media did not come back")
	}
	b.call("POST", "/api/settings/file", "hello", 400)
	if zip := b.call("GET", "/api/copy", nil, 200); !strings.HasPrefix(zip, "PK") {
		t.Fatal("not a zip")
	}

	b.call("POST", "/api/password", map[string]string{"old": "wrong", "new": "another one"}, 400)
	b.call("POST", "/api/password", map[string]string{"old": "long enough", "new": "another one"}, 200)
	b.call("GET", "/api/state", nil, 200)
	b.call("POST", "/api/logout", nil, 200)
	b.call("GET", "/api/state", nil, 401)
	for range maxTries {
		b.call("POST", "/api/login", map[string]string{"password": "guess"}, 401)
	}
	b.call("POST", "/api/login", map[string]string{"password": "another one"}, 429)

	for _, name := range []string{"settings.json", "secrets.json"} {
		info, err := os.Stat(filepath.Join(h.dir, name))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatal(name, info.Mode(), err)
		}
	}
}

func TestOtherSitesCannotPress(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	req, _ := http.NewRequest("POST", b.base+"/api/start", strings.NewReader(`{"password":"long enough"}`))
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if res, _ := b.http.Do(req); res.StatusCode != 403 {
		t.Fatal(res.StatusCode)
	}
}

func TestProxmoxCertificateMustStayTheSame(t *testing.T) {
	asked := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.Header.Get("Authorization") != "PVEAPIToken=a@pve!b=secret" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"data":[{"id":"node/pve","type":"node","node":"pve","status":"online","cpu":0.06,"mem":9,"maxmem":16,"disk":3,"maxdisk":10,"uptime":99},
			{"id":"lxc/104","type":"lxc","node":"pve","name":"media","status":"stopped"},{"id":"qemu/9000","type":"qemu","name":"template","template":1},{"id":"storage/pve/local","type":"storage"}]}`)
	}))
	defer server.Close()
	link := model.ProxmoxLink{Address: server.URL, User: "a@pve!b"}
	guests, print, err := check.AskProxmox(t.Context(), link, "secret")
	if err != nil || len(guests) != 2 || !guests[0].Up || guests[1].Up || *guests[0].Result.CPU != 6 {
		t.Fatalf("%+v %v", guests, err)
	}
	link.Print = print
	if _, _, err := check.AskProxmox(t.Context(), link, "wrong"); err == nil || !strings.Contains(err.Error(), "key") {
		t.Fatal(err)
	}
	asked, link.Print = 0, "someone else"
	if _, _, err := check.AskProxmox(t.Context(), link, "secret"); err != check.ErrProxmoxCert || asked != 0 {
		t.Fatal("the key went to a stranger", err, asked)
	}
}
