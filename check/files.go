package check

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/smtp"
	"net/textproto"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/model"
)

// Sending a file is slower than a message, and a home connection can need many minutes for it.
// So there is no limit for the whole file, only for the time in which nothing moves.
var (
	fileStuck = 5 * time.Minute // some megabytes wait inside the computer after we gave the last part
	fileTakes = 2 * time.Hour
)

// Each way takes files only up to a size. A mail server says its own limit.
const (
	TelegramFile = 49 << 20
	DiscordFile  = 10<<20 - 64<<10
	mailFile     = 25 << 20 // the whole email, when the server says nothing
)

// TooBig means that a smaller file may still fit.
type TooBig struct{ Most int64 }

func (e *TooBig) Error() string {
	return fmt.Sprintf("The file is too big. It can have %d MB there.", max(1, e.Most>>20))
}

var errStuck = errors.New("The connection got stuck in the middle of the file.")

// moving stops the work when no bytes move for a while.
type moving struct {
	from  io.Reader
	timer *time.Timer
}

func (m *moving) Read(p []byte) (int, error) {
	n, err := m.from.Read(p)
	m.timer.Reset(fileStuck)
	return n, err
}

func startMoving(ctx context.Context, from io.Reader) (context.Context, *moving, func()) {
	ctx, cancel := context.WithTimeout(ctx, fileTakes)
	timer := time.AfterFunc(fileStuck, cancel)
	return ctx, &moving{from, timer}, func() { timer.Stop(); cancel() }
}

// upload posts a form with one file in it, without reading the file into the memory.
func upload(ctx context.Context, address string, fields [][2]string, fileField, path string) (int, []byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return 0, nil, err
	}
	var frame bytes.Buffer
	form := multipart.NewWriter(&frame)
	for _, f := range fields {
		form.WriteField(f[0], f[1])
	}
	if _, err := form.CreateFormFile(fileField, filepath.Base(path)); err != nil {
		return 0, nil, err
	}
	head := bytes.Clone(frame.Bytes())
	frame.Reset()
	form.Close()
	tail := frame.Bytes()

	ctx, body, stop := startMoving(ctx, io.MultiReader(bytes.NewReader(head), file, bytes.NewReader(tail)))
	defer stop()
	req, err := http.NewRequestWithContext(ctx, "POST", address, body)
	if err != nil {
		return 0, nil, errors.New("That address does not work.")
	}
	req.ContentLength = int64(len(head)) + info.Size() + int64(len(tail))
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("User-Agent", "Porchlight")
	res, err := messageHTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, errStuck
		}
		return 0, nil, errors.New(serviceError(err)) // without the address, it has the token in it
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, data, err
}

// arrived compares the size that the other side has with ours.
func arrived(path string, there int64) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if there != info.Size() {
		return errors.New("The file did not arrive whole.")
	}
	return nil
}

// fits tells before the way there if a file is too big.
func fits(path string, most int64) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() > most {
		return &TooBig{most}
	}
	return nil
}

func SendTelegramFile(ctx context.Context, token string, chat int64, m model.Message, path string) error {
	if err := fits(path, TelegramFile); err != nil {
		return err
	}
	code, data, err := upload(ctx, TelegramAPI+"/bot"+token+"/sendDocument", [][2]string{
		{"chat_id", strconv.FormatInt(chat, 10)}, {"caption", m.HTML()}, {"parse_mode", "HTML"},
		{"disable_notification", "true"}, {"disable_content_type_detection", "true"},
	}, "document", path)
	if err != nil {
		return errors.New("Porchlight could not send the file to Telegram. " + err.Error())
	}
	if code == http.StatusRequestEntityTooLarge {
		return &TooBig{TelegramFile}
	}
	var sent struct {
		Document struct {
			Size int64 `json:"file_size"`
		}
	}
	if err := telegramAnswer(code, data, &sent); err != nil {
		return err
	}
	return arrived(path, sent.Document.Size)
}

