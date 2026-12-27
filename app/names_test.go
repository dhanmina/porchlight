package app

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

// dnsServer answers every question with one address. No address means "no such name".
func dnsServer(t *testing.T, ip string) *net.Resolver {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			end := 12
			for buf[end] != 0 {
				end += int(buf[end]) + 1
			}
			end += 5
			kind := binary.BigEndian.Uint16(buf[end-4:])
			out := append([]byte{}, buf[:min(end, n)]...)
			out[2], out[3] = 0x81, 0x80
			clear(out[6:12])
			if ip == "" {
				out[3] = 0x83
			} else if kind == 1 {
				out[7] = 1
				out = append(out, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 9, 0, 4)
				out = append(out, net.ParseIP(ip).To4()...)
			}
			conn.WriteTo(out, from)
		}
	}()
	return check.AskDNS(conn.LocalAddr().String())
}

func useDNS(t *testing.T, normal *net.Resolver, backup ...*net.Resolver) {
	oldNormal, oldBackup := check.NormalDNS, check.BackupDNS
	check.NormalDNS, check.BackupDNS = normal, backup
	t.Cleanup(func() { check.NormalDNS, check.BackupDNS = oldNormal, oldBackup })
}

func TestPiholeDownDoesNotStopTheMessage(t *testing.T) {
	h := newHouse(t)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(check.TelegramAPI, "http://"))
	check.TelegramAPI = "http://telegram.example:" + port
	useDNS(t, check.AskDNS("127.0.0.1:1"), dnsServer(t, "127.0.0.1")) // Pi-hole is dead, the other one works
	h.fail["media"] = true
	h.pass(5 * time.Minute)
	h.want(1, "media is down")
}

func TestNames(t *testing.T) {
	ctx := context.Background()
	dead, good, none, blocked := check.AskDNS("127.0.0.1:1"), dnsServer(t, "10.1.2.3"), dnsServer(t, ""), dnsServer(t, "0.0.0.0")
	for name, c := range map[string]struct {
		normal, backup *net.Resolver
		host, want     string
	}{
		"works":                      {good, dead, "example.com", "10.1.2.3"},
		"backup":                     {dead, good, "example.com", "10.1.2.3"},
		"a no is a no":               {none, good, "example.com", "does not exist"},
		"blocked stays blocked":      {blocked, good, "example.com", "blocks that name"},
		"home names stay at home":    {dead, good, "media.lan", "DNS server does not answer"},
		"nobody answers":             {dead, dead, "example.com", "DNS server does not answer"},
		"an address needs no server": {dead, dead, "10.9.9.9", "10.9.9.9"},
	} {
		t.Run(name, func(t *testing.T) {
			useDNS(t, c.normal, c.backup)
			ips, err := check.FindIPs(ctx, c.host)
			got := ""
			if err != nil {
				got = check.PlainError(err)
			} else {
				got = ips[0].String()
			}
			if !strings.Contains(got, c.want) {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestSaveBotSendsNothing(t *testing.T) {
	asked := []string{}
	refuse := false
	code := "none yet"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		asked = append(asked, method)
		if method == "sendChatAction" && refuse {
			w.WriteHeader(403)
			json.NewEncoder(w).Encode(map[string]any{"ok": false, "description": "Forbidden: bot was blocked by the user"})
			return
		}
		result := map[string]any{"getMe": map[string]string{"username": "b"}, "getUpdates": []any{
			map[string]any{"message": map[string]any{"text": "code " + code, "chat": map[string]any{"id": 9}}},
			map[string]any{"message": map[string]any{"text": "hi", "chat": map[string]any{"id": 666}}}, // a stranger, later
		}}[method]
		if result == nil {
			result = true
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}))
	defer server.Close()
	h := newHouse(t)
	check.TelegramAPI = server.URL
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	token := map[string]string{"token": "123:abcdefghijklmnopqrstuvwxyz"}
	b.call("POST", "/api/telegram", token, 400) // no code was asked for
	code = strings.Split(b.call("POST", "/api/telegram/code", nil, 200), `"`)[3]
	refuse = true
	if out := b.call("POST", "/api/telegram", token, 400); !strings.Contains(out, "cannot write to you") || h.app.settings.Telegram.Chat != 7 {
		t.Fatal(out)
	}
	refuse = false
	b.call("POST", "/api/telegram", token, 200)
	if h.app.settings.Telegram.Chat != 9 || strings.Contains(strings.Join(asked, " "), "sendMessage") {
		t.Fatal(asked)
	}
}

func TestInternetIsNeverOkayToBeOff(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	b.call("PATCH", "/api/things/internet", map[string]bool{"okayOff": true}, 200)
	if n, _ := h.app.settings.Thing(model.InternetID); n.OkayOff {
		t.Fatal("every website would send its own message")
	}
}

func TestFilesOfTwoVersionsNeverMix(t *testing.T) {
	h := newHouse(t)
	b := openBrowser(t, h.app)
	if page := b.call("GET", "/settings/alerts", nil, 200); !strings.Contains(page, `src="/`+Version+`/app.js"`) {
		t.Fatal(page)
	}
	b.call("GET", "/"+Version+"/add.js", nil, 200)
	b.call("GET", "/v0/add.js", nil, 404)
	b.call("GET", "/icon-180.png", nil, 200)
}
