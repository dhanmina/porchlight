package check

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/model"
)

var fileWords = model.Message{Title: "Weekly backup of <media>", Lines: []string{"@everyone *look*"}}

func someFile(t *testing.T, size int) (string, []byte) {
	path := filepath.Join(t.TempDir(), "porchlight-media.backup")
	data := bytes.Repeat([]byte("0123456789abcdef!"), size/17+1)[:size]
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, data
}

// service is a pretend Telegram or Discord. answer gets the size that arrived.
func service(t *testing.T, want []byte, answer func(w http.ResponseWriter, size int)) *[]string {
	var said []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts, err := r.MultipartReader()
		if err != nil {
			t.Error(err)
			return
		}
		size := 0
		for {
			part, err := parts.NextPart()
			if err != nil {
				break
			}
			data, _ := io.ReadAll(part)
			if part.FileName() != "" {
				size = len(data)
				if !bytes.Equal(data, want) {
					t.Error("another file arrived")
				}
				said = append(said, part.FormName()+"="+part.FileName())
				continue
			}
			said = append(said, part.FormName()+"="+string(data))
		}
		answer(w, size)
	}))
	t.Cleanup(server.Close)
	oldT, oldD := TelegramAPI, DiscordAPI
	TelegramAPI, DiscordAPI = server.URL, server.URL
	t.Cleanup(func() { TelegramAPI, DiscordAPI = oldT, oldD })
	return &said
}

func TestFileToTelegramAndDiscord(t *testing.T) {
	path, data := someFile(t, 300_000)
	telegram := func() error { return SendTelegramFile(context.Background(), "1:secret", 7, fileWords, path) }
	discord := func() error { return SendDiscordFile(context.Background(), "123/secret", fileWords, path) }
	for name, one := range map[string]struct {
		send func() error
		yes  string
	}{
		"telegram": {telegram, `{"ok":true,"result":{"document":{"file_size":%d}}}`},
		"discord":  {discord, `{"id":"1","attachments":[{"size":%d}]}`},
	} {
		said := service(t, data, func(w http.ResponseWriter, size int) { fmt.Fprintf(w, one.yes, size) })
		if err := one.send(); err != nil {
			t.Fatal(name, err)
		}
		all := strings.Join(*said, "\n")
		if !strings.Contains(all, "porchlight-media.backup") || name == "telegram" && !strings.Contains(all, "&lt;media&gt;") || name == "discord" && !strings.Contains(all, `"parse":[]`) {
			t.Fatal(name, all)
		}
		service(t, data, func(w http.ResponseWriter, size int) { fmt.Fprintf(w, one.yes, size-1) })
		if err := one.send(); err == nil {
			t.Fatal(name, "did not see that a part is missing")
		}
		var big *TooBig
		service(t, data, func(w http.ResponseWriter, size int) { w.WriteHeader(413) })
		if err := one.send(); !errors.As(err, &big) {
			t.Fatal(name, err)
		}
		var no *Refused
		service(t, data, func(w http.ResponseWriter, size int) { w.WriteHeader(403); w.Write([]byte(`{"ok":false}`)) })
		if err := one.send(); !errors.As(err, &no) || no.After != 0 {
			t.Fatal(name, err)
		}
	}
	TelegramAPI, DiscordAPI = "http://127.0.0.1:1", "http://127.0.0.1:1"
	for _, err := range []error{telegram(), discord()} {
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal(err)
		}
	}
}

// A home connection may need an hour. That is fine as long as something moves.
func TestSlowAndStuck(t *testing.T) {
	was := fileStuck
	defer func() { fileStuck = was }()
	fileStuck = 900 * time.Millisecond
	path, _ := someFile(t, 28<<20)
	stuck, over := false, make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		size, buffer := 0, make([]byte, 1<<20)
		for {
			n, err := io.ReadFull(r.Body, buffer)
			size += n
			if err != nil {
				break
			}
			if stuck {
				<-over // a server that hangs does not see that we left
				return
			}
			time.Sleep(80 * time.Millisecond)
		}
		fmt.Fprint(w, `{"ok":true,"result":{"document":{"file_size":29360128}}}`)
	}))
	defer server.Close()
	defer close(over)
	was2 := TelegramAPI
	defer func() { TelegramAPI = was2 }()
	TelegramAPI = server.URL
	begin := time.Now()
	if err := SendTelegramFile(context.Background(), "1:x", 7, fileWords, path); err != nil || time.Since(begin) < 2*fileStuck {
		t.Fatal(err, time.Since(begin))
	}
	stuck = true
	if err := SendTelegramFile(context.Background(), "1:x", 7, fileWords, path); err == nil || !strings.Contains(err.Error(), "stuck") {
		t.Fatal(err)
	}
}

