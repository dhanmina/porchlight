package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

// WayState is how sending goes with Telegram, Discord, ntfy or email.
type WayState struct {
	Last   int64
	Error  string
	until  time.Time   // it asked us to wait
	rang   time.Time   // the last reminder that somebody asked for
	since  time.Time   // it does not work since then
	loud   []time.Time // its sounds of the last hour
	hushed time.Time   // when we said that there are too many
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
		state, about, shared := a.way(name), "", false
		if a.hasWay(name) {
			switch name {
			case model.Telegram:
				about, shared = "@"+a.settings.Telegram.Bot, !a.ears.shared.IsZero()
			case model.Ntfy:
				if u, err := url.Parse(a.secrets.Ntfy.Server); err == nil {
					about = u.Host
				}
			case model.Email:
				about = a.secrets.Email.To
			}
		}
		view := map[string]any{"connected": a.hasWay(name), "last": state.Last, "error": state.Error, "about": about, "shared": shared}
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
	a.morning(now)
	a.brokenWays(now)
	a.stillPaused(now)
	problems, ways := slices.Clone(a.problems), a.connected()
	a.mu.Unlock()
	var group sync.WaitGroup
	for _, name := range ways {
		group.Go(func() { a.sendWay(ctx, name, problems, now) })
	}
	group.Wait()
	a.sendLetters(ctx, now)

	a.mu.Lock()
	defer a.mu.Unlock()
	ways = a.connected()
	for _, p := range problems {
		if p.End != 0 && p.Batch != 0 {
			p.Told = true // the one about all of them says it
			a.save(p)
		} else if p.End != 0 && !p.Told && !slices.ContainsFunc(ways, func(w string) bool { return !p.Done[w] }) {
			p.Told = true
			a.save(p)
		}
	}
}

const tooLate = 12 * 3600 // nobody needs to hear about it after this many seconds

func (a *App) sendWay(ctx context.Context, name string, problems []*model.Problem, now time.Time) {
	for _, p := range problems {
		// One step at a time, and each one is saved. So nothing is sent twice after a power cut.
		for range 20 {
			a.mu.Lock()
			if !a.hasWay(name) || now.Before(a.way(name).until) {
				a.mu.Unlock()
				return
			}
			do := a.nextStep(name, p, now)
			a.mu.Unlock()
			if do == nil {
				break
			}
			err := do(ctx)
			a.mu.Lock()
			a.noteWay(name, err, now)
			a.mu.Unlock()
			if err != nil {
				return
			}
		}
	}
}

// step sends or changes one message, and remembers it when that worked.
type step func(ctx context.Context) error

