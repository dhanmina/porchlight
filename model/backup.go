package model

import (
	"maps"
	"slices"
	"time"
)

// AutoBackup is a backup that Porchlight sends by itself.
type AutoBackup struct {
	To    []string               `json:"to"`
	Every string                 `json:"every"`
	Weak  bool                   `json:"weak,omitempty"` // the password is not strong enough for it
	Sent  map[string]*SentBackup `json:"sent"`           // for each way
}

const (
	EveryWeek  = "week"
	EveryMonth = "month"
)

// SentBackup is how it goes with one way.
type SentBackup struct {
	At   int64 `json:"at,omitempty"` // the last one that arrived
	Size int64 `json:"size,omitempty"`
	Less int   `json:"less,omitempty"` // what is not in it, see store.CopyTo

	Now    bool   `json:"now,omitempty"`    // do not wait for the next one
	Error  string `json:"error,omitempty"`  // why the last try did not work
	Since  int64  `json:"since,omitempty"`  // and since when it does not
	Retry  int64  `json:"retry,omitempty"`  // not before this
	Refuse bool   `json:"refuse,omitempty"` // trying again does not help, the owner has to do something
}

// Next is when the next one goes out. Everybody has an own minute between 2:00 and 4:00, so
// not every Porchlight in the world sends at the same time.
func (b AutoBackup) Next(way string, minute int, now time.Time) time.Time {
	sent := b.Sent[way]
	if sent == nil {
		return now
	}
	next, last := now, time.Unix(sent.At, 0).In(now.Location())
	// A last one from tomorrow means that the clock was wrong.
	if !sent.Now && sent.At != 0 && last.Before(now.AddDate(0, 0, 1)) {
		day := last.AddDate(0, 0, 7)
		if b.Every == EveryMonth {
			day = last.AddDate(0, 1, 0)
			if day.Day() != last.Day() { // January 31 becomes the last day of February
				day = day.AddDate(0, 0, -day.Day())
			}
		}
		next = time.Date(day.Year(), day.Month(), day.Day(), 2, minute, 0, 0, now.Location())
	}
	if retry := time.Unix(sent.Retry, 0); retry.After(next) && retry.Before(now.AddDate(0, 0, 2)) {
		return retry.In(now.Location())
	}
	return next
}

// Due lists the ways that get one now.
func (b AutoBackup) Due(minute int, now time.Time) []string {
	return slices.DeleteFunc(slices.Clone(b.To), func(way string) bool { return b.Next(way, minute, now).After(now) })
}

// Of gives what we know about one way, to change it.
func (b *AutoBackup) Of(way string) *SentBackup {
	if b.Sent == nil {
		b.Sent = map[string]*SentBackup{}
	}
	if b.Sent[way] == nil {
		b.Sent[way] = &SentBackup{}
	}
	return b.Sent[way]
}

// Again sends to every way right away, also when it just did not work.
func (b *AutoBackup) Again() {
	for _, way := range b.To {
		sent := b.Of(way)
		sent.Now, sent.Retry = true, 0
	}
}

// Move is what still has to come over from the old server. It is empty bit by bit.
type Move struct {
	From     int64    `json:"from"`               // when the backup was made
	Scripts  []string `json:"scripts,omitempty"`  // things that sent their numbers there, and not here yet
	Watchers []string `json:"watchers,omitempty"` // devices that watched it, and do not watch us yet
	OldOff   bool     `json:"oldOff,omitempty"`   // the owner says that the old Porchlight is off
}

// clean leaves out what this version cannot use. It comes from a file, so it can say anything.
func (b *AutoBackup) clean() {
	if b.Every != EveryMonth {
		b.Every = EveryWeek
	}
	known := func(way string) bool { return way == Telegram || way == Email || way == Discord }
	b.To = slices.DeleteFunc(b.To, func(way string) bool { return !known(way) })
	if b.To == nil {
		b.To = []string{} // the page goes through it
	}
	maps.DeleteFunc(b.Sent, func(way string, sent *SentBackup) bool { return sent == nil || !slices.Contains(b.To, way) })
}
