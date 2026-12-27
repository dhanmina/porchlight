package check

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/model"
)

// DiscordAPI is different in tests.
var DiscordAPI = "https://discord.com"

var webhookShape = regexp.MustCompile(`^https://(?:(?:ptb|canary)\.)?discord(?:app)?\.com/api/(?:v\d+/)?webhooks/(\d+/[A-Za-z0-9_-]{20,})/?$`)

// DiscordHook takes the number and the key out of a webhook address.
func DiscordHook(address string) (string, error) {
	m := webhookShape.FindStringSubmatch(strings.TrimSpace(address))
	if m == nil {
		return "", errors.New("That is not a webhook address. It starts with https://discord.com/api/webhooks/.")
	}
	return m[1], nil
}

func bodyOf(send any) (io.Reader, error) {
	if send == nil {
		return nil, nil
	}
	data, err := json.Marshal(send)
	return bytes.NewReader(data), err
}

func discord(ctx context.Context, method, path string, send, into any) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	body, err := bodyOf(send)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, DiscordAPI+"/api/v10/webhooks/"+path, body)
	if err != nil {
		return errors.New("That is not a webhook address.")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Porchlight")
	res, err := messageHTTP.Do(req)
	if err != nil {
		// The error has the key in it, so only its meaning goes on.
		return errors.New("Porchlight cannot reach Discord right now. " + PlainError(err))
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode < 300 {
		if into == nil {
			return nil
		}
		if json.Unmarshal(data, into) != nil {
			return errors.New("Discord gave a strange answer.")
		}
		return nil
	}
	var no struct {
		Code       int
		RetryAfter float64 `json:"retry_after"`
	}
	json.Unmarshal(data, &no)
	const messageGone = 10008
	switch {
	case no.Code == messageGone:
		return errGoneMessage
	case res.StatusCode == 429:
		return &Refused{429, "Discord wants Porchlight to wait a moment.", int(no.RetryAfter) + 1}
	case res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 404:
		return &Refused{res.StatusCode, "Discord does not know that webhook. Make a new one in the channel.", 0}
	case res.StatusCode >= 500:
		return errors.New("Discord has a problem right now.")
	}
	return &Refused{res.StatusCode, fmt.Sprintf("Discord did not take the message (error %d).", res.StatusCode), 0}
}

var errGoneMessage = errors.New("the message is gone")

// DiscordName asks for the name of the webhook. It sends no message.
func DiscordName(ctx context.Context, hook string) (string, error) {
	var out struct{ Name string }
	err := discord(ctx, "GET", hook, nil, &out)
	return out.Name, err
}

const (
	discordNoPreview = 1 << 2
	discordSilent    = 1 << 12
)

// SendDiscord writes in the channel, or changes the message it wrote before.
func SendDiscord(ctx context.Context, hook, text, old string, silent bool) (string, error) {
	message := map[string]any{"content": cut(text, 1900), "allowed_mentions": map[string]any{"parse": []string{}}}
	if old != "" {
		err := discord(ctx, "PATCH", hook+"/messages/"+url.PathEscape(old), message, nil)
		if errors.Is(err, errGoneMessage) {
			err = nil // someone deleted it
		}
		return old, err
	}
	flags := discordNoPreview
	if silent {
		flags |= discordSilent
	}
	message["flags"] = flags
	var sent struct{ ID string }
	if err := discord(ctx, "POST", hook+"?wait=true", message, &sent); err != nil {
		return "", err
	}
	if sent.ID == "" {
		return "", errors.New("Discord gave a strange answer.")
	}
	return sent.ID, nil
}

// cut shortens a text without breaking a letter.
func cut(text string, most int) string {
	if letters := []rune(text); len(letters) > most {
		return string(letters[:most]) + "…"
	}
	return text
}

var topicShape = regexp.MustCompile(`^[-_A-Za-z0-9]{8,64}$`)

// CheckNtfy fixes and checks what the owner typed.
func CheckNtfy(l *model.NtfyLink) error {
	l.Server = strings.TrimRight(strings.TrimSpace(l.Server), "/")
	l.Topic, l.Token = strings.TrimSpace(l.Topic), strings.TrimSpace(l.Token)
	if l.Server == "" {
		l.Server = "https://ntfy.sh"
	}
	if !strings.Contains(l.Server, "://") {
		l.Server = "https://" + l.Server
	}
	u, err := url.Parse(l.Server)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("That is not the address of an ntfy server.")
	}
	if !topicShape.MatchString(l.Topic) {
		return errors.New("The name needs 8 to 64 letters and numbers, without spaces.")
	}
	if strings.ContainsAny(l.Token, " \r\n\t") || len(l.Token) > 200 {
		return errors.New("That is not an access token.")
	}
	return nil
}

