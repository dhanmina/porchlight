package app

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

// The health of drives. The script on a server asks each drive once a day and sends the
// answer. It is apart from the normal numbers, so a slow drive never stops those.

const (
	healthScript = 3                // older scripts cannot ask a drive
	mostHealth   = 256 << 10        // bytes of one answer
	askPause     = 10 * time.Minute // a slow server gets time to finish
)

// record finds what we know about a drive. The caller holds the lock.
func (a *App) record(thing, drive string) *model.Record {
	if a.health[thing] == nil {
		a.health[thing] = map[string]*model.Record{}
	}
	r := a.health[thing][drive]
	if r == nil {
		r = &model.Record{}
		a.health[thing][drive] = r
	}
	return r
}

func (a *App) saveRecord(thing, drive string) {
	if err := a.store.SaveHealth(thing, drive, a.record(thing, drive)); err != nil {
		logs.Error("drives", "could not save the health of a drive", err)
	}
}

func isReal(d model.Drive) bool { return d.Kind != model.DriveStorage && !d.Gone }

// wantsHealth tells if the script should ask its drives now. The caller holds the lock.
func (a *App) wantsHealth(id string, script int, drives []model.Drive, now time.Time) bool {
	if !a.settings.Alerts.Health || script < healthScript || now.Sub(a.askedHealth[id]) < askPause {
		return false
	}
	due := slices.ContainsFunc(drives, func(d model.Drive) bool { return isReal(d) && a.record(id, d.ID).Next <= now.Unix() })
	if due {
		a.askedHealth[id] = now
	}
	return due
}

// takeHealth is what smartctl said about one drive.
func (a *App) takeHealth(w http.ResponseWriter, r *http.Request) (any, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mostHealth))
	if err != nil {
		return nil, bad("That is too long for one drive.")
	}
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	id, ok := a.thingOfKey(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if !ok {
		return nil, problemFor{401, "Porchlight does not know this server any more."}
	}
	drive := r.Header.Get("X-Drive")
	same := 0
	for _, d := range a.reports[id].Drives {
		if d.ID == drive {
			same++
		}
	}
	if same == 0 || !a.settings.Alerts.Health {
		return nil, bad("Porchlight does not know that drive.")
	}
	health := model.ReadHealth(string(raw))
	if same > 1 {
		health = model.Health{Why: model.NoUSB} // two drives with one serial number, so nobody knows whose it is
	}
	a.record(id, drive).Take(health, now)
	a.saveRecord(id, drive)
	nudge(a.hurry)
	return done, nil
}

// judgeHealth makes one problem for each drive, and only when it is worse than what the
// owner heard already.
func (a *App) judgeHealth(t model.Thing, st *State, now time.Time) {
	for _, d := range st.Drives {
		if d.Kind == model.DriveStorage {
			continue
		}
		p := a.problem(t.ID, model.IsHealth, d.ID)
		r := a.record(t.ID, d.ID)
		if d.Gone {
			// "Is gone" is its own message, and it says that this drive was failing.
			if gone := a.problem(t.ID, model.IsGone, model.AllDrives); p != nil && gone != nil && slices.Contains(gone.Drives, d.ID) {
				p.Why = model.EndGone
				a.endProblem(p, now)
			}
			continue
		}
		level := r.Level()
		if !a.settings.Alerts.Health {
			level = ""
		}
		switch {
		case level == "":
			if p != nil {
				p.Why = endOf(p, r, a.settings.Alerts.Health)
				a.endProblem(p, now)
			}
			if r.Told != 0 {
				r.Told = 0
				a.saveRecord(t.ID, d.ID)
			}
		case p == nil && model.Rank(level) > r.Told:
			a.openProblem(&model.Problem{Thing: t.ID, Name: t.Name + ": " + d.Name, Kind: model.IsHealth, Graph: d.ID, Side: level, Drives: []string{d.ID}, Details: r.Reasons(level), Start: now.Unix(), Fix: t.Fix})
			a.told(t.ID, d.ID, level)
		case p != nil && model.Rank(level) > model.Rank(p.Side):
			// Who knows that it is old does not need to hear that it is a bit older.
			if !(p.Handled(now) && level == model.Used) {
				p.Again()
			}
			p.Side, p.Details = level, r.Reasons(level)
			a.save(p)
			a.told(t.ID, d.ID, level)
		case p != nil && level == p.Side && !slices.Equal(p.Details, r.Reasons(level)):
			p.Details = r.Reasons(level)
			a.save(p)
		}
	}
}

func (a *App) told(thing, drive, level string) {
	a.record(thing, drive).Told = model.Rank(level)
	a.saveRecord(thing, drive)
}

// endOf says why a problem with the health is over.
func endOf(p *model.Problem, r *model.Record, on bool) string {
	switch {
	case !on:
		return model.EndOff
	case p.Side == model.Bad && r.Broke:
		return model.EndCalm
	case p.Side == model.Bad:
		return model.EndReads
	}
	return model.EndFine
}

// wasFailing is one more line under "is gone". The caller holds the lock.
func (a *App) wasFailing(thing string, drives []string) string {
	for _, id := range drives {
		if r := a.health[thing][id]; r != nil && model.Rank(r.Level()) >= model.Rank(model.Bad) {
			if len(drives) > 1 {
				return "One of them was failing before, so it may have died."
			}
			return "It was failing before, so it may have died."
		}
	}
	return ""
}

// oldHealth lists the drives that had broken places before we knew them. They get one
// quiet line on the Overview, and no message.
func (a *App) oldHealth() []string {
	out := []string{}
	for _, t := range a.settings.Things {
		st := a.states[t.ID]
		if st == nil || !a.settings.Alerts.Health {
			continue
		}
		for _, d := range st.Drives {
			if r := a.health[t.ID][d.ID]; r != nil && isReal(d) && r.WasBroken() && !r.Seen && r.Level() == "" {
				out = append(out, t.ID)
			}
		}
	}
	return out
}

// seeHealth is "Okay" under that line.
func (a *App) seeHealth(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for thing, drives := range a.health {
		for id, r := range drives {
			if r.WasBroken() && !r.Seen {
				r.Seen = true
				a.saveRecord(thing, id)
			}
		}
	}
	return done, nil
}

// checkHealth is "Check now". The script asks us every minute, so it takes that long.
func (a *App) checkHealth(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	id := r.PathValue("id")
	if _, ok := a.settings.Thing(id); !ok {
		return nil, errGone
	}
	for _, d := range a.state(id).Drives {
		if isReal(d) {
			a.record(id, d.ID).Next = 0
		}
	}
	delete(a.askedHealth, id)
	return done, nil
}
