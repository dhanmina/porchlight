package app

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

const backupID = "backups"

// How far back Porchlight reads the backup logs of Proxmox.
const backupPast = 35 * 24 * time.Hour

// Backups is what Proxmox tells about the backups of its containers and VMs.
type Backups struct {
	Known bool             // Proxmox answered, and the key may see it
	Jobs  bool             // there is at least one job that runs by itself
	Left  []string         // these are in no job
	Good  map[string]int64 // last good backup of each
	Bad   map[string]Failed
	read  map[string]bool // logs we know already
}

// Failed is a backup that did not work.
type Failed struct {
	At  int64
	Why string
}

var (
	backupGood = regexp.MustCompile(`^INFO: Finished Backup of VM (\d+) `)
	backupBad  = regexp.MustCompile(`^ERROR: Backup of VM (\d+) failed - (.*)`)
)

// readBackups asks Proxmox which backups worked. The key that can only look is not
// allowed to see the files, but the logs of the jobs say the same.
func (a *App) readBackups(ctx context.Context, now time.Time) {
	a.mu.Lock()
	link, secret, old := a.settings.Proxmox, a.secrets.Proxmox, a.backups
	refOf, nodes := map[string]string{}, []string{}
	for _, g := range a.guests {
		if g.Type == "node" && g.Up {
			nodes = append(nodes, g.Name)
		} else if _, id, ok := strings.Cut(g.Ref, "/"); ok && g.Type != "node" {
			refOf[id] = g.Ref
		}
	}
	a.mu.Unlock()
	if link.Address == "" {
		a.mu.Lock()
		a.backups = Backups{}
		a.mu.Unlock()
		return
	}
	if len(nodes) == 0 {
		return
	}
	next := Backups{Known: true, Good: map[string]int64{}, Bad: map[string]Failed{}, read: map[string]bool{}}
	for ref, at := range old.Good {
		next.Good[ref] = at
	}
	for ref, f := range old.Bad {
		next.Bad[ref] = f
	}

	var jobs []struct {
		Enabled *int
		Type    string
	}
	var left []struct{ VMID int }
	if _, err := check.ProxmoxGet(ctx, link, secret, "/cluster/backup", &jobs); err != nil {
		return
	}
	if _, err := check.ProxmoxGet(ctx, link, secret, "/cluster/backup-info/not-backed-up", &left); err != nil {
		return
	}
	next.Jobs = slices.ContainsFunc(jobs, func(j struct {
		Enabled *int
		Type    string
	}) bool {
		return j.Enabled == nil || *j.Enabled == 1
	})
	for _, g := range left {
		if ref := refOf[strconv.Itoa(g.VMID)]; ref != "" {
			next.Left = append(next.Left, ref)
		}
	}
	for _, node := range nodes {
		var tasks []struct {
			UPID    string
			EndTime int64
		}
		since := strconv.FormatInt(now.Add(-backupPast).Unix(), 10)
		if _, err := check.ProxmoxGet(ctx, link, secret, "/nodes/"+node+"/tasks?typefilter=vzdump&limit=500&since="+since, &tasks); err != nil {
			return
		}
		for _, task := range tasks {
			next.read[task.UPID] = true
			if old.read[task.UPID] || task.EndTime == 0 {
				continue
			}
			var log []struct{ T string }
			if _, err := check.ProxmoxGet(ctx, link, secret, "/nodes/"+node+"/tasks/"+url.PathEscape(task.UPID)+"/log?limit=5000", &log); err != nil {
				delete(next.read, task.UPID) // try again the next time
				continue
			}
			for _, line := range log {
				if m := backupGood.FindStringSubmatch(line.T); m != nil {
					ref := refOf[m[1]]
					next.Good[ref] = max(next.Good[ref], task.EndTime)
				} else if m := backupBad.FindStringSubmatch(line.T); m != nil {
					ref := refOf[m[1]]
					if task.EndTime > next.Bad[ref].At {
						next.Bad[ref] = Failed{task.EndTime, shorten(m[2], 160)}
					}
				}
			}
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settings.Proxmox == link {
		a.backups = next
		nudge(a.hurry)
	}
}

func shorten(text string, most int) string {
	letters := []rune(strings.TrimSpace(text))
	if len(letters) <= most {
		return string(letters)
	}
	return string(letters[:most]) + "…"
}

// judgeBackups opens one problem for all backups, because a full disk stops all of them.
func (a *App) judgeBackups(now time.Time) {
	p := a.problem(backupID, model.IsBackup, "")
	if !a.backups.Known && a.settings.Proxmox.Address != "" {
		return // just started, or Proxmox does not answer: nobody knows if it is better
	}
	var names, lines []string
	start := now.Unix()
	days := a.settings.Alerts.Backup
	zone := a.settings.Location()
	if a.backups.Known && a.backups.Jobs && days > 0 {
		for _, t := range a.settings.Things {
			if t.Kind != model.KindProxmox || t.IsHost() || a.pausedBy(t.ID, now) != "" || slices.Contains(a.backups.Left, t.Address) {
				continue
			}
			good, bad := a.backups.Good[t.Address], a.backups.Bad[t.Address]
			switch {
			case bad.At > good:
				at := time.Unix(bad.At, 0).In(zone)
				lines = append(lines, "The backup of "+t.Name+" failed on "+model.DayWords(at, a.settings.Look)+": "+bad.Why)
				start = min(start, bad.At)
			case max(good, t.Added) < now.AddDate(0, 0, -days).Unix():
				if good == 0 {
					lines = append(lines, t.Name+" has none from the last month.")
				} else {
					lines = append(lines, "The last one of "+t.Name+" is from "+model.DayWords(time.Unix(good, 0).In(zone), a.settings.Look)+".")
				}
			default:
				continue
			}
			names = append(names, t.Name)
		}
	}
	switch {
	case len(names) == 0 && p != nil:
		a.endProblem(p, now)
	case len(names) > 0 && p == nil:
		a.openProblem(&model.Problem{Thing: backupID, Name: "Backups", Kind: model.IsBackup, Start: start, Members: names, Details: lines})
	case p != nil && !slices.Equal(p.Details, lines):
		if p.Handled(now) && !model.Knows(p.Members, names) {
			p.Again()
		}
		p.Members, p.Details = names, lines
		a.save(p)
	}
}

// Unsaved is a container or VM that no backup job takes with it.
type Unsaved struct {
	Thing string `json:"thing"`
	Last  int64  `json:"last,omitempty"`
}

// unsaved lists them, but only for people who use backup jobs at all.
func (a *App) unsaved() []Unsaved {
	out := []Unsaved{}
	if !a.backups.Known || !a.backups.Jobs || a.settings.Alerts.Backup == 0 {
		return out
	}
	for _, t := range a.settings.Things {
		if t.Kind == model.KindProxmox && slices.Contains(a.backups.Left, t.Address) && !slices.Contains(a.settings.NoBackup, t.ID) {
			out = append(out, Unsaved{t.ID, a.backups.Good[t.Address]})
		}
	}
	return out
}