func SendDiscordFile(ctx context.Context, hook string, m model.Message, path string) error {
	if err := fits(path, DiscordFile); err != nil {
		return err
	}
	about, err := json.Marshal(map[string]any{"content": cut(m.Markdown(), 1900), "flags": discordNoPreview | discordSilent, "allowed_mentions": map[string]any{"parse": []string{}}})
	if err != nil {
		return err
	}
	code, data, err := upload(ctx, DiscordAPI+"/api/v10/webhooks/"+hook+"?wait=true", [][2]string{{"payload_json", string(about)}}, "files[0]", path)
	if err != nil {
		return errors.New("Porchlight could not send the file to Discord. " + err.Error())
	}
	if code == http.StatusRequestEntityTooLarge {
		return &TooBig{DiscordFile}
	}
	var sent struct{ Attachments []struct{ Size int64 } }
	if err := discordAnswer(code, data, &sent); err != nil {
		return err
	}
	if len(sent.Attachments) != 1 {
		return errors.New("The file did not arrive.")
	}
	return arrived(path, sent.Attachments[0].Size)
}

// mailLine is how long a line of a file in an email is. 57 bytes are 76 letters.
const mailLine = 57

// mailSize is how big a file gets inside an email, with the text around it.
func mailSize(size int64) int64 { return (size+mailLine-1)/mailLine*78 + 4096 }

// MailFile is the biggest file that fits into an email of this size.
func MailFile(most int64) int64 { return max(0, (most-4096)/78*mailLine) }

// fullBox is how mail servers say that nothing fits any more. A smaller file does not help then.
var fullBox = regexp.MustCompile(`(?i)5\.2\.2|full|quota`)

// SendEmailFile also gives the biggest file that this server takes, or 0 when it did not say.
func SendEmailFile(ctx context.Context, l model.EmailLink, m model.Message, path string) (most int64, err error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return 0, err
	}
	ctx, body, stop := startMoving(ctx, file)
	defer stop()
	var big *TooBig
	err = postFor(ctx, l, func(c *smtp.Client) error {
		whole := int64(mailFile)
		if ok, words := c.Extension("SIZE"); ok {
			if n, err := strconv.ParseInt(strings.TrimSpace(words), 10, 64); err == nil && n > 0 {
				whole = n
			}
		}
		most = MailFile(whole)
		if mailSize(info.Size()) > whole {
			big = &TooBig{most}
			return big
		}
		return writeMail(c, l, m, filepath.Base(path), body)
	})
	if big != nil {
		return most, big
	}
	var no *Refused
	if errors.As(err, &no) && no.Code == 552 && !fullBox.MatchString(no.Text) { // too big after all
		most = info.Size() / 2
		return most, &TooBig{most}
	}
	if err != nil && ctx.Err() != nil {
		return most, errors.New("Porchlight could not send the file by email. " + errStuck.Error())
	}
	return most, err
}

func writeMail(c *smtp.Client, l model.EmailLink, m model.Message, name string, file io.Reader) error {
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
	parts := multipart.NewWriter(w)
	head := append(mailHead(l, m, newMailID()), "Content-Type: multipart/mixed; boundary="+parts.Boundary())
	if _, err := io.WriteString(w, strings.Join(head, "\r\n")+"\r\n\r\n"); err != nil {
		return err
	}
	text, err := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/plain; charset=utf-8"}, "Content-Transfer-Encoding": {"base64"}})
	if err != nil {
		return err
	}
	if err := writeLines(text, strings.NewReader(mailText(m))); err != nil {
		return err
	}
	part, err := parts.CreatePart(textproto.MIMEHeader{
		"Content-Type": {"application/octet-stream"}, "Content-Transfer-Encoding": {"base64"},
		"Content-Disposition": {`attachment; filename="` + name + `"`},
	})
	if err != nil {
		return err
	}
	if err := writeLines(part, file); err != nil {
		return err
	}
	if err := parts.Close(); err != nil {
		return err
	}
	return w.Close()
}

// writeLines writes base64 in lines, because mail servers do not take long ones.
func writeLines(to io.Writer, from io.Reader) error {
	raw := make([]byte, mailLine*512)
	line := make([]byte, 0, len(raw)/mailLine*78)
	for {
		n, err := io.ReadFull(from, raw)
		line = line[:0]
		for i := 0; i < n; i += mailLine {
			line = base64.StdEncoding.AppendEncode(line, raw[i:min(i+mailLine, n)])
			line = append(line, "\r\n"...)
		}
		if _, err := to.Write(line); err != nil {
			return err
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
