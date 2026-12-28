package app

import (
	"bufio"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

// outside is a pretend Discord and ntfy that remembers what it got.
type outside struct {
	mu   sync.Mutex
	got  []string // method, path and body
	code int      // when it says no
}

func (o *outside) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	defer o.mu.Unlock()
	var in map[string]any
	json.NewDecoder(r.Body).Decode(&in)
	body, _ := json.Marshal(in)
	o.got = append(o.got, r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization")+" "+string(body))
	if o.code != 0 {
		w.WriteHeader(o.code)
		w.Write([]byte(`{"retry_after": 40.5}`))
		return
	}
	w.Write([]byte(`{"id": "77", "name": "alerts"}`))
}

func (o *outside) sent() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string{}, o.got...)
}

const hook = "https://discord.com/api/webhooks/123/abcdefghijklmnopqrstuvwxyz"

func startOutside(t *testing.T) (*outside, string) {
	o := &outside{}
	server := httptest.NewServer(o)
	was := check.DiscordAPI
	check.DiscordAPI = server.URL
	t.Cleanup(func() { server.Close(); check.DiscordAPI = was })
	return o, server.URL
}

func TestEveryWayTellsTheSame(t *testing.T) {
	h := newHouse(t)
	o, url := startOutside(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	b.call("POST", "/api/ways/discord", map[string]any{"address": hook}, 200)
	b.call("POST", "/api/ways/ntfy", map[string]any{"ntfy": map[string]string{"server": url, "topic": "porchlight-abc", "token": "tk_1"}}, 200)
	for _, one := range o.sent() {
		if strings.HasPrefix(one, "POST") {
			t.Fatal("saving must not send a message:", one)
		}
	}
	h.fail["media"] = true
	h.pass(5 * time.Minute)
	var chat, app []string
	split := func() {
		chat, app = nil, nil
		for _, one := range o.sent() {
			if strings.Contains(one, "webhooks") && !strings.HasPrefix(one, "GET") {
				chat = append(chat, one)
			} else if strings.HasPrefix(one, "POST / ") {
				app = append(app, one)
			}
		}
	}
	split()
	if len(h.phone.messages) != 1 || len(chat) != 1 || len(app) != 1 {
		t.Fatalf("one message for each: %q %q %q", h.phone.messages, chat, app)
	}
	if !strings.Contains(chat[0], "**media is down**") || !strings.Contains(chat[0], `*Your note:* Restart it`) || !strings.Contains(chat[0], `"allowed_mentions":{"parse":[]}`) {
		t.Fatal(chat[0])
	}
	if !strings.Contains(app[0], `"title":"media is down"`) || !strings.Contains(app[0], "Bearer tk_1") || strings.Contains(app[0], "priority") {
		t.Fatal(app[0])
	}
	h.fail["media"] = false
	h.pass(5 * time.Minute)
	split()
	if len(chat) != 2 || !strings.HasPrefix(chat[1], "PATCH /api/v10/webhooks/123/abcdefghijklmnopqrstuvwxyz/messages/77 ") || !strings.Contains(chat[1], "working again") {
		t.Fatalf("Discord must change its message: %q", chat)
	}
	key := func(s string) string { return strings.Split(strings.Split(s, `"sequence_id":"`)[1], `"`)[0] }
	if len(app) != 2 || key(app[0]) != key(app[1]) || !strings.Contains(app[1], `"priority":2`) {
		t.Fatalf("ntfy must change its notification without a sound: %q", app)
	}
	if len(h.app.problems) != 0 {
		t.Fatalf("problems left: %+v", h.app.problems)
	}
}

func TestBrokenWayDoesNotStopTheOthers(t *testing.T) {
	h := newHouse(t)
	o, _ := startOutside(t)
	h.app.secrets.Discord = "123/abcdefghijklmnopqrstuvwxyz"
	o.code = 404
	h.fail["media"] = true
	h.pass(5 * time.Minute)
	h.want(1, "media is down")
	if e := h.app.way(model.Discord).Error; !strings.Contains(e, "does not know that webhook") {
		t.Fatal("nobody noticed:", e)
	}
	h.fail["media"] = false
	h.pass(5 * time.Minute)
	h.want(1, "working again")
	if len(h.app.problems) != 1 {
		t.Fatal("Discord still has to hear about it")
	}
	o.code = 0
	h.pass(time.Minute)
	if last := o.sent()[len(o.sent())-1]; !strings.HasPrefix(last, "POST") || !strings.Contains(last, "working again") {
		t.Fatal(last)
	}
	h.want(1, "working again")
	if len(h.app.problems) != 0 {
		t.Fatal("now everybody knows")
	}
}

func TestWaitsWhenDiscordAsks(t *testing.T) {
	h := newHouse(t)
	o, _ := startOutside(t)
	h.app.secrets.Discord = "123/abcdefghijklmnopqrstuvwxyz"
	o.code = 429
	h.fail["media"] = true
	h.pass(100 * time.Second)
	n := len(o.sent())
	h.pass(40 * time.Second)
	if len(o.sent()) > n+1 {
		t.Fatal("it did not wait")
	}
	h.want(1, "media is down")
}

func TestWhereMessagesGoStaysSecret(t *testing.T) {
	h := newHouse(t)
	_, url := startOutside(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	b.call("POST", "/api/ways/discord", map[string]any{"address": hook}, 200)
	b.call("POST", "/api/ways/ntfy", map[string]any{"ntfy": map[string]string{"server": url, "topic": "porchlight-secret", "token": "tk_1"}}, 200)
	h.app.secrets.Email = model.EmailLink{From: "me@example.com", To: "me@example.com", Server: "smtp.example.com:465", User: "me", Password: "hidden-word"}
	for _, page := range []string{"/api/state"} {
		out := b.call("GET", page, nil, 200)
		for _, secret := range []string{"abcdefghijklmnop", "porchlight-secret", "tk_1", "hidden-word"} {
			if strings.Contains(out, secret) {
				t.Fatal(page, "shows", secret)
			}
		}
	}
	for _, address := range []string{"", "https://evil.example/api/webhooks/123/abcdefghijklmnopqrstuvwxyz", "https://discord.com.evil.example/api/webhooks/123/abcdefghijklmnopqrstuvwxyz", hook + "/../../x", "http://discord.com/api/webhooks/123/abcdefghijklmnopqrstuvwxyz"} {
		b.call("POST", "/api/ways/discord", map[string]any{"address": address}, 400)
	}
	for _, one := range []map[string]string{{"topic": "a b"}, {"topic": "../../../x"}, {"topic": "porchlight-ok", "server": "file:///etc"}, {"topic": "porchlight-ok", "server": "https://u:p@x.example"}} {
		b.call("POST", "/api/ways/ntfy", map[string]any{"ntfy": one}, 400)
	}
	b.call("POST", "/api/ways/pigeon", map[string]any{}, 404)
	b.call("DELETE", "/api/ways/discord", nil, 200)
	if h.app.secrets.Discord != "" {
		t.Fatal("still there")
	}
}

// mailbox is a small mail server with a safe connection.
type mailbox struct {
	mu     sync.Mutex
	mails  []string
	logins []string
}

func startMailbox(t *testing.T) (*mailbox, string) {
	web := httptest.NewUnstartedServer(nil)
	web.StartTLS()
	cert := web.TLS.Certificates
	web.Close()
	plain, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { plain.Close() })
	box := &mailbox{}
	go func() {
		for {
			conn, err := plain.Accept()
			if err != nil {
				return
			}
			go box.talk(conn, cert)
		}
	}()
	return box, plain.Addr().String()
}

func (b *mailbox) talk(conn net.Conn, cert []tls.Certificate) {
	defer func() { conn.Close() }()
	in := bufio.NewReader(conn)
	say := func(s string) { conn.Write([]byte(s + "\r\n")) }
	safe := false
	say("220 box ready")
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		switch word := strings.ToUpper(strings.Fields(line + " x")[0]); word {
		case "EHLO":
			if safe {
				say("250-box\r\n250 AUTH PLAIN")
			} else {
				say("250-box\r\n250 STARTTLS")
			}
		case "STARTTLS":
			say("220 go")
			conn = tls.Server(conn, &tls.Config{Certificates: cert})
			in, safe = bufio.NewReader(conn), true
		case "AUTH":
			who, _ := base64.StdEncoding.DecodeString(strings.Fields(line)[2])
			b.mu.Lock()
			b.logins = append(b.logins, strings.ReplaceAll(string(who), "\x00", "|"))
			b.mu.Unlock()
			if !safe || !strings.HasSuffix(string(who), "\x00right") {
				say("535 5.7.8 no")
				continue
			}
			say("235 ok")
		case "DATA":
			say("354 go")
			mail := ""
			for {
				line, err := in.ReadString('\n')
				if err != nil || line == ".\r\n" {
					break
				}
				mail += line
			}
			b.mu.Lock()
			b.mails = append(b.mails, mail)
			b.mu.Unlock()
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func TestEmailComesTwice(t *testing.T) {
	h := newHouse(t)
	box, address := startMailbox(t)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	mail := func(password, server, to string) map[string]any {
		return map[string]any{"email": map[string]string{"from": "me@example.com", "password": password, "server": server, "to": to}}
	}
	b.call("POST", "/api/ways/email", mail("right", "", ""), 422) // nobody knows this server
	b.call("POST", "/api/ways/email", mail("right", address, "x@y.example\r\nBcc: z@y.example"), 400)
	if out := b.call("POST", "/api/ways/email", mail("wrong", address, ""), 400); !strings.Contains(out, "app password") {
		t.Fatal(out)
	}
	b.call("POST", "/api/ways/email", mail("right", address, "you@example.com"), 200)
	if len(box.mails) != 0 {
		t.Fatal("saving must not send an email")
	}
	media := &h.app.settings.Things[2]
	media.Name = "média\r\nBcc: x"
	h.fail["media"], h.fail["jelly"] = true, false
	h.pass(3 * time.Minute)
	h.fail["jelly"] = true // the message changes, but an email cannot
	h.pass(10 * time.Minute)
	if len(box.mails) != 1 {
		t.Fatalf("want 1 email, got %d", len(box.mails))
	}
	h.fail["media"], h.fail["jelly"] = false, false
	h.pass(10 * time.Minute)
	if len(box.mails) != 2 {
		t.Fatalf("want 2 emails, got %d", len(box.mails))
	}
	first, second := box.mails[0], box.mails[1]
	id := strings.Split(strings.Split(first, "Message-ID: ")[1], "\r\n")[0]
	if !strings.Contains(second, "In-Reply-To: "+id) || strings.Contains(first, "\r\nBcc:") || !strings.Contains(first, "To: <you@example.com>") {
		t.Fatal(first, second)
	}
	body, _ := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.Split(second, "\r\n\r\n")[1], "\r\n", ""))
	if !strings.Contains(string(body), "is working again") {
		t.Fatal(string(body))
	}
	if len(h.app.problems) != 0 {
		t.Fatal("problems left")
	}
}

func TestNewVersion(t *testing.T) {
	tags := `["v1.8", "v1.9", "v1.10", "v2-beta", "latest", "sha256-x"]`
	news := "# New\n\n## v1.10\n- Jobs: They must run.\n- Domains\n\n## v1.9\n- Messages\n- Four\n- Five\n\n### Fixed\n- Six: It was slow.\n\n\n## v1.8\n- Old\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/token"):
			w.Write([]byte(`{"token":"abc"}`))
		case strings.HasSuffix(r.URL.Path, "/tags/list") && r.Header.Get("Authorization") == "Bearer abc":
			w.Write([]byte(`{"name":"x","tags":` + tags + `}`))
		case r.URL.Path == "/v1.10/NEWS.md":
			w.Write([]byte(news))
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	wasR, wasN, wasV := check.Registry, check.NewsPage, Version
	defer func() { check.Registry, check.NewsPage, Version = wasR, wasN, wasV }()
	check.Registry, check.NewsPage, Version = server.URL, server.URL, "v1.8"
	h := newHouse(t)
	if err := h.app.lookForUpdate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if u := h.app.update; u.Version != "v1.10" || strings.Join(u.News, ",") != "Jobs: They must run.,Domains,Messages,Four,Five,Fixed: Six: It was slow." {
		t.Fatalf("%+v", u)
	}
	h.app.tellUpdate(t.Context())
	h.app.update.tried = time.Time{}
	h.app.tellUpdate(t.Context())
	h.want(1, "<b>Porchlight v1.10 is ready</b>\nYou have v1.8.", "New:\n• Jobs", "• Five\nFixed:\n• Six\n")
	if !h.phone.silent[0] {
		t.Fatal("it must be quiet")
	}
	h.start() // it does not say it again after a restart
	h.app.lookForUpdate(t.Context())
	h.app.tellUpdate(t.Context())
	h.want(1)
	if !h.app.ready() {
		t.Fatal("the page must show it")
	}
	h.app.settings.Skip = "v1.10"
	if h.app.ready() {
		t.Fatal("the owner skipped it")
	}
	h.app.settings.Skip, h.app.settings.NoUpdates = "", true
	if h.app.ready() {
		t.Fatal("the owner turned it off")
	}
	for _, x := range [][3]any{{"v1.10", "v1.9", true}, {"v1.9", "v1.9", false}, {"v2", "v1.99.9", true}, {"v1.9.1", "v1.9", true}, {"v1.9", "v1.9-3-gabc", false}, {"latest", "v1", false}} {
		if check.IsNewer(x[0].(string), x[1].(string)) != x[2].(bool) {
			t.Fatal(x)
		}
	}
}
