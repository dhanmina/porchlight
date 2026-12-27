package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// telegramAPI is different in tests, and for people with their own Telegram server.
var telegramAPI = "https://api.telegram.org"

// TelegramState is what the Settings page shows.
type TelegramState struct {
	Last  int64  `json:"last"`
	Error string `json:"error"`
}

type telegramError struct {
	code  int
	text  string
	after int
}

func (e *telegramError) Error() string { return e.text }

// telegram calls one method of the bot. The token never gets into an error.
func telegram(ctx context.Context, token, method string, send, into any) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	body, err := json.Marshal(send)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", telegramAPI+"/bot"+token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("That is not a bot token.")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := telegramHTTP.Do(req)
	if err != nil {
		// The error has the token in it, so only its meaning goes on.
		return errors.New("Porchlight cannot reach Telegram right now. " + plainError(err))
	}
	defer res.Body.Close()
	var answer struct {
		OK          bool
		Description string
		Result      json.RawMessage
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		}
	}
	if err := json.NewDecoder(res.Body).Decode(&answer); err != nil {
		return errors.New("Telegram gave a strange answer.")
	}
	if !answer.OK {
		text := "Telegram says: " + answer.Description
		if res.StatusCode == 401 || res.StatusCode == 404 {
			text = "Telegram does not know that token."
		}
		if res.StatusCode == 403 {
			text = "The bot cannot write to you. Open it in Telegram and press Start."
		}
		return &telegramError{res.StatusCode, text, answer.Parameters.RetryAfter}
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(answer.Result, into)
}

func sendMessage(ctx context.Context, token string, chat int64, text string, silent bool, reply int64) (int64, error) {
	var sent struct {
		ID int64 `json:"message_id"`
	}
	message := map[string]any{"chat_id": chat, "text": text, "parse_mode": "HTML", "disable_notification": silent, "link_preview_options": map[string]bool{"is_disabled": true}}
	if reply != 0 {
		message["reply_parameters"] = map[string]any{"message_id": reply, "allow_sending_without_reply": true}
	}
	err := telegram(ctx, token, "sendMessage", message, &sent)
	return sent.ID, err
}

// isSilent tells if a message should come without a sound.
func (s Settings) isSilent(id string, now time.Time) bool {
	hour := now.In(s.location()).Hour()
	night := hour >= s.Quiet.From && hour < s.Quiet.Until
	if s.Quiet.From > s.Quiet.Until {
		night = hour >= s.Quiet.From || hour < s.Quiet.Until
	}
	return s.Quiet.On && night && !slices.Contains(s.Quiet.Loud, id)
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
	settings, token := copyOf(a.settings), a.secrets.Telegram
	problems := slices.Clone(a.problems)
	a.mu.Unlock()
	chat := settings.Telegram.Chat

	for _, p := range problems {
		a.mu.Lock()
		text := p.messageText(settings)
		ended, old, sent, silent := p.End != 0, p.Message, p.Sent, settings.isSilent(p.Thing, now)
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
			id, err = sendMessage(ctx, token, chat, text, silent || ended, 0)
		case text != sent:
			id = old
			err = telegram(ctx, token, "editMessageText", map[string]any{"chat_id": chat, "message_id": old, "text": text, "parse_mode": "HTML"}, nil)
			var refused *telegramError
			if errors.As(err, &refused) && refused.code == 400 {
				err = nil // the message is gone, or already says this
			}
		case remind && !quiet:
			_, err = sendMessage(ctx, token, chat, "<b>"+html.EscapeString(p.Name)+" is still down</b>\nFor "+spanWords(now.Sub(time.Unix(p.Start, 0)))+" now.", silent, old)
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
			var refused *telegramError
			if errors.As(err, &refused) && refused.after > 0 {
				return time.Duration(refused.after) * time.Second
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
func (a *App) told(p *Problem, id int64, text string, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p.Message == 0 && id != 0 {
		p.SentAt = now.Unix()
	}
	p.Message, p.Sent = id, text
	p.Told = p.End != 0 && (id == 0 || text == p.messageText(a.settings))
	a.save(p)
}

func (a *App) remindDue(p *Problem, now time.Time) bool {
	every := int64(a.settings.Alerts.Remind) * 60
	if every == 0 || p.Kind != isDown || p.End != 0 || p.Known || p.Message == 0 {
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

// findChat looks for the chat where someone sent the code to the bot.
func findChat(ctx context.Context, token, code string) (bot, who string, chat int64, err error) {
	var me struct{ Username string }
	if err := telegram(ctx, token, "getMe", struct{}{}, &me); err != nil {
		return "", "", 0, err
	}
	var updates []struct {
		Message *struct {
			Text string
			Chat struct {
				ID        int64
				Title     string
				FirstName string `json:"first_name"`
			}
		}
	}
	if err := telegram(ctx, token, "getUpdates", map[string]any{"offset": -100, "limit": 100, "allowed_updates": []string{"message"}}, &updates); err != nil {
		return me.Username, "", 0, err
	}
	for _, u := range updates {
		if u.Message != nil && code != "" && strings.Contains(strings.ReplaceAll(u.Message.Text, " ", ""), code) {
			chat, who = u.Message.Chat.ID, cmp.Or(u.Message.Chat.Title, u.Message.Chat.FirstName)
		}
	}
	if chat == 0 {
		return me.Username, "", 0, fmt.Errorf("Send the code %s to @%s in Telegram, then try again.", code, me.Username)
	}
	return me.Username, who, chat, nil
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
	err := telegram(ctx, token, "getChat", map[string]any{"chat_id": chat}, nil)
	a.mu.Lock()
	defer a.mu.Unlock()
	var refused *telegramError
	if errors.As(err, &refused) && refused.code != 429 {
		a.telegram.Error = refused.text
	} else if err == nil {
		a.telegram.Error = ""
	}
}
