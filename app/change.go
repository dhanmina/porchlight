package app

import (
	"archive/zip"
	"cmp"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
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
	if now.OkayOff != old.OkayOff || now.Address != old.Address {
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
	if err != nil {
		return err
	}
	delete(a.states, id)
	delete(a.reports, id)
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
		slices.SortStableFunc(s.Things, func(x, y model.Thing) int {
			i, j := slices.Index(ids, x.ID), slices.Index(ids, y.ID)
			if i < 0 || j < 0 {
				return 0
			}
			return cmp.Compare(i, j)
		})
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

func (a *App) know(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range a.problems {
		if p.End == 0 && r.PathValue("id") == jsonNumber(p.ID) {
			p.Known = !p.Known
			a.save(p)
			return done, nil
		}
	}
	return nil, errGone
}

func jsonNumber(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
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
		s.Form, s.Docker, s.Found = keep.Form, keep.Docker, keep.Found
		for i := range s.Graphs {
			s.Graphs[i].ID = cmp.Or(s.Graphs[i].ID, model.NewID(4))
		}
		return nil
	})
	return done, err
}

func (a *App) settingsFile(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	data, err := json.MarshalIndent(a.settings, "", "  ")
	a.mu.Unlock()
	if err != nil {
		return nil, err
	}
	w.Header().Set("Content-Disposition", `attachment; filename="porchlight-settings.json"`)
	w.Header().Set("Content-Type", "application/json")
	w.Write(data)
	return nil, nil
}

func (a *App) loadSettings(w http.ResponseWriter, r *http.Request) (any, error) {
	next := model.NormalSettings()
	next.Things = nil
	if err := json.NewDecoder(r.Body).Decode(&next); err != nil || len(next.Things) == 0 {
		return nil, bad("That is not a settings file from Porchlight.")
	}
	if next.Form > model.Form {
		return nil, bad("That file is from a newer Porchlight. Update this one first.")
	}
	next.Docker.First = false
	a.mu.Lock()
	defer a.mu.Unlock()
	// A file from someone else must not decide where a saved key or a message goes.
	next.Proxmox.Print = ""
	if a.secrets.Proxmox != "" {
		next.Proxmox = a.settings.Proxmox
	}
	if a.secrets.Telegram != "" {
		next.Telegram = a.settings.Telegram
	}
	if err := a.change(func(s *model.Settings) error { *s = next; return nil }); err != nil {
		return nil, err
	}
	nudge(a.hurry)
	return done, nil
}

// fullCopy is the settings and the history in one zip. Passwords and tokens stay out.
func (a *App) fullCopy(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.store.Copy(time.Now()); err != nil {
		return nil, err
	}
	a.mu.Lock()
	settings, err := json.MarshalIndent(a.settings, "", "  ")
	a.mu.Unlock()
	if err != nil {
		return nil, err
	}
	names := store.ListCopies(a.store.Dir)
	file, err := os.Open(filepath.Join(a.store.Dir, "copies", names[len(names)-1]))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	http.NewResponseController(w).SetWriteDeadline(time.Time{}) // a big history takes longer
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="porchlight-copy.zip"`)
	z := zip.NewWriter(w)
	if part, err := z.Create("settings.json"); err == nil {
		part.Write(settings)
	}
	if part, err := z.Create("history.db"); err == nil {
		io.Copy(part, file)
	}
	if err := z.Close(); err != nil {
		log.Println("could not send the copy:", err)
	}
	return nil, nil
}

// noThanks remembers a "no", so Porchlight does not ask the same thing again.
func (a *App) noThanks(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Link   []string // things that do not run on that server
		Guest  string   // something new in Proxmox
		Backup []string // these need no backup
		Found  bool     // the owner saw what we found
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
	id, drive := r.PathValue("id"), r.PathValue("drive")
	if err := a.store.ForgetDrive(id, drive); err != nil {
		return nil, err
	}
	st := a.state(id)
	st.Drives = slices.DeleteFunc(slices.Clone(st.Drives), func(d model.Drive) bool { return d.ID == drive && d.Gone })
	a.judgeNumbers(time.Now())
	nudge(a.tell)
	nudge(a.hurry)
	return done, nil
}
