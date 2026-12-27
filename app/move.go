package app

import (
	"net/http"
	"slices"
	"time"

	"github.com/dhanmina/porchlight/model"
)

// After a backup is opened on a new Porchlight, the owner says if this is the only one now. Then
// it lists who still sends to the old one. Or the owner only tries it, and it stays silent.

// guessMove is for a backup from before v1.15, which does not say who sent something.
func guessMove(settings model.Settings, secrets model.Secrets, at int64) *model.Move {
	m := &model.Move{From: at}
	for _, t := range settings.Things {
		if t.Kind == model.KindScript && secrets.Reports[t.ID] != "" {
			m.Scripts = append(m.Scripts, t.ID)
		}
	}
	for name, last := range secrets.Watchers {
		if at-last < 3600 {
			m.Watchers = append(m.Watchers, name)
		}
	}
	slices.Sort(m.Watchers)
	return m
}

// movedHere takes a server or a device from the list, because it found us. The caller holds the lock.
func (a *App) movedHere(script, watcher string) error {
	m := a.settings.Move
	if m == nil || !slices.Contains(m.Scripts, script) && !slices.Contains(m.Watchers, watcher) {
		return nil
	}
	return a.change(func(s *model.Settings) error {
		s.Move.Scripts = slices.DeleteFunc(s.Move.Scripts, func(id string) bool { return id == script })
		s.Move.Watchers = slices.DeleteFunc(s.Move.Watchers, func(name string) bool { return name == watcher })
		return nil
	})
}

// goOn is every answer after a move.
func (a *App) goOn(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Answer string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	return done, a.change(func(s *model.Settings) error {
		isNew := s.Restored != nil && s.Restored.New
		switch {
		case in.Answer == "moved" && !s.Trying:
			if isNew {
				s.Restored = nil
			}
		case in.Answer == "trying" && isNew:
			s.Restored, s.Trying, s.HoldUntil = nil, true, 0
		case in.Answer == "real" && s.Trying:
			// The messages wait again, or everything that it saw while it was silent comes at once.
			s.Trying, s.HoldUntil = false, now.Add(holdLasts).Unix()
		case in.Answer == "messages" && !s.Trying:
			s.HoldUntil = 0
		case in.Answer == "off" && s.Move != nil:
			s.Move.OldOff = true
		case in.Answer == "done" && s.Move != nil:
			s.Move, s.Restored, s.HoldUntil = nil, nil, 0
		default:
			return errGone
		}
		return nil
	})
}
