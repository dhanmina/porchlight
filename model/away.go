package model

import (
	"fmt"
	"time"
)

// Away is a time when nobody checked, in words.
type Away struct {
	Server     bool // the server was off, not only Porchlight
	Times      int
	Long       time.Duration // without the time between them
	Start, End int64

	Others  []string // other servers that were off
	Down    []string // what did not come back
	Unknown []string
	Before  bool // something was down before, and still is
}

// AwayNote is the message about it. More of them in one night are one message.
type AwayNote struct {
	Gaps   []int64           `json:"gaps"` // when each one started
	At     int64             `json:"at"`   // when the last one ended
	Before []string          `json:"before,omitempty"`
	Sent   map[string]string `json:"sent,omitempty"` // the message of each way
	Done   map[string]bool   `json:"done,omitempty"` // the ways that know about the last one
}

// Title is like "Your server was off". A power cut looks the same, so it does not say that.
func (w Away) Title() string {
	out := "Porchlight was off"
	if w.Server {
		out = "Your server was off"
	}
	if w.Times > 1 {
		out += fmt.Sprintf(" %d times", w.Times)
	}
	return out
}

// Short is one line for the list of what happened.
func (w Away) Short() string {
	if w.Times > 1 {
		return w.Title() + ", " + SpanWords(w.Long) + " together"
	}
	return w.Title() + " for " + SpanWords(w.Long)
}

func (w Away) Message(s Settings) Message {
	m := Message{Title: w.Title()}
	from, to := fromTo(time.Unix(w.Start, 0).In(s.Location()), time.Unix(w.End, 0).In(s.Location()), s.Look)
	together := ""
	if w.Times > 1 {
		together = " together"
	}
	m.Lines = append(m.Lines, fmt.Sprintf("For %s%s, from %s to %s. Nothing was checked in that time.", SpanWords(w.Long), together, from, to))
	if len(w.Others) > 0 {
		m.Lines = append(m.Lines, "Off too: "+Names(w.Others)+".")
	}
	if len(w.Down) > 0 {
		m.Lines = append(m.Lines, "Still down: "+Names(w.Down)+".")
	}
	if len(w.Unknown) > 0 {
		m.Lines = append(m.Lines, "Not known yet: "+Names(w.Unknown)+".")
	}
	if len(w.Down)+len(w.Unknown) == 0 {
		if w.Before {
			m.Lines = append(m.Lines, "Everything that worked before is working again.")
		} else {
			m.Lines = append(m.Lines, "Everything is working again.")
		}
	}
	return m
}
