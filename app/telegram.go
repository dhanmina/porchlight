package app

import (
	"context"
	"crypto/rand"
	"errors"
	"html"
	"log"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

// TelegramState is what the Settings page shows.
type TelegramState struct {
	Last  int64  `json:"last"`
	Error string `json:"error"`
}

// messenger keeps Telegram the same as our list of problems.
func (a *App) messenger(ctx context.Context) {
	var asked time.Time
	for {
		if time.Since(asked) > 24*time.Hour {
			asked = time.Now()
			a.checkBot(ctx)
		}
		wait := a.sendAll(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-a.tell:
		case <-time.After(30 * time.Second):
		}
		if wait > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	}
}

// sendAll sends what is new and changes what is old. While the internet is down
// nothing is lost: it tries again, and a problem that is over by then is one message.
func (a *App) sendAll(ctx context.Context, now time.Time) time.Duration {
	a.mu.Lock()
	settings, token := model.CopyOf(a.settings), a.secrets.Telegram
	problems := slices.Clone(a.problems)
	a.mu.Unlock()
	chat := settings.Telegram.Chat

	for _, p := range problems {
		a.mu.Lock()
		text := p.MessageText(settings)
		ended, old, sent, silent := p.End != 0, p.Message, p.Sent, settings.IsSilent(p.Thing, now)
		quiet := a.pausedBy(p.Thing, now) != ""
		stale := ended && now.Unix()-p.End > 12*3600
		remind := a.remindDue(p, now)
		a.mu.Unlock()

		var id int64
		var err error
		switch {
		case old == 0 && ended && (token == "" || chat == 0 || quiet || stale):
			a.told(p, 0, "", now)
			continue
		case token == "" || chat == 0 || (old == 0 && quiet):
			continue
		case old == 0:
			id, err = check.SendMessage(ctx, token, chat, text, silent || ended, 0)
		case text != sent:
			id = old
			err = check.Telegram(ctx, token, "editMessageText", map[string]any{"chat_id": chat, "message_id": old, "text": text, "parse_mode": "HTML"}, nil)
			var refused *check.TelegramError
			if errors.As(err, &refused) && refused.Code == 400 {
				err = nil // the message is gone, or already says this
			}
		case remind && !quiet:
			_, err = check.SendMessage(ctx, token, chat, "<b>"+html.EscapeString(p.Name)+" is still down</b>\nFor "+model.SpanWords(now.Sub(time.Unix(p.Start, 0)))+" now.", silent, old)
			if err == nil {
				a.mu.Lock()
				p.Reminded = now.Unix()
				a.save(p)
				a.mu.Unlock()
			}
			id, text = old, sent
		default:
			if ended {
				a.told(p, old, sent, now)
			}
			continue
		}
		if err != nil {
			a.mu.Lock()
			if a.telegram.Error != err.Error() {
				log.Println(err)
			}
			a.telegram.Error = err.Error()
			a.mu.Unlock()
			var refused *check.TelegramError
			if errors.As(err, &refused) && refused.After > 0 {
				return time.Duration(refused.After) * time.Second
			}
			return 0
		}
		a.mu.Lock()
		a.telegram = TelegramState{Last: now.Unix()}
		a.mu.Unlock()
		a.told(p, id, text, now)
	}
	return 0
}

// told remembers what Telegram says now.
func (a *App) told(p *model.Problem, id int64, text string, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p.Message == 0 && id != 0 {
		p.SentAt = now.Unix()
	}
	p.Message, p.Sent = id, text
	p.Told = p.End != 0 && (id == 0 || text == p.MessageText(a.settings))
	a.save(p)
}

func (a *App) remindDue(p *model.Problem, now time.Time) bool {
	every := int64(a.settings.Alerts.Remind) * 60
	if every == 0 || p.Kind != model.IsDown || p.End != 0 || p.Known || p.Message == 0 {
		return false
	}
	if p.Reminded == 0 {
		return now.Unix()-p.SentAt >= every
	}
	return a.settings.Alerts.Remind > 60 && now.Unix()-p.Reminded >= every
}

// pairing is the code that shows which chat is the owner's. Anyone can write to a bot.
type pairing struct {
	code string
	end  time.Time
}

// telegramCode gives the code to send to the bot. It stays the same for an hour.
func (a *App) telegramCode(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if now.After(a.pairing.end) {
		n, err := rand.Int(rand.Reader, big.NewInt(900_000))
		if err != nil {
			return nil, err
		}
		a.pairing.code = strconv.FormatInt(n.Int64()+100_000, 10)
	}
	a.pairing.end = now.Add(time.Hour)
	return map[string]string{"code": a.pairing.code}, nil
}

// checkBot asks Telegram once a day if the bot still works. It sends no message.
// Without this, a dead bot is only noticed when there is something to tell.
func (a *App) checkBot(ctx context.Context) {
	a.mu.Lock()
	token, chat := a.secrets.Telegram, a.settings.Telegram.Chat
	a.mu.Unlock()
	if token == "" || chat == 0 {
		return
	}
	err := check.Telegram(ctx, token, "getChat", map[string]any{"chat_id": chat}, nil)
	a.mu.Lock()
	defer a.mu.Unlock()
	var refused *check.TelegramError
	if errors.As(err, &refused) && refused.Code != 429 {
		a.telegram.Error = refused.Text
	} else if err == nil {
		a.telegram.Error = ""
	}
}