// mailServer is a pretend one at home, with a limit for the size and an answer for the email.
func mailServer(t *testing.T, limit int, answer string) (address string, got *string) {
	door, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { door.Close() })
	got = new(string)
	go func() {
		for {
			conn, err := door.Accept()
			if err != nil {
				return
			}
			in := bufio.NewReader(conn)
			say := func(text string) { io.WriteString(conn, text+"\r\n") }
			say("220 hello")
			for {
				line, err := in.ReadString('\n')
				if err != nil {
					break
				}
				switch word := strings.ToUpper(strings.Fields(line + " x")[0]); word {
				case "EHLO":
					if limit > 0 {
						say("250-here")
						say(fmt.Sprintf("250 SIZE %d", limit))
					} else {
						say("250 here")
					}
				case "DATA":
					say("354 go")
					var all strings.Builder
					for {
						line, err := in.ReadString('\n')
						if err != nil || line == ".\r\n" {
							break
						}
						if len(line) > 200 {
							t.Error("a line is too long")
						}
						all.WriteString(line)
					}
					*got = all.String()
					say(answer)
				case "QUIT":
					say("221 bye")
				default:
					say("250 ok")
				}
			}
			conn.Close()
		}
	}()
	return door.Addr().String(), got
}

func TestFileByEmail(t *testing.T) {
	for _, size := range []int{0, 1, 57, 58, 57 * 512, 57*512 + 1, 400_000} {
		path, data := someFile(t, size)
		server, got := mailServer(t, 0, "250 ok")
		link := model.EmailLink{From: "me@example.com", To: "you@example.com", Server: server}
		if _, err := SendEmailFile(context.Background(), link, fileWords, path); err != nil {
			t.Fatal(size, err)
		}
		m, err := mail.ReadMessage(strings.NewReader(*got))
		if err != nil {
			t.Fatal(err)
		}
		_, about, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
		if err != nil {
			t.Fatal(err)
		}
		parts := multipart.NewReader(m.Body, about["boundary"])
		text, _ := parts.NextPart()
		words, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, text))
		if !strings.Contains(string(words), "Weekly backup of <media>") {
			t.Fatal(string(words))
		}
		file, err := parts.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		back, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, file))
		if err != nil || !bytes.Equal(back, data) || file.FileName() != "porchlight-media.backup" {
			t.Fatal(size, len(back), err, file.FileName())
		}
		if real := int64(len(*got)); real > mailSize(int64(size)) {
			t.Fatal("it is bigger than we think:", real, mailSize(int64(size)))
		}
	}
	path, _ := someFile(t, 400_000)
	send := func(limit int, answer string) error {
		server, got := mailServer(t, limit, answer)
		_, err := SendEmailFile(context.Background(), model.EmailLink{From: "me@example.com", To: "me@example.com", Server: server}, fileWords, path)
		if limit > 0 && *got != "" {
			t.Fatal("it sent it anyway")
		}
		return err
	}
	var big *TooBig
	if err := send(300_000, ""); !errors.As(err, &big) || big.Most > 300_000 || big.Most < 200_000 {
		t.Fatal(err)
	}
	if err := send(0, "552 5.3.4 Message size exceeds limit"); !errors.As(err, &big) {
		t.Fatal(err)
	}
	var no *Refused
	if err := send(0, "552 5.2.2 Mailbox full"); !errors.As(err, &no) || !strings.Contains(err.Error(), "full") {
		t.Fatal(err)
	}
}
