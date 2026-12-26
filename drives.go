package main

import (
	"math"
	"slices"
	"strings"
	"time"
)

// Kinds of drives. A storage is a part of Proxmox that has space but no temperature.
const (
	driveNVMe    = "nvme"
	driveSSD     = "ssd"
	driveHDD     = "hdd"
	driveStorage = "storage"
)

// Drive is one drive or storage of a server.
type Drive struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Dev   string   `json:"dev,omitempty"` // like sda
	Kind  string   `json:"kind"`
	Used  int64    `json:"used,omitempty"` // bytes, of its fullest part
	Total int64    `json:"total,omitempty"`
	Disk  *float64 `json:"disk"` // percent
	Heat  *float64 `json:"heat"`
	Gone  bool     `json:"gone,omitempty"` // it was there before
	Main  bool     `json:"main,omitempty"` // the system runs on it
}

// driveKey is the name of a drive in the history.
func driveKey(thing, drive string) string { return thing + ":" + drive }

// sameSpace tells if two numbers are about the same drive. Linux keeps up to 5% of
// a drive for itself, and not everyone counts that part.
func sameSpace(used1, total1, used2, total2 int64) bool {
	if total1 <= 0 || total2 <= 0 {
		return false
	}
	near := func(a, b int64, part float64) bool { return math.Abs(float64(a-b)) < float64(total2)*part }
	return near(total1, total2, 0.07) && near(used1, used2, 0.02)
}

// mergeDrives puts what the script says and what Proxmox says in one list.
// Proxmox also counts the space of a drive that the script already told us about.
func mergeDrives(script, proxmox []Drive) []Drive {
	out := []Drive{}
	for _, d := range script {
		d.Name = strings.TrimSpace(d.Name)
		if d.ID == "" || d.Name == "" || len(out) >= 32 {
			continue
		}
		d.Disk = share(d.Used, d.Total)
		out = append(out, d)
	}
	// Two drives of the same model need more than their name.
	names := map[string]int{}
	for _, d := range out {
		names[d.Name]++
	}
	for i, d := range out {
		if names[d.Name] > 1 && d.Dev != "" {
			out[i].Name += " (" + d.Dev + ")"
		}
	}
	for _, d := range proxmox {
		if !slices.ContainsFunc(script, func(s Drive) bool { return sameSpace(s.Used, s.Total, d.Used, d.Total) }) {
			out = append(out, d)
		}
	}
	return out
}

// Shown is what the Disk column of the overview says about a server. It is the main
// drive, until another one needs attention.
type Shown struct {
	Name string   `json:"name,omitempty"` // empty for the main drive
	Disk *float64 `json:"disk"`
	Heat *float64 `json:"heat"`
	Full string   `json:"full,omitempty"` // "almost" near the limit, "yes" above it
	Hot  bool     `json:"hot,omitempty"`
}

// mainDrive is the one that the system runs on, or the one the owner chose.
func mainDrive(t Thing, n Numbers) (Drive, bool) {
	var real []Drive
	for _, d := range n.Drives {
		if d.ID == t.MainDrive && !d.Gone {
			return d, true
		}
		if d.Kind != driveStorage && !d.Gone {
			real = append(real, d)
		}
	}
	for _, d := range real {
		if d.Main || sameSpace(d.Used, d.Total, n.DiskUsed, n.DiskTotal) {
			return d, true
		}
	}
	if len(real) == 1 {
		return real[0], true
	}
	return Drive{}, false
}

func (s Settings) show(t Thing, n Numbers) Shown {
	first, found := mainDrive(t, n)
	look := func(d Drive) (out Shown, score float64) {
		out = Shown{Name: d.Name, Disk: d.Disk, Heat: d.Heat}
		if d.Disk != nil {
			switch over := *d.Disk - s.driveDisk(t, d); {
			case over > 0:
				out.Full, score = "yes", 100+over
			case over > -10:
				out.Full, score = "almost", 10+over
			}
		}
		if d.Heat != nil && *d.Heat > s.driveHeat(t, d) {
			out.Hot, score = true, max(score, 100+*d.Heat-s.driveHeat(t, d))
		}
		return out, score
	}
	if !found || first.ID != t.MainDrive {
		first.Disk = n.Disk // the space of the system itself, not of its fullest part
	}
	best, most := look(first)
	best.Name = ""
	for _, d := range n.Drives {
		if d.Gone || d.ID == first.ID {
			continue
		}
		if shown, score := look(d); score > most {
			best, most = shown, score
		}
	}
	return best
}

func (s Settings) driveHeat(t Thing, d Drive) float64 {
	normal := s.Alerts.HeatNVMe
	if d.Kind == driveHDD {
		normal = s.Alerts.HeatHDD
	}
	return float64(or(t.OwnDrives[d.ID].Heat, normal))
}

func (s Settings) driveDisk(t Thing, d Drive) float64 {
	return float64(or(t.OwnDrives[d.ID].Disk, or(t.Own.Disk, s.Alerts.Disk)))
}

// allDrives marks a problem that is about one or more drives of the same server.
const allDrives = "drives"

// judgeDrives looks at every drive. Many drives with the same trouble are one problem,
// because they share one case and one fan.
func (a *App) judgeDrives(t Thing, st *State, now time.Time) {
	for _, kind := range []string{isDisk, isHeat, isGone} {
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
			case isDisk:
				v, most, long = d.Disk, a.settings.driveDisk(t, d), 30*time.Second
				if sameSpace(d.Used, d.Total, st.DiskUsed, st.DiskTotal) {
					v = nil // this is the main disk, which has its own message
				}
			case isHeat:
				v, most = d.Heat, a.settings.driveHeat(t, d)
			case isGone:
				long = 3 * time.Minute
			}
			bad := v != nil && !d.Gone && *v > most
			if kind == isGone {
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
			case isDisk:
				lines = append(lines, d.Name+": "+valueWords("disk", *v, a.settings.Look)+" full")
			case isHeat:
				lines = append(lines, d.Name+": "+heatWords(*v, a.settings.Look))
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
				p.Removed = !slices.ContainsFunc(st.Drives, func(d Drive) bool { return slices.Contains(p.Drives, d.ID) })
				a.endProblem(p, now)
			}
			continue
		}
		name := t.Name + ": " + names[0]
		if len(ids) > 1 {
			name = count(len(ids), "drive") + " in " + t.Name
		} else {
			lines = nil
		}
		if p == nil {
			a.openProblem(&Problem{Thing: t.ID, Name: name, Kind: kind, Graph: allDrives, Drives: ids, Details: lines, Start: start.Unix(), Value: worst, Limit: limit, Fix: t.Fix})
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
func (a *App) driveProblem(t Thing, st *State, kind string) *Problem {
	if p := a.problem(t.ID, kind, allDrives); p != nil {
		return p
	}
	for _, d := range st.Drives {
		if p := a.problem(t.ID, kind, d.ID); p != nil {
			p.Graph, p.Drives = allDrives, []string{d.ID}
			return p
		}
	}
	return nil
}

// rememberDrives adds the drives we saw before and that are missing now.
func (a *App) rememberDrives(id string, drives []Drive) []Drive {
	old, err := a.store.drives(id)
	if err != nil {
		return drives
	}
	for _, d := range drives {
		if d.Kind != driveStorage && !slices.ContainsFunc(old, func(o Drive) bool { return o.ID == d.ID }) {
			a.store.saveDrive(id, d)
		}
	}
	for _, o := range old {
		if !slices.ContainsFunc(drives, func(d Drive) bool { return d.ID == o.ID }) {
			o.Gone = true
			drives = append(drives, o)
		}
	}
	return drives
}
