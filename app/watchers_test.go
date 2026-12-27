package app

import (
	"testing"
	"time"

	"github.com/dhanmina/porchlight/model"
)

func TestWhoWatchesPorchlight(t *testing.T) {
	h := newHouse(t)
	h.app.settings.Telegram = model.TelegramLink{Bot: "bot", Chat: 55}
	b := openBrowser(t, h.app)
	names := func() (list []string) {
		h.app.mu.Lock()
		defer h.app.mu.Unlock()
		for _, w := range h.app.watchers(time.Now()) {
			list = append(list, w.Name)
		}
		return list
	}
	// Someone who only opens the address, with a wrong chat or a strange name, does not count.
	for _, q := range []string{"", "?watch=OpenWrt", "?watch=OpenWrt&chat=56", "?watch=%3Cb%3E&chat=55"} {
		b.call("GET", "/healthz"+q, nil, 200)
	}
	if n := names(); len(n) != 0 {
		t.Fatal("nobody watches yet, got", n)
	}
	b.call("GET", "/healthz?watch=OpenWrt&chat=55", nil, 200)
	b.call("GET", "/healthz?watch=nas&chat=55", nil, 200)
	if n := names(); len(n) != 2 || n[0] != "OpenWrt" {
		t.Fatal("want OpenWrt and nas, got", n)
	}
	_, saved, _, err := h.app.files.Load()
	if err != nil || saved.Watchers["OpenWrt"] == 0 {
		t.Fatal("a restart would forget who watches:", err)
	}
	b.call("GET", "/healthz?watch=nas&chat=55&gone=1", nil, 200)
	if n := names(); len(n) != 1 || n[0] != "OpenWrt" {
		t.Fatal("nas is gone, got", n)
	}

	was := started
	defer func() { started = was }()
	later := time.Now().Add(5 * time.Minute)
	started = later.Add(-time.Minute)
	if h.app.watchers(later)[0].Stopped {
		t.Fatal("Porchlight just started, so the device had no time to ask yet")
	}
	started = later.Add(-time.Hour)
	if !h.app.watchers(later)[0].Stopped {
		t.Fatal("it was silent for 5 minutes")
	}
}
