package model

import (
	"encoding/json"
	"testing"
	"time"
)

func TestStrangeAutoBackup(t *testing.T) {
	s := NormalSettings()
	if err := json.Unmarshal([]byte(`{"autoBackup":{"to":["ntfy","telegram","x"],"every":"second","sent":{"telegram":null,"x":{"at":5}}}}`), &s); err != nil {
		t.Fatal(err)
	}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if b := s.AutoBackup; len(b.To) != 1 || len(b.Sent) != 0 || b.Every != EveryWeek || len(b.Due(5, time.Now())) != 1 {
		t.Fatal(b)
	}
}
