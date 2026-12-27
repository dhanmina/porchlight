package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

// bigServer is a pretend Proxmox with an address and a past.
func bigServer(t *testing.T) *httptest.Server {
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/lxc/104/interfaces"):
			io.WriteString(w, `{"data":[{"name":"lo","inet":"127.0.0.1/8"},{"name":"eth0","inet":"10.0.0.5/24"},{"name":"docker0","inet":"172.17.0.1/16"}]}`)
		case strings.HasSuffix(r.URL.Path, "/lxc/105/interfaces"):
			io.WriteString(w, `{"data":[{"name":"eth0","inet":"10.0.0.6/24"},{"name":"docker0","inet":"172.17.0.1/16"}]}`)
		case strings.HasSuffix(r.URL.Path, "/rrddata"):
			step, count := int64(1800), int64(48)
			if r.URL.Query().Get("timeframe") != "day" {
				step, count = 6*3600, 100
			}
			now := time.Now().Unix() / step * step
			var rows []string
			for i := count; i >= 0; i-- {
				rows = append(rows, fmt.Sprintf(`{"time":%d,"cpu":"0.25","mem":500,"maxmem":1000,"disk":10,"maxdisk":100}`, now-i*step))
			}
			rows = append(rows, fmt.Sprintf(`{"time":%d}`, now+step))
			fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(rows, ","))
		default:
			w.WriteHeader(403)
		}
	}))
}

func TestProxmoxKnowsAddressesAndThePast(t *testing.T) {
	server := bigServer(t)
	defer server.Close()
	h := newHouse(t)
	h.now = time.Now()
	h.app.settings.Proxmox = model.ProxmoxLink{Address: server.URL, User: "a@pve!b"}
	h.app.settings.Things[3].RunsOn = "" // Jellyfin is on 10.0.0.5, but not linked
	h.app.seeGuests([]check.Guest{{Ref: "node/pve", Type: "node", Node: "pve", Up: true}, {Ref: "lxc/104", Type: "lxc", Node: "pve", Up: true}, {Ref: "lxc/105", Type: "lxc", Node: "pve", Up: true}})

	h.app.learnAddresses(context.Background())
	if got := h.app.ips["media"]; len(got) != 1 || got[0] != "10.0.0.5" {
		t.Fatalf("media is at %v", got)
	}
	if got := h.app.links(); len(got) != 1 || got[0] != (Link{"jelly", "media"}) {
		t.Fatalf("links: %v", got)
	}

	// Our own numbers must win over the old ones.
	h.mem = 80
	h.pass(time.Minute)
	h.app.learnPast(context.Background(), map[string]time.Time{})
	for name, want := range map[string]int{"day": 280, "week": 160, "month": 100} {
		span, err := h.app.store.Fit(name, []string{"media"}, 20, h.now)
		if err != nil {
			t.Fatal(err)
		}
		line, err := h.app.store.Line("media", "memory", span, h.now)
		if err != nil {
			t.Fatal(err)
		}
		have := 0
		for _, v := range line {
			if v != nil {
				have++
			}
		}
		if have < want || *line[0] != 50 {
			t.Fatalf("%s: %d of %d points, first %v", name, have, len(line), line[0])
		}
	}
	if v, _ := h.app.store.Line("media", "memory", store.Span{Length: time.Minute, From: store.StepRaw, Step: 20}, h.now); v[len(v)-1] == nil || *v[len(v)-1] != 80 {
		t.Fatal("the past took the place of our own number", v)
	}
	if !h.app.store.HasPast("media") || h.app.store.HasPast("jelly") {
		t.Fatal("wrong things have a past")
	}
}

func TestNewInProxmox(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	old := []check.Guest{{Ref: "node/pve"}, {Ref: "lxc/104"}, {Ref: "lxc/101"}}
	h.app.mu.Lock()
	h.app.seeGuests(old)
	if n := h.app.newGuests(); len(n) != 0 {
		t.Fatalf("nothing is new on the first day: %v", n)
	}
	h.app.seeGuests(append(old, check.Guest{Ref: "lxc/110", Name: "test01"}))
	if n := h.app.newGuests(); len(n) != 1 || n[0].Name != "test01" {
		t.Fatalf("test01 is new: %v", n)
	}
	h.app.mu.Unlock()
	b.call("POST", "/api/no", map[string]string{"guest": "lxc/110"}, 200)
	if n := h.app.newGuests(); len(n) != 0 {
		t.Fatal("it asks again after a no")
	}
	h.app.settings.Things[3].RunsOn = ""
	h.app.ips["media"] = []string{"10.0.0.5"}
	b.call("POST", "/api/no", map[string][]string{"link": {"jelly"}}, 200)
	if l := h.app.links(); len(l) != 0 {
		t.Fatal("it asks again after a no", l)
	}
}

func TestSmallGraphsFit(t *testing.T) {
	h := newHouse(t)
	h.pass(6 * time.Minute)
	for _, name := range []string{"hour", "day", "month"} {
		span, _ := h.app.store.Fit(name, []string{"media"}, 20, h.now)
		line, _ := h.app.store.Line("media", "memory", span, h.now)
		if span.Step != 20 || len(line) < 16 || len(line) > 20 || line[1] == nil {
			t.Fatalf("%s: %+v, %d points", name, span, len(line))
		}
	}
	// A check that fails is a real gap, a check that is a bit late is not.
	h.fail["jelly"] = true
	h.pass(20 * time.Second)
	h.fail["jelly"] = false
	h.pass(time.Minute)
	h.now = h.now.Add(20 * time.Second)
	h.pass(time.Minute)
	line, _ := h.app.store.Line("jelly", "time", store.Span{Length: 4 * time.Minute, From: store.StepRaw, Step: 20}, h.now.Add(-time.Second))
	gaps := 0
	for _, v := range line {
		if v == nil {
			gaps++
		}
	}
	if gaps != 1 {
		t.Fatalf("%d gaps, want 1", gaps)
	}
}

func TestDeadBotIsNoticed(t *testing.T) {
	h := newHouse(t)
	h.app.checkWays(t.Context())
	if h.app.way("telegram").Error != "" || len(h.phone.messages) != 1 && len(h.phone.messages) != 0 {
		t.Fatal(h.app.way("telegram"))
	}
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "description": "Unauthorized"})
	}))
	defer dead.Close()
	check.TelegramAPI = dead.URL
	h.app.checkWays(t.Context())
	if !strings.Contains(h.app.way("telegram").Error, "does not know") {
		t.Fatal("nobody noticed", h.app.way("telegram"))
	}
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	b.call("POST", "/api/telegram", map[string]any{"token": "123:abcdefghijklmnopqrstuvwxyz"}, 400)
	if h.app.secrets.Telegram != "1:x" {
		t.Fatal("a token that does not work was saved")
	}
}
