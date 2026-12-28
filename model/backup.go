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
	Day   int                    `json:"day"` // Monday is 1 and Sunday 7, or a day of the month up to 28
	Hour  int                    `json:"hour"`
	Weak  bool                   `json:"weak,omitempty"`  // the password is too easy to guess for it
	Whole int64                  `json:"whole,omitempty"` // how big the last one with everything was
	Sent  map[string]*SentBackup `json:"sent"`            // for each way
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

	Most int64 `json:"most,omitempty"` // the biggest file that fits there
	Told bool  `json:"told,omitempty"` // the owner knows that it gets too big
	Word bool  `json:"word,omitempty"` // the next one opens with a new password

	Now    bool   `json:"now,omitempty"`    // do not wait for the next one
	Error  string `json:"error,omitempty"`  // why the last try did not work
	Since  int64  `json:"since,omitempty"`  // and since when it does not
	Retry  int64  `json:"retry,omitempty"`  // not before this
	Refuse bool   `json:"refuse,omitempty"` // trying again does not help, the owner has to do something
}

// Next is when the next one goes out. The minute is different for everybody, so not every
// Porchlight in the world sends at the same time.
func (b AutoBackup) Next(way string, minute int, now time.Time) time.Time {
	sent := b.Sent[way]
	if sent == nil {
		return now
	}
	next, last := now, time.Unix(sent.At, 0).In(now.Location())
	// A last one from tomorrow means that the clock was wrong.
	if !sent.Now && sent.At != 0 && last.Before(now.AddDate(0, 0, 1)) {
		// Never two within a day, like when it is turned on in the evening before.
		for day := 0; ; day++ {
			next = time.Date(last.Year(), last.Month(), last.Day()+day, b.Hour, minute, 0, 0, now.Location())
			if b.isDay(next) && next.Sub(last) > 23*time.Hour {
				break
			}
		}
	}
	if retry := time.Unix(sent.Retry, 0); retry.After(next) && retry.Before(now.AddDate(0, 0, 2)) {
		return retry.In(now.Location())
	}
	return next
}

func (b AutoBackup) isDay(t time.Time) bool {
	if b.Every == EveryMonth {
		return t.Day() == b.Day
	}
	return weekday(t) == b.Day
}

func weekday(t time.Time) int { return (int(t.Weekday())+6)%7 + 1 }

// NormalDay is the day of today, so somebody who chooses nothing gets something that makes sense.
func NormalDay(every string, today time.Time) int {
	if every == EveryMonth {
		return min(today.Day(), 28)
	}
	return weekday(today)
}

// Due lists the ways that get one now.
func (b AutoBackup) Due(minute int, now time.Time) []string {
	return slices.DeleteFunc(slices.Clone(b.To), func(way string) bool { return b.Next(way, minute, now).After(now) })
}

// Tight lists the ways where a file with everything has almost no room any more, or none.
func (b AutoBackup) Tight() []string {
	return slices.DeleteFunc(slices.Clone(b.To), func(way string) bool {
		sent := b.Sent[way]
		return sent == nil || sent.Told || sent.Most == 0 || b.Whole < sent.Most*9/10
	})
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
	most := 7
	if b.Every == EveryMonth {
		most = 28
	}
	if b.Day < 1 || b.Day > most {
		day := time.Now()
		for _, sent := range b.Sent {
			if sent != nil && sent.At > 0 {
				day = time.Unix(sent.At, 0) // v1.15 went by the last one
			}
		}
		b.Day, b.Hour = NormalDay(b.Every, day), 3
	}
	if b.Hour < 0 || b.Hour > 23 {
		b.Hour = 3
	}
	known := func(way string) bool { return way == Telegram || way == Email || way == Discord }
	b.To = slices.DeleteFunc(b.To, func(way string) bool { return !known(way) })
	if b.To == nil {
		b.To = []string{} // the page goes through it
	}
	maps.DeleteFunc(b.Sent, func(way string, sent *SentBackup) bool { return sent == nil || !slices.Contains(b.To, way) })
}
