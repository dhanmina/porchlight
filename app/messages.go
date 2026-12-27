package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

// WayState is how sending goes with Telegram, Discord, ntfy or email.
type WayState struct {
	Last  int64
	Error string
	until time.Time // it asked us to wait
}

var (
	firstTest = model.Message{Title: "Test from Porchlight", Lines: []string{"It works. Go back to Porchlight and press Save, and your messages will come here."}}
	laterTest = model.Message{Title: "Test from Porchlight", Lines: []string{"It works. When something is wrong, you get a message here."}}
)

// The caller of these holds the lock.

func (a *App) way(name string) *WayState {
	if a.ways[name] == nil {
		a.ways[name] = &WayState{}
	}
	return a.ways[name]
}

func (a *App) hasWay(name string) bool {
	switch name {
	case model.Telegram:
		return a.secrets.Telegram != "" && a.settings.Telegram.Chat != 0
	case model.Discord:
		return a.secrets.Discord != ""
	case model.Ntfy:
		return a.secrets.Ntfy.Topic != ""
	case model.Email:
		return a.secrets.Email.From != ""
	}
	return false
}

func (a *App) connected() []string {
	return slices.DeleteFunc(slices.Clone(model.Ways), func(w string) bool { return !a.hasWay(w) })
}

func (a *App) wayViews() map[string]any {
	out := map[string]any{}
	for _, name := range model.Ways {
		state, about := a.way(name), ""
		if a.hasWay(name) {
			switch name {
			case model.Telegram:
				about = "@" + a.settings.Telegram.Bot
			case model.Ntfy:
				if u, err := url.Parse(a.secrets.Ntfy.Server); err == nil {
					about = u.Host
				}
			case model.Email:
				about = a.secrets.Email.To
			}
		}
		view := map[string]any{"connected": a.hasWay(name), "last": state.Last, "error": state.Error, "about": about}
		if name == model.Ntfy && a.hasWay(name) {
			view["server"], view["locked"] = a.secrets.Ntfy.Server, a.secrets.Ntfy.Token != ""
		}
		out[name] = view
	}
	return out
}

// messenger keeps every way the same as our list of problems.
func (a *App) messenger(ctx context.Context) {
	var asked time.Time
	for {
		if time.Since(asked) > 24*time.Hour {
			asked = time.Now()
			a.checkWays(ctx)
		}
		a.sendAll(ctx, time.Now())
		a.mu.Lock()
		holds := a.holds(time.Now())
		a.mu.Unlock()
		if !holds {
			a.tellUpdate(ctx)
		}
		a.finishNote(ctx, time.Now())
		a.updateAtNight(time.Now())
		a.lostUpdate(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-a.tell:
		case <-time.After(a.nextSend(time.Now())):
		}
	}
}

// holds tells if messages wait: the owner looks around after a restore, or only tries this
// Porchlight. The caller holds the lock.
func (a *App) holds(now time.Time) bool {
	return a.settings.Trying || now.Unix() < a.settings.HoldUntil
}

// nextSend is sooner when a way asked for a short break.
func (a *App) nextSend(now time.Time) time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	wait := 30 * time.Second
	for _, w := range a.ways {
		if left := w.until.Sub(now); left > 0 {
			wait = min(wait, left)
		}
	}
	return wait
}

// sendAll sends what is new and changes what is old. While the internet is down
// nothing is lost: it tries again, and a problem that is over by then is one message.
// The ways do not wait for each other, so a broken one never stops the others.
func (a *App) sendAll(ctx context.Context, now time.Time) {
	a.mu.Lock()
	problems, ways := slices.Clone(a.problems), a.connected()
	a.mu.Unlock()
	var group sync.WaitGroup
	for _, name := range ways {
		group.Go(func() { a.sendWay(ctx, name, problems, now) })
	}
	group.Wait()

	a.mu.Lock()
	defer a.mu.Unlock()
	ways = a.connected()
	for _, p := range problems {
		if p.End != 0 && !p.Told && !slices.ContainsFunc(ways, func(w string) bool { return !p.Done[w] }) {
			p.Told = true
			a.save(p)
		}
	}
}

const tooLate = 12 * 3600 // nobody needs to hear about it after this many seconds

