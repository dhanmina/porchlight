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
	Kind  string   `json:"kind"`
	Used  int64    `json:"used,omitempty"` // bytes, of its fullest part
	Total int64    `json:"total,omitempty"`
	Disk  *float64 `json:"disk"` // percent
	Heat  *float64 `json:"heat"`
	Gone  bool     `json:"gone,omitempty"` // it was there before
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
	for _, d := range proxmox {
		if !slices.ContainsFunc(script, func(s Drive) bool { return sameSpace(s.Used, s.Total, d.Used, d.Total) }) {
			out = append(out, d)
		}
	}
	return out
}

// fullest gives the highest percent of all drives, for the one number on the overview.
func fullest(disk *float64, drives []Drive) *float64 {
	for _, d := range drives {
		if d.Disk != nil && !d.Gone && (disk == nil || *d.Disk > *disk) {
			disk = d.Disk
		}
	}
	return disk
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

// judgeDrives looks at every drive on its own.
func (a *App) judgeDrives(t Thing, st *State, now time.Time) {
	for _, d := range st.Drives {
		name := t.Name + ": " + d.Name
		full := d.Disk
		if sameSpace(d.Used, d.Total, st.DiskUsed, st.DiskTotal) {
			full = nil // this is the main disk, which has its own message
		}
		a.judgeNumber(t, isDisk, d.ID, name, full, a.settings.driveDisk(t, d), 30*time.Second, now)
		a.judgeNumber(t, isHeat, d.ID, name, d.Heat, a.settings.driveHeat(t, d), 2*time.Minute, now)

		// A drive that is not there any more may have a loose cable, or be dying.
		key := t.ID + " gone " + d.ID
		p := a.problem(t.ID, isGone, d.ID)
		long := a.lasted(key, d.Gone, 3*time.Minute, now)
		if p == nil && long {
			a.openProblem(&Problem{Thing: t.ID, Name: name, Kind: isGone, Graph: d.ID, Start: a.over[key].Unix(), Fix: t.Fix})
		} else if p != nil && !d.Gone {
			a.endProblem(p, now)
		}
	}
	for _, p := range a.problems {
		known := slices.ContainsFunc(st.Drives, func(d Drive) bool { return d.ID == p.Graph })
		if p.Thing == t.ID && p.End == 0 && p.Graph != "" && p.Kind != isGraph && !known {
			p.Removed = true
			a.endProblem(p, now)
		}
	}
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
