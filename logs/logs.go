// Package logs writes what happens, for people who look for a mistake. The same line again
// and again is written once, and a secret never gets in.
package logs

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	info    = "info"
	warning = "warning"
	failure = "error"

	keeps  = 200       // lines in memory, for "Copy details"
	repeat = time.Hour // the same line comes back at most this often
	most   = 500       // different lines that we count at once
	widest = 600       // letters of one line
	shape  = "2006-01-02 15:04:05"
)

type seen struct {
	at   time.Time
	more int // since then, not written
}

var (
	mu      sync.Mutex
	out     io.Writer = os.Stderr
	now               = time.Now
	last    []string
	again   = map[string]*seen{}
	secrets []string
	broken  int
)

// Info is for what is normal, like a start.
func Info(part, words string) { write(info, part, words) }

// Warn is for what goes on by itself, like a message that is sent again later.
func Warn(part, words string, err error) { write(warning, part, with(words, err)) }

// Error is for what the owner loses, like a setting that was not saved.
func Error(part, words string, err error) { write(failure, part, with(words, err)) }

func with(words string, err error) string {
	if err == nil {
		return words
	}
	return words + ": " + err.Error()
}

var (
	number = regexp.MustCompile(`\d+`)
	hidden = []*regexp.Regexp{
		regexp.MustCompile(`\d{6,}:[A-Za-z0-9_-]{20,}`),               // a bot
		regexp.MustCompile(`(/script/|/webhooks/\d+/)[A-Za-z0-9_-]+`), // a server, a Discord channel
		regexp.MustCompile(`(://)[^/@\s]+@`),                          // a name and password in an address
		regexp.MustCompile(`(?i)((?:bearer|pveapitoken=\S+?=|token=|key=|password=)\s*)[^\s"'&]+`),
	}
)

// Hide keeps these words out of the log. Short ones could be anything, so they stay.
func Hide(words ...string) {
	mu.Lock()
	defer mu.Unlock()
	secrets = secrets[:0]
	for _, w := range words {
		if len(w) >= 6 {
			secrets = append(secrets, w, "***")
		}
	}
}

// To changes where the lines go.
func To(w io.Writer) {
	mu.Lock()
	defer mu.Unlock()
	out = w
}

// In writes the times like the clock of the owner.
func In(zone *time.Location) {
	mu.Lock()
	defer mu.Unlock()
	now = func() time.Time { return time.Now().In(zone) }
}

func clean(line string) string {
	line = strings.NewReplacer(secrets...).Replace(line)
	for _, h := range hidden {
		line = h.ReplaceAllString(line, "$1***")
	}
	// One thing is one line, also when a server sends something strange.
	line = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r >= 0x80 && r < 0xa0 {
			return ' '
		}
		return r
	}, line)
	if len(line) > widest {
		line = strings.ToValidUTF8(line[:widest], "") + "..."
	}
	return strings.TrimSpace(line)
}

func write(level, part, words string) {
	mu.Lock()
	defer mu.Unlock()
	if level == failure {
		broken++
	}
	words = clean(words)
	t := now()
	if level != info {
		// Numbers change, but it is still the same mistake.
		key := part + " " + number.ReplaceAllString(words, "#")
		s := again[key]
		if s != nil && t.Sub(s.at) < repeat && t.Sub(s.at) >= 0 {
			s.more++
			return
		}
		if s != nil && s.more > 0 {
			words += fmt.Sprintf(" (%d more since %s)", s.more, s.at.Format("15:04"))
		}
		if s == nil && len(again) >= most {
			clear(again)
		}
		again[key] = &seen{at: t}
	}
	line := fmt.Sprintf("%s %-7s %-8s %s", t.Format(shape), level, part, words)
	if last = append(last, line); len(last) > keeps {
		last = append(last[:0], last[len(last)-keeps:]...)
	}
	fmt.Fprintln(out, line)
}

// Errors is how many there were since the last time that somebody asked.
func Errors() int {
	mu.Lock()
	defer mu.Unlock()
	n := broken
	broken = 0
	return n
}

// Last gives the newest lines.
func Last(n int) []string {
	mu.Lock()
	defer mu.Unlock()
	return append([]string(nil), last[max(0, len(last)-n):]...)
}

// Old takes the lines of Go's own log, like the ones of its web server.
func Old(part string) *log.Logger { return log.New(old(part), "", 0) }

type old string

func (o old) Write(data []byte) (int, error) {
	first, _, _ := bytes.Cut(data, []byte("\n"))
	Warn(string(o), string(first), nil)
	return len(data), nil
}
