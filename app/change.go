package app

import (
	"cmp"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

// change edits a copy of the settings, and uses it only if it is right and saved.
// The caller holds the lock.
func (a *App) change(edit func(*model.Settings) error) error {
	next := model.CopyOf(a.settings)
	if err := edit(&next); err != nil {
		return err
	}
	if err := next.Check(); err != nil {
		return bad(err.Error())
	}
	if err := a.files.SaveSettings(next); err != nil {
		return err
	}
	a.settings = next
	logs.In(next.Location())
	a.judgeDown(time.Now())
	nudge(a.tell)
	return nil
}

func (a *App) addThings(w http.ResponseWriter, r *http.Request) (any, error) {
	var in []model.Thing
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if len(in) == 0 {
		return nil, bad("Choose something first.")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.addNew(time.Now(), func(s *model.Settings, add func(model.Thing)) error {
		for _, t := range in {
			if t.Kind == model.KindInternet {
				return bad("Porchlight already watches the internet.")
			}
			if t.Kind == model.KindHere || t.Kind == model.KindContainer {
				return bad("Add this with Docker containers.") // it has its own door, which looks first
			}
			for _, old := range s.Things {
				if t.Kind != model.KindScript && old.Kind == t.Kind && old.Address == t.Address {
					return bad("You already watch that. It is called " + old.Name + ".")
				}
			}
			add(t)
		}
		linkGuests(s)
		if slices.ContainsFunc(in, func(t model.Thing) bool { return t.Kind == model.KindProxmox }) {
			s.Seen = refs(a.guests) // the owner just saw the whole list
		}
		return nil
	})
}

// addNew adds things and remembers when. The caller holds the lock.
func (a *App) addNew(now time.Time, edit func(s *model.Settings, add func(model.Thing)) error) ([]string, error) {
	ids := []string{}
	err := a.change(func(s *model.Settings) error {
		return edit(s, func(t model.Thing) {
			t.ID, t.Added = model.NewID(5), now.Unix()
			ids = append(ids, t.ID)
			s.Things = append(s.Things, t)
		})
	})
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if err := a.store.AddNote(id, "Added to Porchlight", now); err != nil {
			return nil, err
		}
	}
	nudge(a.hurry)
	nudge(a.learn)
	return ids, nil
}

// linkGuests puts new containers and VMs under their Proxmox host.
func linkGuests(s *model.Settings) {
	hosts := map[string]string{}
	for _, t := range s.Things {
		if node, ok := strings.CutPrefix(t.Address, "node/"); ok && t.Kind == model.KindProxmox {
			hosts[node] = t.ID
		}
	}
	for i := range s.Things {
		t := &s.Things[i]
		if node, ok := strings.CutPrefix(t.RunsOn, "node/"); ok {
			t.RunsOn = hosts[node]
		}
	}
}

func (a *App) changeThing(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, bad("Porchlight did not understand that.")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id := r.PathValue("id")
	old, ok := a.settings.Thing(id)
	if !ok {
		return nil, errGone
	}
	err = a.change(func(s *model.Settings) error {
		for i := range s.Things {
			if s.Things[i].ID != id {
				continue
			}
			t := s.Things[i]
			if err := json.Unmarshal(body, &t); err != nil {
				return bad("Porchlight did not understand that.")
			}
			t.ID, t.Kind, t.Added, t.Cleared = old.ID, old.Kind, old.Added, old.Cleared
			s.Things[i] = t
			if t.RunsOn != "" {
				if _, ok := s.Thing(t.RunsOn); !ok || slices.Contains(s.Parents(id), id) {
					return bad("Two things cannot run on each other.")
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	now, _ := a.settings.Thing(id)
	if now.OkayOff == old.OkayOff && now.Address != old.Address && a.state(id).Down {
		nudge(a.hurry) // still down until the new address answers, or the message would say too much
	} else if now.OkayOff != old.OkayOff || now.Address != old.Address {
		// Start fresh, so an old answer does not count for the new settings.
		if err := a.store.EndOutage(id, time.Now()); err != nil {
			return nil, err
		}
		a.states[id] = &State{}
		a.judgeDown(time.Now())
		nudge(a.hurry)
	}
	return done, nil
}

func (a *App) removeThing(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	id := r.PathValue("id")
	if id == model.InternetID {
		return nil, bad("The internet stays. You can hide it, or say it is okay to be off.")
	}
	if _, ok := a.settings.Thing(id); !ok {
		return nil, errGone
	}
	return done, a.remove(id)
}

// remove forgets one thing and its history. The caller holds the lock.
func (a *App) remove(id string) error {
	gone, _ := a.settings.Thing(id)
	err := a.change(func(s *model.Settings) error {
		if _, there := a.container(gone.Address); there && gone.Kind == model.KindContainer && !slices.Contains(s.Docker.Left, gone.Address) {
			s.Docker.Left = append(s.Docker.Left, gone.Address) // or it comes back by itself
		}
		s.Docker.Missing = slices.DeleteFunc(s.Docker.Missing, func(name string) bool { return gone.Kind == model.KindContainer && name == gone.Address })
		for i := range s.Things {
			if s.Things[i].RunsOn == id {
				s.Things[i].RunsOn = gone.RunsOn
			}
		}
		s.Things = slices.DeleteFunc(s.Things, func(t model.Thing) bool { return t.ID == id })
		s.Quiet.Loud = slices.DeleteFunc(s.Quiet.Loud, func(x string) bool { return x == id })
		for i := range s.Graphs {
			s.Graphs[i].Things = slices.DeleteFunc(s.Graphs[i].Things, func(x string) bool { return x == id || strings.HasPrefix(x, id+":") })
		}
		s.NoBackup = slices.DeleteFunc(s.NoBackup, func(x string) bool { return x == id })
		s.Graphs = slices.DeleteFunc(s.Graphs, func(g model.Graph) bool { return len(g.Things) == 0 })
		delete(s.Paused, id)
		return nil
	})
	if err == nil {
		err = a.movedHere(id, "")
	}
	if err != nil {
		return err
	}
	delete(a.states, id)
	delete(a.reports, id)
	delete(a.health, id)
	delete(a.askedHealth, id)
	delete(a.ips, id)
	maps.DeleteFunc(a.over, func(key string, _ time.Time) bool { return strings.HasPrefix(key, id+" ") })
	if _, ok := a.secrets.Reports[id]; ok {
		delete(a.secrets.Reports, id)
		if err := a.files.SaveSecrets(a.secrets); err != nil {
			return err
		}
	}
	return a.store.Forget(id)
}

func (a *App) reorder(w http.ResponseWriter, r *http.Request) (any, error) {
	var ids []string
	if err := read(r, &ids); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return done, a.change(func(s *model.Settings) error {
		place := make(map[string]int, len(ids))
		for i, id := range ids {
			place[id] = i
		}
		// What was added in the meantime goes to the end.
		where := func(t model.Thing) int {
			if i, ok := place[t.ID]; ok {
				return i
			}
			return len(ids)
		}
		slices.SortStableFunc(s.Things, func(x, y model.Thing) int { return cmp.Compare(where(x), where(y)) })
		return nil
	})
}

func (a *App) pause(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Thing string // empty is everything
		Until int64  // 0 turns it on again, -1 is "until I turn it on"
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.settings.Thing(in.Thing); !ok && in.Thing != "" {
		return nil, errGone
	}
	now := time.Now()
	if in.Until > now.AddDate(0, 0, 31).Unix() {
		return nil, bad("A pause can be for up to a month, or until you turn it on.")
	}
	if in.Until < 0 {
		in.Until = forever
	}
	err := a.change(func(s *model.Settings) error {
		for id, till := range s.Paused {
			if till < now.Unix() {
				delete(s.Paused, id)
			}
		}
		if in.Until <= now.Unix() {
			delete(s.Paused, in.Thing)
		} else {
			s.Paused[in.Thing] = in.Until
		}
		return nil
	})
	if err == nil {
		a.applyPauses(now)
		a.judgeDown(now)
		a.judgeNumbers(now)
		nudge(a.tell)
		nudge(a.hurry)
	}
	return done, err
}

// changeSettings takes only the parts that changed. Links and things have their own doors.
func (a *App) changeSettings(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, bad("Porchlight did not understand that.")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	err = a.change(func(s *model.Settings) error {
		// Go writes over the old list and keeps what the new one leaves out.
		var sent struct{ Graphs json.RawMessage }
		if json.Unmarshal(body, &sent) == nil && sent.Graphs != nil {
			s.Graphs = nil
		}
		if err := json.Unmarshal(body, s); err != nil {
			return bad("Porchlight did not understand that.")
		}
		keep := model.CopyOf(a.settings)
		s.Things, s.Proxmox, s.Telegram, s.Paused = keep.Things, keep.Proxmox, keep.Telegram, keep.Paused
		s.Seen, s.NoLink, s.ToldUpdate = keep.Seen, keep.NoLink, keep.ToldUpdate
		s.Form, s.Docker, s.Found, s.SavedAt, s.Restored, s.HoldUntil = keep.Form, keep.Docker, keep.Found, keep.SavedAt, keep.Restored, keep.HoldUntil
		s.AutoBackup, s.Trying, s.Move = keep.AutoBackup, keep.Trying, keep.Move
		s.Share, s.HadCode = keep.Share, keep.HadCode
		for i := range s.Graphs {
			s.Graphs[i].ID = cmp.Or(s.Graphs[i].ID, model.NewID(4))
		}
		if s.Alerts.Buttons != keep.Alerts.Buttons {
			a.ears.shared = time.Time{} // turning it off and on looks again for the other program
		}
		return nil
	})
	nudge(a.tell) // the look of the clock, or the buttons, may have changed
	return done, err
}

// noThanks remembers a "no", so Porchlight does not ask the same thing again.
func (a *App) noThanks(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Link     []string // things that do not run on that server
		Guest    string   // something new in Proxmox
		Backup   []string // these need no backup
		Found    bool     // the owner saw what we found
		Restored bool     // and what came back
		Code     bool     // the code at sign-in stays off after a move
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return done, a.change(func(s *model.Settings) error {
		for _, id := range in.Link {
			if !slices.Contains(s.NoLink, id) {
				s.NoLink = append(s.NoLink, id)
			}
		}
		for _, id := range in.Backup {
			if !slices.Contains(s.NoBackup, id) {
				s.NoBackup = append(s.NoBackup, id)
			}
		}
		if in.Found {
			s.Found = nil
		}
		if in.Code {
			s.HadCode = false
		}
		if in.Restored {
			s.Restored, s.HoldUntil = nil, 0
		}
		if in.Guest != "" && !slices.Contains(s.Seen, in.Guest) {
			s.Seen = append(s.Seen, in.Guest)
		}
		return nil
	})
}

// forever is a pause without an end.
const forever = 1 << 40

// clearHistory starts one thing fresh. Its settings, links and notes stay.
func (a *App) clearHistory(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	id, now := r.PathValue("id"), time.Now()
	if _, ok := a.settings.Thing(id); !ok {
		return nil, errGone
	}
	if err := a.store.Clear(id); err != nil {
		return nil, err
	}
	if err := a.store.AddNote(id, "History cleared", now); err != nil {
		return nil, err
	}
	nudge(a.hurry)
	return done, a.change(func(s *model.Settings) error {
		for i := range s.Things {
			if s.Things[i].ID == id {
				s.Things[i].Cleared = now.Unix()
			}
		}
		return nil
	})
}

// forgetDrive is for a drive that the owner took out.
func (a *App) forgetDrive(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.settings.Thing(r.PathValue("id")); !ok {
		return nil, errGone
	}
	return done, a.tookOut(r.PathValue("id"), []string{r.PathValue("drive")}, time.Now())
}

// tookOut takes drives off the list. When the server sees one again, it is back by itself.
// The caller holds the lock.
func (a *App) tookOut(id string, drives []string, now time.Time) error {
	for _, drive := range drives {
		if err := a.store.ForgetDrive(id, drive); err != nil {
			return err
		}
		delete(a.health[id], drive)
	}
	st := a.state(id)
	st.Drives = slices.DeleteFunc(slices.Clone(st.Drives), func(d model.Drive) bool { return d.Gone && slices.Contains(drives, d.ID) })
	a.judgeNumbers(now)
	nudge(a.tell)
	nudge(a.hurry)
	return nil
}