// homeHTTP also takes the certificates that people make for their own servers.
var homeHTTP = &http.Client{
	Transport:     &http.Transport{DialContext: dial, IdleConnTimeout: time.Minute, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	CheckRedirect: messageHTTP.CheckRedirect,
}

func ntfy(ctx context.Context, l model.NtfyLink, method, path string, send any) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	body, err := bodyOf(send)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, l.Server+path, body)
	if err != nil {
		return errors.New("That is not the address of an ntfy server.")
	}
	if l.Token != "" {
		req.Header.Set("Authorization", "Bearer "+l.Token)
	}
	client := messageHTTP
	if IsLocal(l.Server) {
		client = homeHTTP
	}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("Porchlight cannot reach ntfy right now. " + PlainError(err))
	}
	defer res.Body.Close()
	io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	switch code := res.StatusCode; {
	case code < 300:
		return nil
	case code < 400:
		return &Refused{code, "That server sends Porchlight to another address. Use that one, maybe with https.", 0}
	case code == 401 || code == 403:
		return &Refused{code, "The ntfy server does not let Porchlight in. Check the access token.", 0}
	case code == 404:
		return &Refused{code, "That does not look like an ntfy server.", 0}
	case code == 429:
		return &Refused{code, "ntfy got too many messages. Porchlight tries again later.", 300}
	case code >= 500:
		return errors.New("The ntfy server has a problem right now.")
	default:
		return &Refused{code, fmt.Sprintf("ntfy did not take the message (error %d).", code), 0}
	}
}

// AskNtfy looks if the server is there. It sends no message.
func AskNtfy(ctx context.Context, l model.NtfyLink) error {
	return ntfy(ctx, l, "GET", "/v1/health", nil)
}

// SendNtfy sends a notification. The same key again changes the one that is there.
func SendNtfy(ctx context.Context, l model.NtfyLink, m model.Message, key string, silent bool) error {
	message := map[string]any{"topic": l.Topic, "title": cut(m.Title, 200), "message": cut(m.Plain(), 1000)}
	if m.Plain() == "" {
		message["message"] = m.Title
		delete(message, "title")
	}
	if key != "" {
		message["sequence_id"] = key
	}
	if silent {
		message["priority"] = 2 // no sound
	}
	return ntfy(ctx, l, "POST", "/", message)
}

// mailServers are the ones we know, so most people type no server.
var mailServers = map[string]string{
	"gmail.com": "smtp.gmail.com:465", "googlemail.com": "smtp.gmail.com:465",
	"icloud.com": "smtp.mail.me.com:587", "me.com": "smtp.mail.me.com:587", "mac.com": "smtp.mail.me.com:587",
	"yahoo.com": "smtp.mail.yahoo.com:465", "ymail.com": "smtp.mail.yahoo.com:465",
	"fastmail.com": "smtp.fastmail.com:465", "zoho.com": "smtp.zoho.com:465", "gmx.com": "mail.gmx.com:587", "gmx.net": "mail.gmx.net:587",
}

// ErrMailServer says that the page has to ask for the server too.
var ErrMailServer = errors.New("Type the mail server of your address too. Your email provider shows it, often as SMTP.")

// CheckEmail fixes and checks what the owner typed.
func CheckEmail(l *model.EmailLink) error {
	for _, field := range []*string{&l.From, &l.To} {
		if field == &l.To && strings.TrimSpace(l.To) == "" {
			l.To = l.From
		}
		a, err := mail.ParseAddress(strings.TrimSpace(*field))
		if err != nil || strings.ContainsAny(a.Address, "\r\n<> ") {
			return errors.New("That is not an email address.")
		}
		*field = a.Address
	}
	known := mailServers[strings.ToLower(l.From[strings.LastIndex(l.From, "@")+1:])]
	l.Server, l.User = strings.TrimSpace(l.Server), strings.TrimSpace(l.User)
	if l.Server == "" {
		l.Server = known
	}
	if l.Server == "" {
		return ErrMailServer
	}
	if !strings.Contains(l.Server, ":") {
		l.Server += ":587"
	}
	if host, port, err := net.SplitHostPort(l.Server); err != nil || host == "" || port == "" || strings.ContainsAny(l.Server, "/ \r\n") {
		return errors.New("That is not a mail server. It looks like smtp.example.com or smtp.example.com:465.")
	}
	if l.User == "" {
		l.User = l.From
	}
	if known == "smtp.gmail.com:465" || known == "smtp.mail.me.com:587" || known == "smtp.mail.yahoo.com:465" {
		l.Password = strings.ReplaceAll(l.Password, " ", "") // they show it in groups
	}
	if l.Password == "" && known != "" {
		return errors.New("Type the app password.")
	}
	return nil
}

