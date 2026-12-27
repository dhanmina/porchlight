package app

import (
	"slices"
	"time"

	"github.com/dhanmina/porchlight/model"
)

// judgeDrives looks at every drive. Many drives with the same trouble are one problem,
// because they share one case and one fan.
func (a *App) judgeDrives(t model.Thing, st *State, now time.Time) {
	for _, kind := range []string{model.IsDisk, model.IsHeat, model.IsGone} {
		p := a.driveProblem(t, st, kind)
		var ids, names, lines []string
		var worst, limit float64
		start := now
		for _, d := range st.Drives {
			was := p != nil && slices.Contains(p.Drives, d.ID)
			var v *float64
			var most float64
			long := 2 * time.Minute
			switch kind {
			case model.IsDisk:
				v, most, long = d.Disk, a.settings.DriveDisk(t, d), 30*time.Second
				if model.SameSpace(d.Used, d.Total, st.DiskUsed, st.DiskTotal) {
					v = nil // this is the main disk, which has its own message
				}
			case model.IsHeat:
				v, most = d.Heat, a.settings.DriveHeat(t, d)
			case model.IsGone:
				long = 3 * time.Minute
			}
			bad := v != nil && !d.Gone && *v > most
			if kind == model.IsGone {
				bad = d.Gone
			}
			key := t.ID + " " + kind + " " + d.ID
			sure := a.lasted(key, bad, long, now)
			near := was && v != nil && *v >= most-1 // not good enough to be over
			if !sure && !(was && bad) && !near {
				continue
			}
			ids, names = append(ids, d.ID), append(names, d.Name)
			switch kind {
			case model.IsDisk:
				lines = append(lines, d.Name+": "+model.ValueWords("disk", *v, a.settings.Look)+" full")
			case model.IsHeat:
				lines = append(lines, d.Name+": "+model.HeatWords(*v, a.settings.Look))
			default:
				lines = append(lines, d.Name)
			}
			if v != nil && *v > worst {
				worst, limit = *v, most
			}
			if since := a.over[key]; !since.IsZero() && since.Before(start) {
				start = since
			}
		}
		if len(ids) == 0 {
			if p != nil {
				// A drive that the owner took out is not "back".
				p.Removed = !slices.ContainsFunc(st.Drives, func(d model.Drive) bool { return slices.Contains(p.Drives, d.ID) })
				a.endProblem(p, now)
			}
			continue
		}
		name := t.Name + ": " + names[0]
		if len(ids) > 1 {
			name = model.Count(len(ids), "drive") + " in " + t.Name
		} else {
			lines = nil
		}
		if p == nil {
			a.openProblem(&model.Problem{Thing: t.ID, Name: name, Kind: kind, Graph: model.AllDrives, Drives: ids, Details: lines, Start: start.Unix(), Value: worst, Limit: limit, Fix: t.Fix})
			continue
		}
		// Small changes do not change the message. A new drive in it does.
		if !slices.Equal(p.Drives, ids) || worst > p.Value {
			p.Name, p.Drives, p.Details, p.Limit = name, ids, lines, limit
			p.Value = worst
			a.save(p)
		}
	}
}

// driveProblem finds the open problem of this kind. Before v1.5 every drive had its own.
func (a *App) driveProblem(t model.Thing, st *State, kind string) *model.Problem {
	if p := a.problem(t.ID, kind, model.AllDrives); p != nil {
		return p
	}
	for _, d := range st.Drives {
		if p := a.problem(t.ID, kind, d.ID); p != nil {
			p.Graph, p.Drives = model.AllDrives, []string{d.ID}
			return p
		}
	}
	return nil
}

// rememberDrives adds the drives we saw before and that are missing now.
func (a *App) rememberDrives(id string, drives []model.Drive) []model.Drive {
	old, err := a.store.Drives(id)
	if err != nil {
		return drives
	}
	for _, d := range drives {
		if d.Kind != model.DriveStorage && !slices.ContainsFunc(old, func(o model.Drive) bool { return o.ID == d.ID }) {
			a.store.SaveDrive(id, d)
		}
	}
	for _, o := range old {
		if !slices.ContainsFunc(drives, func(d model.Drive) bool { return d.ID == o.ID }) {
			o.Gone = true
			drives = append(drives, o)
		}
	}
	return drives
}
