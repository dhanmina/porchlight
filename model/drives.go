package model

import (
	"math"
	"slices"
	"strings"
)

// Kinds of drives. A storage is a part of Proxmox that has space but no temperature.
const (
	DriveNVMe    = "nvme"
	driveSSD     = "ssd"
	DriveHDD     = "hdd"
	DriveStorage = "storage"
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

// DriveKey is the name of a drive in the history.
func DriveKey(thing, drive string) string { return thing + ":" + drive }

// SameSpace tells if two numbers are about the same drive. Linux keeps up to 5% of
// a drive for itself, and not everyone counts that part.
func SameSpace(used1, total1, used2, total2 int64) bool {
	if total1 <= 0 || total2 <= 0 {
		return false
	}
	near := func(a, b int64, part float64) bool { return math.Abs(float64(a-b)) < float64(total2)*part }
	return near(total1, total2, 0.07) && near(used1, used2, 0.02)
}

// MergeDrives puts what the script says and what Proxmox says in one list.
// Proxmox also counts the space of a drive that the script already told us about.
func MergeDrives(script, proxmox []Drive) []Drive {
	out := []Drive{}
	for _, d := range script {
		d.Name = strings.TrimSpace(d.Name)
		if d.ID == "" || d.Name == "" || len(out) >= 32 {
			continue
		}
		d.Disk = Share(d.Used, d.Total)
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
		if !slices.ContainsFunc(script, func(s Drive) bool { return SameSpace(s.Used, s.Total, d.Used, d.Total) }) {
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
		if d.Kind != DriveStorage && !d.Gone {
			real = append(real, d)
		}
	}
	for _, d := range real {
		if d.Main || SameSpace(d.Used, d.Total, n.DiskUsed, n.DiskTotal) {
			return d, true
		}
	}
	if len(real) == 1 {
		return real[0], true
	}
	return Drive{}, false
}

func (s Settings) Show(t Thing, n Numbers) Shown {
	first, found := mainDrive(t, n)
	look := func(d Drive) (out Shown, score float64) {
		out = Shown{Name: d.Name, Disk: d.Disk, Heat: d.Heat}
		if d.Disk != nil {
			switch over := *d.Disk - s.DriveDisk(t, d); {
			case over > 0:
				out.Full, score = "yes", 100+over
			case over > -10:
				out.Full, score = "almost", 10+over
			}
		}
		if d.Heat != nil && *d.Heat > s.DriveHeat(t, d) {
			out.Hot, score = true, max(score, 100+*d.Heat-s.DriveHeat(t, d))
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

func (s Settings) DriveHeat(t Thing, d Drive) float64 {
	normal := s.Alerts.HeatNVMe
	if d.Kind == DriveHDD {
		normal = s.Alerts.HeatHDD
	}
	return float64(Or(t.OwnDrives[d.ID].Heat, normal))
}

func (s Settings) DriveDisk(t Thing, d Drive) float64 {
	return float64(Or(t.OwnDrives[d.ID].Disk, Or(t.Own.Disk, s.Alerts.Disk)))
}

// allDrives marks a problem that is about one or more drives of the same server.
const AllDrives = "drives"