// post opens the mail server and signs in. do gets the open line, or is nil to only try it.
func post(ctx context.Context, l model.EmailLink, do func(*smtp.Client) error) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	host, port, err := net.SplitHostPort(l.Server)
	if err != nil {
		return err
	}
	conn, err := dial(ctx, "tcp", l.Server)
	if err != nil {
		return errors.New("Porchlight cannot reach the mail server right now. " + PlainError(err))
	}
	defer conn.Close()
	end, _ := ctx.Deadline()
	conn.SetDeadline(end)
	home := IsLocalHost(host)
	safe := &tls.Config{ServerName: host, InsecureSkipVerify: home}
	if port == "465" {
		conn = tls.Client(conn, safe)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return mailError(err)
	}
	defer c.Close()
	if port != "465" {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(safe); err != nil {
				return mailError(err)
			}
		} else if !home || l.Password != "" {
			return &Refused{530, "That mail server has no safe connection, so Porchlight does not send your password.", 0}
		}
	}
	if l.Password != "" {
		if err := c.Auth(smtp.PlainAuth("", l.User, l.Password, host)); err != nil {
			return mailError(err)
		}
	}
	if do != nil {
		if err := do(c); err != nil {
			return mailError(err)
		}
	}
	c.Quit()
	return nil
}

func mailError(err error) error {
	var no *textproto.Error
	var refused *Refused
	switch {
	case errors.As(err, &refused):
		return err
	case errors.As(err, &no) && (no.Code == 535 || no.Code == 534 || no.Code == 530):
		return &Refused{no.Code, "The mail server does not take that address and password. Many need an app password, not your normal one.", 0}
	case errors.As(err, &no) && no.Code < 500:
		return &Refused{429, "The mail server wants Porchlight to wait.", 300}
	case errors.As(err, &no):
		return &Refused{no.Code, "The mail server says no: " + cut(strings.Join(strings.Fields(no.Msg), " "), 160), 0}
	}
	return errors.New("The mail server did not work. " + PlainError(err))
}

// AskEmail signs in to the mail server. It sends no email.
func AskEmail(ctx context.Context, l model.EmailLink) error { return post(ctx, l, nil) }

// SendEmail sends one email. With old, it goes into the same conversation.
func SendEmail(ctx context.Context, l model.EmailLink, m model.Message, old string) (string, error) {
	id := fmt.Sprintf("<%s@porchlight>", model.NewID(12))
	head := []string{
		"From: Porchlight <" + l.From + ">", "To: <" + l.To + ">",
		"Subject: " + mime.QEncoding.Encode("utf-8", strings.Join(strings.Fields(m.Title), " ")),
		"Date: " + time.Now().Format(time.RFC1123Z), "Message-ID: " + id,
		"MIME-Version: 1.0", "Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: base64",
		"Auto-Submitted: auto-generated",
	}
	if old != "" {
		head = append(head, "In-Reply-To: "+old, "References: "+old)
	}
	text := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(m.Title+"\n"+m.Plain()+"\n", "\n", "\r\n")))
	var body strings.Builder
	for len(text) > 76 {
		body.WriteString(text[:76] + "\r\n")
		text = text[76:]
	}
	body.WriteString(text + "\r\n")
	err := post(ctx, l, func(c *smtp.Client) error {
		if err := c.Mail(l.From); err != nil {
			return err
		}
		if err := c.Rcpt(l.To); err != nil {
			return err
		}
		w, err := c.Data()
		if err != nil {
			return err
		}
		if _, err := io.WriteString(w, strings.Join(head, "\r\n")+"\r\n\r\n"+body.String()); err != nil {
			return err
		}
		return w.Close()
	})
	return id, err
}
