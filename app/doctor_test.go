package app

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

func TestLeaks(t *testing.T) {
	day := func(change func(i int, b *body)) []body {
		list := make([]body, leakHours)
		for i := range list {
			list[i] = body{memory: 10, files: 20, parts: 30}
			change(i, &list[i])
		}
		return list
	}
	for want, list := range map[string][]body{
		"":              day(func(i int, b *body) { b.memory += float64(i % 7 * 10) }), // up and down
		"memory":        day(func(i int, b *body) { b.memory += float64(3 * i) }),
		"open files":    day(func(i int, b *body) { b.files += 5 * i }),
		"parts at work": day(func(i int, b *body) { b.parts += 4 * i }),
	} {
		if got := leaks(list); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
	if got := leaks(day(func(i int, b *body) { b.memory += float64(i) })); got != "" {
		t.Error("a bit more is no leak")
	}
}

// Somebody may put the details on GitHub, so nothing private is in them.
func TestDetailsHaveNothingPrivate(t *testing.T) {
	h := newHouse(t)
	h.app.secrets.Telegram = "123456789:AAHsecretsecretsecretsecret"
	h.app.settings.Telegram.Bot = "family_home_bot"
	h.app.secrets.Email = model.EmailLink{From: "me@family.example", To: "you@family.example", User: "familyuser", Password: "secretsecret"}
	h.app.files.SaveSecrets(h.app.secrets)
	logs.Warn("messages", "could not send to Jellyfin at http://10.0.0.5, 2001:db8:1:2::5, me@family.example with bot123456789:AAHsecretsecretsecretsecret and secretsecret", nil)
	out, err := h.app.details(nil, httptest.NewRequest("GET", "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	text := out.(map[string]string)["text"]
	for _, private := range []string{"Jellyfin", "10.0.0.5", "2001:db8", "family", "secret", "example.com"} {
		if strings.Contains(text, private) {
			t.Errorf("%q is in it:\n%s", private, text)
		}
	}
	if !strings.Contains(text, "could not send to thing") || !strings.Contains(text, "Things, website: 2") {
		t.Error(text)
	}
}
