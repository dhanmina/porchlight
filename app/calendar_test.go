package app

import (
	"testing"
	"time"
)

// Summer time, a new year and a leap day must not make a message, and an outage over that
// hour keeps its real length.
func TestStrangeDays(t *testing.T) {
	for zone, at := range map[string]time.Time{
		"Europe/Berlin":     time.Date(2026, 3, 29, 0, 30, 0, 0, time.UTC), // 2 AM does not exist
		"America/New_York":  time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC), // 1 AM comes twice
		"Asia/Manila":       time.Date(2026, 12, 31, 15, 30, 0, 0, time.UTC),
		"Pacific/Apia":      time.Date(2028, 2, 28, 10, 30, 0, 0, time.UTC),
		"Australia/Lord_Ho": time.Date(2026, 4, 4, 14, 30, 0, 0, time.UTC), // no such zone
	} {
		h := newHouse(t)
		h.app.settings.Zone = zone
		h.now = at.Add(-20 * time.Minute)
		h.pass(20 * time.Minute)
		h.fail["site"] = true
		h.pass(50 * time.Minute)
		h.fail["site"] = false
		h.pass(2 * time.Hour)
		h.want(1, "example.com is working again", "It was down for 50 minutes")
	}
}
