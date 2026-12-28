package logs

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func pretend(t *testing.T) (*bytes.Buffer, *time.Time) {
	var b bytes.Buffer
	at := time.Date(2026, 12, 28, 15, 58, 2, 0, time.UTC)
	oldOut, oldNow := out, now
	out, now = &b, func() time.Time { return at }
	clear(again)
	last = nil
	t.Cleanup(func() { out, now = oldOut, oldNow; Hide() })
	return &b, &at
}

func TestSameLineOnce(t *testing.T) {
	b, at := pretend(t)
	for i := range 500 {
		Warn("telegram", "could not send", fmt.Errorf("no answer after %d ms", i))
		*at = at.Add(time.Second)
	}
	if n := strings.Count(b.String(), "\n"); n != 1 {
		t.Fatal(n, "lines")
	}
	*at = at.Add(time.Hour)
	Warn("telegram", "could not send", errors.New("no answer after 7 ms"))
	if !strings.Contains(b.String(), "(499 more since 15:58)") {
		t.Fatal(b.String())
	}
	if want := "2026-12-28 15:58:02 warning telegram could not send: no answer after 0 ms\n"; !strings.HasPrefix(b.String(), want) {
		t.Fatal(b.String())
	}
}

func TestNoSecrets(t *testing.T) {
	b, _ := pretend(t)
	Hide("blue mango tree", "abc")
	for _, bad := range []string{
		`Post "https://api.telegram.org/bot123456789:AAHsecretsecretsecretsecret/sendMessage": dial tcp`,
		"https://discord.com/api/webhooks/123/SECRETsecret failed",
		"GET /script/secretsecret0123",
		"http://me:secret@10.0.0.1/ says no",
		"Authorization: Bearer secretkey",
		"header PVEAPIToken=porchlight@pve!look=secret-1234 was wrong",
		"it was blue mango tree",
	} {
		Error("test", bad, nil)
	}
	if s := b.String(); strings.Contains(strings.ToLower(s), "secret") || strings.Contains(s, "mango") {
		t.Fatal(s)
	}
}

func TestStrangeLines(t *testing.T) {
	b, _ := pretend(t)
	Warn("server", "a\nb\x1b[31mred\r"+strings.Repeat("é", 5000), nil)
	if s := b.String(); strings.Count(s, "\n") != 1 || strings.Contains(s, "\x1b") || len(s) > 700 {
		t.Fatalf("%q", s)
	}
	for i := range 3000 {
		Warn("x"+strings.Repeat("y", i), "z", nil)
	}
	if len(again) > most || len(last) > keeps {
		t.Fatal(len(again), len(last))
	}
}