// nextStep finds what one way still has to do for a problem. The caller holds the lock.
func (a *App) nextStep(name string, p *model.Problem, now time.Time) step {
	if p.Done[name] || p.Told {
		return nil
	}
	if p.Batch != 0 {
		if p.End != 0 || p.RemindAt == 0 || p.RemindAt > now.Unix() {
			return nil
		}
		p.Batch = 0 // somebody asked for a message about this one
		a.save(p)
	}
	if p.Tag == "" {
		p.Tag = model.NewID(4) // is saved together with the message
	}
	sent, words, ended := p.Messages[name], p.Words(a.settings), p.End != 0
	send, key := a.sender(name), fmt.Sprintf("porchlight-%d-%d", p.ID, p.Start)
	silent := a.settings.IsSilent(p.Thing, now) || p.CanWait()
	quiet := a.pausedBy(p.Thing, now) != "" || a.holds(now)
	plain := ""
	if name == model.Telegram {
		plain = words.HTML()
	}
	still := a.asItIs(p).Still(a.settings, now)
	extra := func(m *model.Message) {
		if name == model.Telegram && a.buttonsOn() {
			m.State, m.Keys = p.State(a.settings.Look, a.settings.Location(), now), p.Keys(now)
		}
	}
	if sent.Again == "" {
		extra(&words)
	}
	text := signature(words) // only to see if it changed

	// remember changes what we know about this way, if nobody made it a new message meanwhile.
	remember := func(change func(s *model.Sent)) {
		a.mu.Lock()
		defer a.mu.Unlock()
		now := p.Messages[name]
		if now.ID != sent.ID && now.ID == "" && sent.ID != "" {
			return
		}
		change(&now)
		p.SetSent(name, now)
		a.save(p)
	}
	finish := func() step {
		if p.Done == nil {
			p.Done = map[string]bool{}
		}
		p.Done[name] = true
		a.save(p)
		return nil
	}

	if len(sent.Old) > 0 {
		old := sent.Old[0]
		return func(ctx context.Context) error {
			_, err := send(ctx, model.Message{Ready: old.Text}, old.ID, key, true)
			if err == nil {
				remember(func(s *model.Sent) {
					s.Old = slices.DeleteFunc(slices.Clone(s.Old), func(o model.OldMessage) bool { return o == old })
				})
			}
			return err
		}
	}
	if sent.ID == "" {
		if ended && (quiet || p.CanWait() || now.Unix()-p.End > tooLate) {
			return finish()
		}
		if quiet || p.CanWait() && !a.byDay(now) {
			return nil
		}
		silent = silent || ended || a.hush(name, now)
		return func(ctx context.Context) error {
			id, err := send(ctx, words, "", key, silent)
			if err == nil {
				a.sounded(name, silent, now)
				remember(func(s *model.Sent) { s.ID, s.At, s.Text, s.Plain = cmp.Or(id, "unknown"), now.Unix(), text, plain })
				if ended {
					a.mu.Lock()
					finish()
					a.mu.Unlock()
				}
			}
			return err
		}
	}
	if ended && now.Unix()-p.End > tooLate {
		return finish()
	}
	ringsAgain := ended && a.settings.Alerts.Back == model.BackSound && !silent && p.Finished() // ntfy shows a change like a new one
	if text != sent.Text && canChange(name, p) {
		return func(ctx context.Context) error {
			// A change never makes a sound. What needs one is a new message.
			_, err := send(ctx, words, sent.ID, key, !(ringsAgain && name == model.Ntfy))
			if err == nil {
				remember(func(s *model.Sent) { s.Text, s.Plain = text, plain })
			}
			return err
		}
	}
	if sent.Again != "" {
		m := model.Message{Ready: sent.AgainPlain}
		if ended {
			m = model.Message{Title: words.Title}
		}
		extra(&m)
		if again := signature(m); again != sent.AgainText {
			return func(ctx context.Context) error {
				_, err := send(ctx, m, sent.Again, key, true)
				if err == nil {
					remember(func(s *model.Sent) { s.AgainText = again })
				}
				return err
			}
		}
	}
	if ended {
		// A changed message makes no notification, so the phone would still say "is down".
		if (name == model.Telegram || name == model.Discord) && a.settings.Alerts.Back != model.BackChange && !sent.Back && !quiet && p.Finished() {
			silent = silent || a.settings.Alerts.Back != model.BackSound || a.hush(name, now)
			back := words
			back.State, back.Keys = "", nil
			return func(ctx context.Context) error {
				_, err := a.remind(ctx, name, back, sent.ID, key, silent)
				if err == nil {
					a.sounded(name, silent, now)
					remember(func(s *model.Sent) { s.Back = true })
				}
				return err
			}
		}
		return finish()
	}
	if quiet || !a.remindDue(p, sent, now) {
		return nil
	}
	if p.RemindAt != 0 {
		// Many people choose "tomorrow". Then only the first one at 9 AM makes a sound.
		silent = silent || now.Sub(a.way(name).rang) < 2*time.Minute
		a.way(name).rang = now
	}
	if p.RemindAt == 0 {
		silent = silent || a.hush(name, now)
	}
	stillPlain := still.HTML()
	extra(&still)
	return func(ctx context.Context) error {
		id, err := a.remind(ctx, name, still, sent.ID, key, silent)
		if err == nil {
			a.sounded(name, silent, now)
			remember(func(s *model.Sent) {
				s.Reminded = now.Unix()
				if name != model.Telegram {
					return
				}
				if s.Again != "" {
					s.Old = append(s.Old, model.OldMessage{ID: s.Again, Text: s.AgainPlain})
				}
				s.Again, s.AgainPlain, s.AgainText = id, stillPlain, signature(still)
			})
		}
		return err
	}
}

// asItIs has the number of right now. The message itself keeps the worst one, but a reminder
// must not say "still 97% full" when that is over. The caller holds the lock.
func (a *App) asItIs(p *model.Problem) *model.Problem {
	st := a.states[p.Thing]
	if st == nil {
		return p
	}
	now := *p
	what := map[string]string{model.IsDisk: "disk", model.IsMemory: "memory", model.IsHeat: "heat"}[p.Kind]
	if v := st.number(what); v != nil && len(p.Drives) == 0 {
		now.Value = *v
	}
	worst := -1.0
	for _, d := range st.Drives {
		if v := d.Number(what); v != nil && slices.Contains(p.Drives, d.ID) {
			worst = max(worst, *v)
		}
	}
	if worst >= 0 {
		now.Value = worst
	}
	return &now
}

