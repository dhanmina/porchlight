package check

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// telegramAPI is different in tests, and for people with their own Telegram server.
var TelegramAPI = "https://api.telegram.org"

// Refused is an answer that says no. Trying the same again does not help, except after a while.
type Refused struct {
	Code  int
	Text  string
	After int // seconds to wait
}

func (e *Refused) Error() string { return e.Text }

// Telegram calls one method of the bot. The token never gets into an error.
func Telegram(ctx context.Context, token, method string, send, into any) error {
	return telegram(ctx, 15*time.Second, token, method, send, into)
}

func telegram(ctx context.Context, wait time.Duration, token, method string, send, into any) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	body, err := json.Marshal(send)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", TelegramAPI+"/bot"+token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("That is not a bot token.")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := messageHTTP.Do(req)
	if err != nil {
		// The error has the token in it, so only its meaning goes on.
		return errors.New("Porchlight cannot reach Telegram right now. " + serviceError(err))
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return telegramAnswer(res.StatusCode, data, into)
}

func telegramAnswer(code int, data []byte, into any) error {
	var answer struct {
		OK          bool
		Description string
		Result      json.RawMessage
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		}
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return errors.New("Telegram gave a strange answer.")
	}
	if !answer.OK {
		text := "Telegram says: " + answer.Description
		if code == 401 || code == 404 {
			text = "Telegram does not know that token."
		}
		if code == 403 {
			text = "The bot cannot write to you. Open it in Telegram and press Start."
		}
		return &Refused{code, text, answer.Parameters.RetryAfter}
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(answer.Result, into)
}

func SendMessage(ctx context.Context, token string, chat int64, text string, silent bool, reply int64, keys any) (int64, error) {
	var sent struct {
		ID int64 `json:"message_id"`
	}
	message := map[string]any{"chat_id": chat, "text": text, "parse_mode": "HTML", "disable_notification": silent, "link_preview_options": map[string]bool{"is_disabled": true}}
	if reply != 0 {
		message["reply_parameters"] = map[string]any{"message_id": reply, "allow_sending_without_reply": true}
	}
	if keys != nil {
		message["reply_markup"] = keys
	}
	err := Telegram(ctx, token, "sendMessage", message, &sent)
	return sent.ID, err
}

// everything is what Telegram gives when nobody chooses. It remembers the choice for the
// bot, so a shorter list would take something away from another program with this bot.
var everything = []string{}

// Press is somebody who pressed a button under one of our messages.
type Press struct {
	ID   string // to answer it
	Data string // what we put in the button
	Chat int64
	Who  string // the first name
}

// Presses waits until somebody presses a button, at most this many seconds. next is where
// to go on, and asking with it tells Telegram that we have the ones before.
func Presses(ctx context.Context, token string, from int64, seconds int) (out []Press, next int64, err error) {
	var updates []struct {
		ID    int64 `json:"update_id"`
		Press *struct {
			ID   string
			Data string
			From struct {
				FirstName string `json:"first_name"`
			}
			Message struct{ Chat struct{ ID int64 } }
		} `json:"callback_query"`
	}
	ask := map[string]any{"offset": from, "timeout": seconds, "allowed_updates": everything}
	err = telegram(ctx, time.Duration(seconds+15)*time.Second, token, "getUpdates", ask, &updates)
	for _, u := range updates {
		from = max(from, u.ID+1)
		if p := u.Press; p != nil {
			out = append(out, Press{p.ID, p.Data, p.Message.Chat.ID, p.From.FirstName})
		}
	}
	return out, from, err
}

// FindChat looks for the chat where someone sent the code to the bot.
func FindChat(ctx context.Context, token, code string) (bot, who string, chat int64, err error) {
	var me struct{ Username string }
	if err := Telegram(ctx, token, "getMe", struct{}{}, &me); err != nil {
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
	if err := Telegram(ctx, token, "getUpdates", map[string]any{"offset": -100, "limit": 100, "allowed_updates": everything}, &updates); err != nil {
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
