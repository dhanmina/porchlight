package app

import (
	"cmp"
	"crypto/subtle"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/scripts"
)

func (a *App) connectProxmox(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Address, User, Secret string
		Test                  bool // only try it, save nothing
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	address, err := check.ProxmoxAddress(in.Address)
	if err != nil {
		return nil, bad(err.Error())
	}
	link := model.ProxmoxLink{Address: address, User: strings.TrimSpace(in.User)}
	secret := strings.TrimSpace(in.Secret)
	if !strings.Contains(link.User, "@") || !strings.Contains(link.User, "!") || secret == "" {
		return nil, bad("The name of the key looks like porchlight@pve!read.")
	}
	guests, print, err := check.AskProxmox(r.Context(), link, secret)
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
	if err := a.files.SaveSecrets(a.secrets); err != nil {
		return nil, err
	}
	if err := a.change(func(s *model.Settings) error { s.Proxmox = link; return nil }); err != nil {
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
	guests, _, err := check.AskProxmox(r.Context(), link, secret)
	if err != nil {
		return nil, bad(err.Error())
	}
	rank := map[string]int{"node": 0, "lxc": 1, "qemu": 2}
	slices.SortFunc(guests, func(x, y check.Guest) int {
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
	goOn := a.stopListening()
	bot, who, chat, err := check.FindChat(r.Context(), in.Token, code)
	goOn()
	if err != nil {
		return nil, bad(err.Error())
	}
	if in.Test {
		if _, err := check.SendMessage(r.Context(), in.Token, chat, firstTest.HTML(), false, 0, nil); err != nil {
			return nil, bad(err.Error())
		}
		return map[string]string{"bot": bot, "who": who}, nil
	}
	// "Typing" shows if the bot may write to this chat, without sending a message.
	if err := check.Telegram(r.Context(), in.Token, "sendChatAction", map[string]any{"chat_id": chat, "action": "typing"}, nil); err != nil {
		return nil, bad(err.Error())
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.secrets.Telegram = in.Token
	a.pairing = pairing{}
	delete(a.ways, model.Telegram)
	a.ears.shared, a.ears.bot = time.Time{}, ""
	if err := a.files.SaveSecrets(a.secrets); err != nil {
		return nil, err
	}
	return done, a.change(func(s *model.Settings) error {
		s.Telegram, s.NoMessages = model.TelegramLink{Bot: bot, Chat: chat}, false
		changedWay(s, model.Telegram, true)
		return nil
	})
}

// scriptFor makes the key that one server uses to send its numbers.
func (a *App) scriptFor(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	id := r.PathValue("id")
	t, ok := a.settings.Thing(id)
	if !ok {
		return nil, errGone
	}
	if !t.IsServer() {
		return nil, bad("Only a server can send numbers.")
	}
	if m := a.settings.Move; a.settings.Trying && m != nil && t.Added <= m.From {
		return nil, bad("You are only trying this Porchlight, so your servers stay with the real one.")
	}
	if a.secrets.Reports[id] == "" {
		a.secrets.Reports[id] = model.NewID(16)
		if err := a.files.SaveSecrets(a.secrets); err != nil {
			return nil, err
		}
	}
	return map[string]string{"key": a.secrets.Reports[id]}, nil
}

func (a *App) thingOfKey(key string) (string, bool) {
	for id, k := range a.secrets.Reports {
		if k != "" && subtle.ConstantTimeCompare([]byte(k), []byte(key)) == 1 {
			return id, true
		}
	}
	return "", false
}

func (a *App) takeReport(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Script int
		model.Numbers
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
		logs.Warn("servers", "a script with an unknown key sends from "+network(r.RemoteAddr), nil)
		return nil, problemFor{401, "Porchlight does not know this server any more."}
	}
	first := a.reports[id].At.IsZero() || a.reports[id].Waiting
	a.reports[id] = Report{At: time.Now(), Script: in.Script, Numbers: n}
	if t, _ := a.settings.Thing(id); t.Kind == model.KindScript {
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			a.ips[id] = []string{host}
		}
	}
	if first {
		nudge(a.hurry)
	}
	if err := a.movedHere(id, ""); err != nil {
		return nil, err
	}
	return map[string]bool{"done": true, "health": a.wantsHealth(id, in.Script, n.Drives, time.Now())}, nil
}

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
	giveScript(w, r, scripts.Report, key)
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

// Report is what the small script sends from a server.
type Report struct {
	At      time.Time
	Script  int  // version of the script
	Waiting bool // Porchlight just started, nothing came yet
	model.Numbers
}

func (a *App) disconnectProxmox(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.secrets.Proxmox = ""
	if err := a.files.SaveSecrets(a.secrets); err != nil {
		return nil, err
	}
	return done, a.change(func(s *model.Settings) error {
		s.Proxmox = model.ProxmoxLink{}
		s.Things = slices.DeleteFunc(s.Things, func(t model.Thing) bool { return t.Kind == model.KindProxmox })
		return nil
	})
}
