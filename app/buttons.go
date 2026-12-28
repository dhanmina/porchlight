package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

// Buttons under the messages in Telegram. Porchlight asks Telegram if somebody pressed one,
// so nothing has to be open to the internet. It asks only while a message has buttons.

const (
	longAsk    = 50               // seconds that Telegram may wait with its answer
	tooManyUse = 2 * time.Minute  // two refusals in this time mean another program
	lookAgain  = 12 * time.Hour   // and after this we try once more
	restAfter  = 20 * time.Second // when Telegram does not answer
)

// ears is what we need to hear a press.
type ears struct {
	turn   sync.Mutex // Telegram allows one question at a time for each bot
	stop   func()     // ends the question that waits
	bot    string     // the token that from belongs to
	from   int64
	fight  time.Time // the last time another program took our place
	shared time.Time // since then we know that there is one
}

// buttonsOn tells if messages get buttons. The caller holds the lock.
func (a *App) buttonsOn() bool { return a.settings.Alerts.Buttons && a.ears.shared.IsZero() }

// keyboard puts every button on its own line, so the words fit on a small screen.
func keyboard(keys []model.Key) any {
	if len(keys) == 0 {
		return nil
	}
	rows := [][]map[string]string{}
	for _, k := range keys {
		rows = append(rows, []map[string]string{{"text": k.Text, "callback_data": k.Data}})
	}
	return map[string]any{"inline_keyboard": rows}
}

// listensNow tells if a message has buttons. The caller holds the lock.
func (a *App) listensNow(now time.Time) bool {
	if !a.hasWay(model.Telegram) || !a.buttonsOn() || a.holds(now) || a.replacing {
		return false
	}
	if now.Before(a.pairing.end.Add(-50 * time.Minute)) {
		return false // somebody connects a bot now, and we would take the code away
	}
	return slices.ContainsFunc(a.problems, func(p *model.Problem) bool {
		return p.End == 0 && p.Messages[model.Telegram].ID != ""
	})
}

func (a *App) listen(ctx context.Context) {
	for ctx.Err() == nil {
		a.mu.Lock()
		now := time.Now()
		if !a.ears.shared.IsZero() && now.Sub(a.ears.shared) > lookAgain {
			a.ears.shared = time.Time{}
			nudge(a.tell)
		}
		yes := a.listensNow(now)
		a.mu.Unlock()
		wait := 2 * time.Second
		if yes {
			wait = a.hear(ctx, longAsk)
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// hear asks Telegram once and does what was pressed. It gives how long to wait before the next time.
func (a *App) hear(ctx context.Context, seconds int) time.Duration {
	a.ears.turn.Lock()
	defer a.ears.turn.Unlock()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	a.mu.Lock()
	if !a.listensNow(time.Now()) {
		a.mu.Unlock()
		return time.Second
	}
	token := a.secrets.Telegram
	if a.ears.bot != token {
		a.ears.bot, a.ears.from, a.ears.fight = token, 0, time.Time{}
	}
	from := a.ears.from
	a.ears.stop = stop
	a.mu.Unlock()

	presses, next, err := check.Presses(ctx, token, from, seconds)
	if err != nil {
		if ctx.Err() != nil {
			return time.Second
		}
		return a.heardNothing(err, time.Now())
	}
	a.mu.Lock()
	same := a.secrets.Telegram == token
	a.ears.from = next
	a.mu.Unlock()
	if !same {
		return 0
	}
	for _, p := range presses {
		answer, ok := a.pressed(p, time.Now())
		if !ok {
			continue
		}
		// The answer only stops the small clock on the button, so it may fail.
		check.Telegram(ctx, token, "answerCallbackQuery", map[string]any{"callback_query_id": p.ID, "text": answer}, nil)
	}
	if len(presses) > 0 {
		a.mu.Lock()
		more := a.listensNow(time.Now())
		a.mu.Unlock()
		if !more {
			check.Presses(ctx, token, next, 0) // so Telegram does not give them to us again
		}
	}
	return 0
}

// heardNothing finds out if another program listens to the same bot.
func (a *App) heardNothing(err error, now time.Time) time.Duration {
	var refused *check.Refused
	if !errors.As(err, &refused) {
		return restAfter
	}
	if refused.Code != http.StatusConflict {
		return max(restAfter, time.Duration(refused.After)*time.Second)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ears.fight.IsZero() || now.Sub(a.ears.fight) > tooManyUse {
		a.ears.fight = now // it can be our own question from before a restart
		return 5 * time.Second
	}
	a.ears.shared = now
	nudge(a.tell) // the messages lose their buttons
	return restAfter
}

// stopListening is for connecting a bot, which has to ask Telegram too.
func (a *App) stopListening() (done func()) {
	a.mu.Lock()
	if a.ears.stop != nil {
		a.ears.stop()
	}
	a.mu.Unlock()
	a.ears.turn.Lock()
	return a.ears.turn.Unlock
}

// pressed does what one button says. It is false for what did not come from our chat.
func (a *App) pressed(press check.Press, now time.Time) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if press.Chat != a.settings.Telegram.Chat {
		return "", false
	}
	part := strings.Split(press.Data, ":")
	if len(part) != 4 || part[0] != "p" {
		return "", false
	}
	for _, p := range a.problems {
		if p.End != 0 || strconv.FormatInt(p.ID, 10) != part[1] || p.Tag == "" || p.Tag != part[2] {
			continue
		}
		who := ""
		if press.Chat < 0 { // a group
			who = shorten(press.Who, 32)
		}
		answer, err := a.decide(p, part[3], who, now)
		if err != nil {
			return "That did not work. Open Porchlight and try it there.", true
		}
		return answer, true
	}
	return "This is over already.", true
}

// decide does what somebody chose, on the page or in Telegram. The same press twice gives
// the same. The caller holds the lock.
func (a *App) decide(p *model.Problem, do, who string, now time.Time) (string, error) {
	look, zone := a.settings.Look, a.settings.Location()
	defer nudge(a.tell)
	if who == "" && a.settings.Telegram.Chat < 0 {
		who = "Somebody" // the group cannot know who used the page
	}
	if do == model.DoOut {
		if p.Kind == model.IsLost && p.Side == model.LostGone {
			answer := p.Answer(do, look, zone)
			return answer, a.forgetContainers(p, now)
		}
		if p.Kind != model.IsGone {
			return "", errGone
		}
		answer := p.Answer(do, look, zone)
		return answer, a.tookOut(p.Thing, p.Drives, now)
	}
	if !slices.Contains([]string{model.DoKnow, model.DoHour, model.DoDay, model.DoWeek, model.DoUndo}, do) {
		return "", errGone
	}
	p.Decide(do, who, a.settings, now)
	a.save(p)
	if p.Kind == model.IsMany && (do == model.DoKnow || do == model.DoUndo) {
		for _, one := range a.problems { // who knows about all of them knows about each one
			if one.Batch == p.ID && one.End == 0 {
				one.Decide(do, who, a.settings, now)
				a.save(one)
			}
		}
	}
	return p.Answer(do, look, zone), nil
}

// choose is a button on the Overview.
func (a *App) choose(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range a.problems {
		if p.End == 0 && r.PathValue("id") == strconv.FormatInt(p.ID, 10) {
			_, err := a.decide(p, r.PathValue("do"), "", time.Now())
			return done, err
		}
	}
	return nil, errGone
}
