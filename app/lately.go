package app

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

// lately tells the last things that happened, newest first. What is wrong right now
// is already at the top of the page.
func (a *App) lately(gaps []store.Gap, now time.Time) ([]store.Event, error) {
	since := now.AddDate(0, 0, -7).Unix()
	past, err := a.store.PastProblems()
	if err != nil {
		return nil, err
	}
	out := []store.Event{}
	for _, p := range past {
		t, ok := a.settings.Thing(p.Thing)
		if p.End < since || p.Removed || p.Paused || p.Allowed || p.Start < t.Cleared || p.Kind == model.IsMany || (!ok && (!p.Apart() || p.Kind == model.IsGraph)) {
			continue
		}
		e := store.Event{T: p.Start, Text: p.PastTitle(a.settings.Look)}
		if ok {
			e.Thing = p.Thing
		}
		out = append(out, e)
	}
	restarts, err := a.store.Restarts(since)
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(restarts); {
		// When a host restarts, everything on it does too. That is one line.
		names, first := []string{}, restarts[i]
		main := first
		for ; i < len(restarts) && first.T-restarts[i].T < 300; i++ {
			if t, ok := a.settings.Thing(restarts[i].Thing); ok && !slices.Contains(names, t.Name) {
				names = append(names, t.Name)
				if t.IsHost() || len(names) == 1 {
					main = store.Event{T: restarts[i].T, Thing: t.ID, Text: t.Name}
				}
			}
		}
		if len(names) == 0 {
			continue
		}
		main.Text += " restarted"
		if len(names) > 1 {
			main.Text = strings.TrimSuffix(main.Text, " restarted") + " and " + model.Count(len(names)-1, "other") + " restarted"
		}
		out = append(out, main)
	}
	for _, night := range nights(gaps) {
		if night.End >= since {
			out = append(out, store.Event{T: night.Start, Text: night.words().Short()})
		}
	}
	slices.SortStableFunc(out, func(x, y store.Event) int { return cmp.Compare(y.T, x.T) })
	return out[:min(len(out), 5)], nil
}