func (a *App) sendWay(ctx context.Context, name string, problems []*model.Problem, now time.Time) {
	for _, p := range problems {
		a.mu.Lock()
		if !a.hasWay(name) || now.Before(a.way(name).until) {
			a.mu.Unlock()
			return
		}
		words, old := p.Words(a.settings), p.Messages[name]
		text := words.HTML() // only to see if it changed
		ended := p.End != 0
		silent := a.settings.IsSilent(p.Thing, now)
		quiet := a.pausedBy(p.Thing, now) != "" || a.holds(now)
		late := ended && now.Unix()-p.End > tooLate
		remind := a.remindDue(p, old, now)
		// An email cannot change, so there is only one more, when it is over.
		change := text != old.Text && (name != model.Email || ended)
		finished := func() {
			if p.Done == nil {
				p.Done = map[string]bool{}
			}
			p.Done[name] = true
			a.save(p)
		}
		skip := true
		switch {
		case p.Done[name] || p.Told:
		case late || ended && old.ID == "" && quiet || ended && old.ID != "" && !change:
			finished()
		case old.ID == "" && quiet:
		case old.ID == "" || change || remind && !quiet:
			skip = false
		}
		send := a.sender(name)
		still := model.Message{Title: p.StillTitle(), Lines: []string{"For " + model.SpanWords(now.Sub(time.Unix(p.Start, 0))) + " now."}}
		a.mu.Unlock()
		if skip {
			continue
		}

		next := old
		key := fmt.Sprintf("porchlight-%d-%d", p.ID, p.Start)
		var err error
		switch {
		case old.ID == "":
			next.ID, err = send(ctx, words, "", key, silent || ended)
			next.At, next.Text = now.Unix(), text
		case change:
			_, err = send(ctx, words, old.ID, key, silent || ended)
			next.Text = text
		default:
			err = a.remind(ctx, name, still, old.ID, key, silent)
			next.Reminded = now.Unix()
		}
		a.mu.Lock()
		a.noteWay(name, err, now)
		if err == nil {
			p.SetSent(name, next)
			a.save(p)
			if ended {
				finished()
			}
		}
		a.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// noteWay remembers how it went. The caller holds the lock.
func (a *App) noteWay(name string, err error, now time.Time) {
	w := a.way(name)
	if err == nil {
		*w = WayState{Last: now.Unix()}
		return
	}
	if w.Error != err.Error() {
		log.Println(err)
	}
	w.Error = err.Error()
	var refused *check.Refused
	if errors.As(err, &refused) && refused.After > 0 {
		w.until = now.Add(time.Duration(refused.After) * time.Second)
	}
}

type sendFunc func(ctx context.Context, m model.Message, old, key string, silent bool) (id string, err error)

// sender gives the function that sends or changes one message. The caller holds the lock.
func (a *App) sender(name string) sendFunc {
	s, chat := a.secrets, a.settings.Telegram.Chat
	return senderFor(name, s.Telegram, chat, s.Discord, s.Ntfy, s.Email)
}

func senderFor(name, token string, chat int64, hook string, ntfy model.NtfyLink, email model.EmailLink) sendFunc {
	switch name {
	case model.Telegram:
		return func(ctx context.Context, m model.Message, old, key string, silent bool) (string, error) {
			if old == "" {
				id, err := check.SendMessage(ctx, token, chat, m.HTML(), silent, 0)
				return strconv.FormatInt(id, 10), err
			}
			id, _ := strconv.ParseInt(old, 10, 64)
			err := check.Telegram(ctx, token, "editMessageText", map[string]any{"chat_id": chat, "message_id": id, "text": m.HTML(), "parse_mode": "HTML"}, nil)
			var refused *check.Refused
			if errors.As(err, &refused) && refused.Code == 400 {
				err = nil // the message is gone, or already says this
			}
			return old, err
		}
	case model.Discord:
		return func(ctx context.Context, m model.Message, old, key string, silent bool) (string, error) {
			return check.SendDiscord(ctx, hook, m.Markdown(), old, silent)
		}
	case model.Ntfy:
		return func(ctx context.Context, m model.Message, old, key string, silent bool) (string, error) {
			return key, check.SendNtfy(ctx, ntfy, m, key, silent)
		}
	}
	return func(ctx context.Context, m model.Message, old, key string, silent bool) (string, error) {
		return check.SendEmail(ctx, email, m, old)
	}
}

// remind is a new message that points at the first one, where that is possible.
func (a *App) remind(ctx context.Context, name string, m model.Message, old, key string, silent bool) error {
	a.mu.Lock()
	send, token, chat := a.sender(name), a.secrets.Telegram, a.settings.Telegram.Chat
	a.mu.Unlock()
	var err error
	switch name {
	case model.Telegram:
		id, _ := strconv.ParseInt(old, 10, 64)
		_, err = check.SendMessage(ctx, token, chat, m.HTML(), silent, id)
	case model.Email:
		_, err = send(ctx, m, old, "", silent)
	default:
		_, err = send(ctx, m, "", key+"-r", silent)
	}
	return err
}

func (a *App) remindDue(p *model.Problem, sent model.Sent, now time.Time) bool {
	every := int64(a.settings.Alerts.Remind) * 60
	if every == 0 || p.Kind != model.IsDown || p.End != 0 || p.Known || sent.ID == "" {
		return false
	}
	if sent.Reminded == 0 {
		return now.Unix()-sent.At >= every
	}
	return a.settings.Alerts.Remind > 60 && now.Unix()-sent.Reminded >= every
}

// checkWays asks once a day if everything still works. It sends no message.
// Without this, a dead bot is only noticed when there is something to tell.
func (a *App) checkWays(ctx context.Context) {
	a.mu.Lock()
	ways, s, chat := a.connected(), a.secrets, a.settings.Telegram.Chat
	a.mu.Unlock()
	for _, name := range ways {
		var err error
		switch name {
		case model.Telegram:
			err = check.Telegram(ctx, s.Telegram, "getChat", map[string]any{"chat_id": chat}, nil)
		case model.Discord:
			_, err = check.DiscordName(ctx, s.Discord)
		case model.Ntfy:
			err = check.AskNtfy(ctx, s.Ntfy)
		case model.Email:
			err = check.AskEmail(ctx, s.Email)
		}
		a.mu.Lock()
		var refused *check.Refused
		if errors.As(err, &refused) && refused.Code != 429 {
			a.way(name).Error = refused.Text
		} else if err == nil {
			a.way(name).Error = ""
		}
		a.mu.Unlock()
	}
}

// connectWay is for Discord, ntfy and email. Telegram has its own, because of the code.
func (a *App) connectWay(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Test    bool // only try it, save nothing
		Address string
		Ntfy    model.NtfyLink
		Email   model.EmailLink
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	name := r.PathValue("way")
	hook := ""
	var ask func() error
	var err error
	switch name {
	case model.Discord:
		hook, err = check.DiscordHook(in.Address)
		ask = func() error { _, err := check.DiscordName(r.Context(), hook); return err }
	case model.Ntfy:
		err = check.CheckNtfy(&in.Ntfy)
		ask = func() error { return check.AskNtfy(r.Context(), in.Ntfy) }
	case model.Email:
		err = check.CheckEmail(&in.Email)
		ask = func() error { return check.AskEmail(r.Context(), in.Email) }
		if errors.Is(err, check.ErrMailServer) {
			return nil, problemFor{422, err.Error()} // the page shows one more box
		}
	default:
		return nil, errGone
	}
	if err != nil {
		return nil, bad(err.Error())
	}
	if in.Test {
		_, err := senderFor(name, "", 0, hook, in.Ntfy, in.Email)(r.Context(), firstTest, "", "", false)
		if err != nil {
			return nil, bad(err.Error())
		}
		return done, nil
	}
	if err := ask(); err != nil {
		return nil, bad(err.Error())
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch name {
	case model.Discord:
		a.secrets.Discord = hook
	case model.Ntfy:
		a.secrets.Ntfy = in.Ntfy
	case model.Email:
		a.secrets.Email = in.Email
	}
	if a.secrets.WatchKey == "" {
		a.secrets.WatchKey = model.NewID(8)
	}
	delete(a.ways, name)
	if err := a.files.SaveSecrets(a.secrets); err != nil {
		return nil, err
	}
	defer nudge(a.backupNow)
	return done, a.change(func(s *model.Settings) error {
		s.NoMessages = false
		changedWay(s, name, true)
		return nil
	})
}

func (a *App) testWay(w http.ResponseWriter, r *http.Request) (any, error) {
	name := r.PathValue("way")
	a.mu.Lock()
	ready, send := a.hasWay(name), a.sender(name)
	a.mu.Unlock()
	if !ready {
		return nil, bad("Connect it first.")
	}
	_, err := send(r.Context(), laterTest, "", "", false)
	a.mu.Lock()
	a.noteWay(name, err, time.Now())
	a.mu.Unlock()
	if err != nil {
		return nil, bad(err.Error())
	}
	return done, nil
}

func (a *App) disconnectWay(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	name := r.PathValue("way")
	switch name {
	case model.Telegram:
		a.secrets.Telegram = ""
	case model.Discord:
		a.secrets.Discord = ""
	case model.Ntfy:
		a.secrets.Ntfy = model.NtfyLink{}
	case model.Email:
		a.secrets.Email = model.EmailLink{}
	default:
		return nil, errGone
	}
	delete(a.ways, name)
	if note := a.secrets.UpdateNote; note != nil {
		delete(note.Sent, name)
	}
	// A new place must not get changes of messages that went to the old one.
	for _, p := range a.problems {
		if p.Messages[name].ID != "" {
			p.SetSent(name, model.Sent{})
			a.save(p)
		}
	}
	if err := a.files.SaveSecrets(a.secrets); err != nil {
		return nil, err
	}
	return done, a.change(func(s *model.Settings) error {
		if name == model.Telegram {
			s.Telegram = model.TelegramLink{}
		}
		changedWay(s, name, false)
		return nil
	})
}

// tellAll sends one quiet message with every way, and gives where it went. A message in old
// changes, and only when that does not work there is a new one.
func (a *App) tellAll(ctx context.Context, m model.Message, old map[string]string) map[string]string {
	a.mu.Lock()
	ways := a.connected()
	if a.settings.Trying {
		ways = nil
	}
	var senders []sendFunc
	for _, name := range ways {
		senders = append(senders, a.sender(name))
	}
	a.mu.Unlock()
	sent := map[string]string{}
	for i, send := range senders {
		first := old[ways[i]]
		if first != "" && ways[i] == model.Email {
			sent[ways[i]] = first
			continue
		}
		id, err := send(ctx, m, first, "porchlight-update", true)
		var refused *check.Refused
		if first != "" && errors.As(err, &refused) && refused.Code != 429 { // somebody deleted it
			id, err = send(ctx, m, "", "porchlight-update", true)
		}
		if err != nil {
			log.Println(strings.TrimSpace(ways[i] + ": " + err.Error()))
			continue
		}
		sent[ways[i]] = cmp.Or(id, first)
	}
	return sent
}