// canChange is false where a new text would be a new message, or one more notification.
func canChange(name string, p *model.Problem) bool {
	switch {
	case p.End != 0:
		return true
	case name == model.Email:
		return false
	case name == model.Ntfy:
		return p.Kind != model.IsCert && p.Kind != model.IsDomain // every day another number
	}
	return true
}

// signature is the whole message with its buttons, to see if something changed.
func signature(m model.Message) string {
	out := m.HTML()
	for _, k := range m.Keys {
		out += "\n[" + k.Do + " " + k.Text + "]"
	}
	return out
}

// noteWay remembers how it went. The caller holds the lock.
func (a *App) noteWay(name string, err error, now time.Time) {
	w := a.way(name)
	if err == nil {
		*w = WayState{Last: now.Unix(), rang: w.rang, loud: w.loud, hushed: w.hushed}
		return
	}
	logs.Warn("messages", "could not send with "+name, err)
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
				id, err := check.SendMessage(ctx, token, chat, m.HTML(), silent, 0, keyboard(m.Keys))
				return strconv.FormatInt(id, 10), err
			}
			id, _ := strconv.ParseInt(old, 10, 64)
			change := map[string]any{"chat_id": chat, "message_id": id, "text": m.HTML(), "parse_mode": "HTML", "link_preview_options": map[string]bool{"is_disabled": true}}
			if len(m.Keys) > 0 { // without this, Telegram takes the buttons away
				change["reply_markup"] = keyboard(m.Keys)
			}
			err := check.Telegram(ctx, token, "editMessageText", change, nil)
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

// sounded remembers a message that arrived. Too many sounds in one hour help nobody.
func (a *App) sounded(name string, silent bool, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.secrets.Tally.Arrived++
	if !silent {
		a.way(name).loud = append(a.way(name).loud, now)
	}
}

// remind is a new message that points at the first one, where that is possible.
func (a *App) remind(ctx context.Context, name string, m model.Message, old, key string, silent bool) (string, error) {
	a.mu.Lock()
	send, token, chat := a.sender(name), a.secrets.Telegram, a.settings.Telegram.Chat
	a.mu.Unlock()
	switch name {
	case model.Telegram:
		id, _ := strconv.ParseInt(old, 10, 64)
		id, err := check.SendMessage(ctx, token, chat, m.HTML(), silent, id, keyboard(m.Keys))
		return strconv.FormatInt(id, 10), err
	case model.Email:
		return send(ctx, m, old, "", silent)
	}
	return send(ctx, m, "", key+"-r", silent)
}

// remindDue tells if it is time for a reminder: when somebody asked for it, or the way
// Settings says for what is down. What somebody asked for wins.
func (a *App) remindDue(p *model.Problem, sent model.Sent, now time.Time) bool {
	if p.Known || p.RemindAt > now.Unix() {
		return false
	}
	if sent.Reminded < p.RemindAt && sent.At < p.RemindAt {
		return !a.settings.IsSilent(p.Thing, now)
	}
	every := int64(a.settings.Alerts.Remind) * 60
	if every == 0 || p.Flaps || a.settings.IsSilent(p.Thing, now) {
		return false // after the quiet hours there is one message for everything
	}
	switch p.Kind {
	case model.IsDown, model.IsMany, model.IsLost:
	case model.IsDisk, model.IsSpace, model.IsGone, model.IsBackup, model.IsHealth:
		// These take days to fix: after one day, then every week.
		from, wait := max(sent.At, p.Asked, a.secrets.Tally.Since), int64(24*3600)
		if sent.Reminded != 0 {
			from, wait = max(sent.Reminded, p.Asked), 7*24*3600
		}
		return a.byDay(now) && now.Unix()-from >= wait
	default:
		return false
	}
	if sent.Reminded == 0 {
		return now.Unix()-max(sent.At, p.Asked) >= every // "Undo" is not a reason to write now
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
			logs.Warn("messages", "could not send a message with "+ways[i], err)
			continue
		}
		sent[ways[i]] = cmp.Or(id, first)
	}
	return sent
}

// ntfyName is what the owner types into the ntfy app.
func (a *App) ntfyName(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return map[string]string{"name": a.secrets.Ntfy.Topic}, nil
}
