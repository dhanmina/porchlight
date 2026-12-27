package main

import (
	"cmp"
	_ "embed"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

func (a *App) connectProxmox(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Address, User, Secret string
		Test                  bool // only try it, save nothing
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	address, err := proxmoxAddress(in.Address)
	if err != nil {
		return nil, bad(err.Error())
	}
	link := ProxmoxLink{Address: address, User: strings.TrimSpace(in.User)}
	secret := strings.TrimSpace(in.Secret)
	if !strings.Contains(link.User, "@") || !strings.Contains(link.User, "!") || secret == "" {
		return nil, bad("The name of the key looks like porchlight@pve!read.")
	}
	guests, print, err := askProxmox(r.Context(), link, secret)
	if err != nil {
		return nil, bad(err.Error())
	}
	if len(guests) == 0 {
		return nil, bad("The key works, but it may not see anything. Give it the PVEAuditor role.")
	}
	if in.Test {
		return map[string]int{"count": len(guests)}, nil
	}
	link.Print = print
	a.mu.Lock()
	defer a.mu.Unlock()
	a.secrets.Proxmox = secret
	if err := a.files.saveSecrets(a.secrets); err != nil {
		return nil, err
	}
	if err := a.change(func(s *Settings) error { s.Proxmox = link; return nil }); err != nil {
		return nil, err
	}
	nudge(a.hurry)
	return done, nil
}

func (a *App) listProxmox(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	link, secret := a.settings.Proxmox, a.secrets.Proxmox
	a.mu.Unlock()
	if link.Address == "" {
		return nil, bad("Connect Proxmox first.")
	}
	guests, _, err := askProxmox(r.Context(), link, secret)
	if err != nil {
		return nil, bad(err.Error())
	}
	rank := map[string]int{"node": 0, "lxc": 1, "qemu": 2}
	slices.SortFunc(guests, func(x, y Guest) int {
		return cmp.Or(cmp.Compare(rank[x.Type], rank[y.Type]), strings.Compare(x.Name, y.Name))
	})
	return guests, nil
}

var tokenShape = regexp.MustCompile(`^\d+:[A-Za-z0-9_-]{20,}$`)

func (a *App) connectTelegram(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Token string
		Test  bool // only try it, save nothing
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	in.Token = strings.TrimSpace(in.Token)
	if !tokenShape.MatchString(in.Token) {
		return nil, bad("That is not a bot token. BotFather gives you one.")
	}
	a.mu.Lock()
	code := a.pairing.code
	if time.Now().After(a.pairing.end) {
		code = ""
	}
	a.mu.Unlock()
	if code == "" {
		return nil, bad("The code is too old. Open this page again to get a new one.")
	}
	bot, who, chat, err := findChat(r.Context(), in.Token, code)
	if err != nil {
		return nil, bad(err.Error())
	}
	if in.Test {
		if _, err := sendMessage(r.Context(), in.Token, chat, "<b>Test from Porchlight</b>\nIt works. Go back to Porchlight and press Save, and your messages will come here.", false, 0); err != nil {
			return nil, bad(err.Error())
		}
		return map[string]string{"bot": bot, "who": who}, nil
	}
	// "Typing" shows if the bot may write to this chat, without sending a message.
	if err := telegram(r.Context(), in.Token, "sendChatAction", map[string]any{"chat_id": chat, "action": "typing"}, nil); err != nil {
		return nil, bad(err.Error())
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.secrets.Telegram = in.Token
	a.telegram, a.pairing = TelegramState{}, pairing{}
	if err := a.files.saveSecrets(a.secrets); err != nil {
		return nil, err
	}
	return done, a.change(func(s *Settings) error {
		s.Telegram, s.NoMessages = TelegramLink{Bot: bot, Chat: chat}, false
		return nil
	})
}

// scriptFor makes the key that one server uses to send its numbers.
func (a *App) scriptFor(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	id := r.PathValue("id")
	t, ok := a.settings.thing(id)
	if !ok {
		return nil, errGone
	}
	if !t.isServer() {
		return nil, bad("Only a server can send numbers.")
	}
	if a.secrets.Reports[id] == "" {
		a.secrets.Reports[id] = newID(16)
		if err := a.files.saveSecrets(a.secrets); err != nil {
			return nil, err
		}
	}
	return map[string]string{"key": a.secrets.Reports[id]}, nil
}

func (a *App) thingOfKey(key string) (string, bool) {
	for id, k := range a.secrets.Reports {
		if k != "" && k == key {
			return id, true
		}
	}
	return "", false
}

func (a *App) takeReport(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Script int
		Numbers
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	n := in.Numbers
	for _, v := range []*float64{n.CPU, n.Memory, n.Disk} {
		if v != nil {
			*v = min(max(*v, 0), 100)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id, ok := a.thingOfKey(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if !ok {
		return nil, problemFor{401, "Porchlight does not know this server any more."}
	}
	first := a.reports[id].At.IsZero() || a.reports[id].Waiting
	a.reports[id] = Report{At: time.Now(), Script: in.Script, Numbers: n}
	if t, _ := a.settings.thing(id); t.Kind == KindScript {
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			a.ips[id] = []string{host}
		}
	}
	if first {
		nudge(a.hurry)
	}
	return done, nil
}

//go:embed scripts/report.sh
var reportScript string

//go:embed scripts/watch.sh
var watchScript string

var plainHost = regexp.MustCompile(`^[A-Za-z0-9.\-:\[\]]+$`)

// script gives the small program for one server, with its key already in it.
func (a *App) script(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	a.mu.Lock()
	_, ok := a.thingOfKey(key)
	a.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	giveScript(w, r, reportScript, key)
}

// giveScript fills in the address that the person used to get here.
func giveScript(w http.ResponseWriter, r *http.Request, script, key string) {
	if !plainHost.MatchString(r.Host) {
		http.NotFound(w, r)
		return
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, strings.NewReplacer("PORCHLIGHT_ADDRESS", scheme+"://"+r.Host, "PORCHLIGHT_KEY", key).Replace(script))
}
