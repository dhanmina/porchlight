package app

import (
	"strings"
	"testing"
	"time"
)

// After a power cut everything starts together. What only needs longer is not down.
func TestAfterAPowerCut(t *testing.T) {
	h := newHouse(t)
	h.pass(5 * time.Minute)
	for _, id := range []string{"media", "jelly", "site"} {
		h.fail[id] = true
	}
	h.start()
	h.app.waking = wakingUntil(40*time.Second, h.now)
	h.pass(3 * time.Minute)
	if len(h.phone.messages) != 0 {
		t.Fatal(h.phone.messages)
	}
	// Two of them are ready now. The third one really does not start.
	h.fail["media"], h.fail["jelly"] = false, false
	h.pass(4 * time.Minute)
	if len(h.phone.messages) != 1 || !strings.Contains(h.phone.messages[0], "example.com is down") {
		t.Fatal(h.phone.messages)
	}
}

// What worked already and breaks again is down, also in the first minutes.
func TestBreaksWhileWaking(t *testing.T) {
	h := newHouse(t)
	h.app.waking = wakingUntil(10*time.Second, h.now)
	h.pass(time.Minute)
	h.fail["site"] = true
	h.pass(2 * time.Minute)
	if len(h.phone.messages) != 1 {
		t.Fatal(h.phone.messages)
	}
}

func TestWakingUntil(t *testing.T) {
	now := time.Now()
	for up, want := range map[time.Duration]time.Duration{0: 0, 20 * time.Second: wakes - 20*time.Second, wakes: 0, time.Hour: 0} {
		got := wakingUntil(up, now)
		if want == 0 && !got.IsZero() || want != 0 && got.Sub(now) != want {
			t.Fatal(up, got.Sub(now))
		}
	}
}

func TestOnlyOnePorchlight(t *testing.T) {
	dir, normal := t.TempDir(), lockWait
	lockWait = 300 * time.Millisecond
	defer func() { lockWait = normal }()
	leave, err := onlyOne(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := onlyOne(dir); err == nil || !strings.Contains(err.Error(), "Another Porchlight") {
		t.Fatal(err)
	}
	leave()
	leave, err = onlyOne(dir)
	if err != nil {
		t.Fatal(err)
	}
	leave()
}
