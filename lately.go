package main

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// Event is one line of "Lately".
type Event struct {
	T     int64  `json:"t"`
	Thing string `json:"thing,omitempty"`
	Text  string `json:"text"`
}

// lately tells the last things that happened, newest first. What is wrong right now
// is already at the top of the page.
func (a *App) lately(now time.Time) ([]Event, error) {
	since := now.AddDate(0, 0, -7).Unix()
	past, err := a.store.pastProblems()
	if err != nil {
		return nil, err
	}
	out := []Event{}
	for _, p := range past {
		t, ok := a.settings.thing(p.Thing)
		if p.End < since || p.Removed || p.Paused || p.Allowed || p.Start < t.Cleared || (!ok && p.Kind != isBlind && p.Kind != isSpace && p.Kind != isBackup) {
			continue
		}
		e := Event{T: p.Start, Text: p.pastTitle(a.settings.Look)}
		if ok {
			e.Thing = p.Thing
		}
		out = append(out, e)
	}
	restarts, err := a.store.restarts(since)
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(restarts); {
		// When a host restarts, everything on it does too. That is one line.
		names, first := []string{}, restarts[i]
		main := first
		for ; i < len(restarts) && first.T-restarts[i].T < 300; i++ {
			if t, ok := a.settings.thing(restarts[i].Thing); ok && !slices.Contains(names, t.Name) {
				names = append(names, t.Name)
				if t.isHost() || len(names) == 1 {
					main = Event{T: restarts[i].T, Thing: t.ID, Text: t.Name}
				}
			}
		}
		if len(names) == 0 {
			continue
		}
		main.Text += " restarted"
		if len(names) > 1 {
			main.Text = strings.TrimSuffix(main.Text, " restarted") + " and " + count(len(names)-1, "other") + " restarted"
		}
		out = append(out, main)
	}
	slices.SortStableFunc(out, func(x, y Event) int { return cmp.Compare(y.T, x.T) })
	return out[:min(len(out), 5)], nil
}

// pastTitle is the title of a problem that is over.
func (p *Problem) pastTitle(look Look) string {
	open := *p
	open.End = 0
	text := strings.NewReplacer(" is ", " was ", " are ", " were ", " has no ", " had no ", " have no ", " had no ").Replace(open.title(look))
	switch p.Kind {
	case isBlind:
		text = "Porchlight could not reach your network"
	case isCert, isBackup, isDisk, isHeat, isMemory:
		return text
	}
	return text + " for " + spanWords(time.Duration(p.End-p.Start)*time.Second)
}
