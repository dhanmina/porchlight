package app

import (
	"cmp"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

// ThingView is one thing with everything the page shows about it.
type ThingView struct {
	model.Thing
	Server     bool          `json:"server"`
	Host       bool          `json:"host"`   // a real computer, so it has a temperature and drives
	Status     string        `json:"status"` // working, trying, down, off, unknown, new
	Why        string        `json:"why,omitempty"`
	How        string        `json:"how,omitempty"` // stopped, loops or sick, for a container
	Domain     *check.Domain `json:"domain,omitempty"`
	MS         *float64      `json:"ms"`
	Since      int64         `json:"since"` // working or down since
	Downs      int           `json:"downs"` // in the last 30 days
	DownFor    int64         `json:"downFor"`
	PausedBy   string        `json:"pausedBy,omitempty"` // itself, a server it runs on, or "all"
	PausedTill int64         `json:"pausedTill,omitempty"`
	Hot        bool          `json:"hot,omitempty"`       // the CPU is above its limit
	Backup     int64         `json:"backup,omitempty"`    // last good backup
	Shown      model.Shown   `json:"shown"`               // the drive for the overview
	NoHealth   bool          `json:"noHealth,omitempty"`  // it cannot ask the drives how they are
	OldScript  bool          `json:"oldScript,omitempty"` // its script cannot see drives yet
	At         []string      `json:"at,omitempty"`        // its addresses
	TurnedOff  bool          `json:"turnedOff,omitempty"`
	FullIn     int           `json:"fullIn,omitempty"` // days until the disk is full
	HasScript  bool          `json:"hasScript"`
	Reported   int64         `json:"reported,omitempty"` // when its script sent something
	model.Numbers
}

func (a *App) viewOf(t model.Thing, now time.Time) (ThingView, error) {
	st := a.state(t.ID)
	v := ThingView{Thing: t, Server: t.IsServer(), Host: t.IsHost(), MS: st.MS, Numbers: st.Numbers, Why: st.Why, How: st.How, HasScript: a.secrets.Reports[t.ID] != "", At: a.ips[t.ID], TurnedOff: st.Off}
	v.PausedBy = a.pausedBy(t.ID, now)
	_, waits := a.waitsFor(t.ID, now)
	switch {
	case v.PausedBy != "":
		v.Status = "paused"
		v.PausedTill = a.settings.Paused[strings.TrimPrefix(v.PausedBy, "all")]
	case t.OkayOff && !st.FirstFail.IsZero():
		v.Status = "off"
	case a.isAway(t, now), st.Unknown && waits:
		v.Status = "away"
	case st.Unknown && a.asksDocker(t.ID, now):
		v.Status = "new"
	case st.Unknown:
		v.Status = "unknown"
	case !st.Known:
		v.Status = "new"
	case st.Down:
		v.Status = "down"
	case !st.FirstFail.IsZero():
		v.Status = "trying"
	default:
		v.Status = "working"
	}
	if v.Status != "working" && (v.Status != "paused" || st.Asleep) {
		v.MS, v.Numbers = nil, model.Numbers{}
	}
	if d, ok := a.domains[domainHost(t)]; ok {
		v.Domain = &d
	}
	since := now.AddDate(0, 0, -30)
	outages, err := a.store.Outages(t.ID, since)
	if err != nil {
		return v, err
	}
	v.Since = t.Since()
	v.Shown = a.settings.Show(t, v.Numbers)
	if v.Heat != nil && *v.Heat > float64(model.Or(t.Own.Heat, a.settings.Alerts.Heat)) {
		v.Hot = true
	}
	if t.Kind == model.KindProxmox {
		v.Backup = a.backups.Good[t.Address]
	}
	report := a.reports[t.ID]
	if !report.Waiting && !report.At.IsZero() {
		v.Reported = report.At.Unix()
	}
	v.NoHealth = a.settings.Alerts.Health && len(report.Drives) > 0 && report.Script == 2
	v.OldScript = t.IsHost() && !report.Waiting && now.Sub(report.At) < 5*time.Minute && report.Script < 2
	for i, o := range outages {
		end := now.Unix()
		if o.End != nil {
			end = *o.End
		}
		if i == 0 {
			v.Since = end
			if o.End == nil {
				v.Since = o.Start
			}
		}
		v.Downs++
		v.DownFor += end - max(o.Start, since.Unix())
	}
	return v, nil
}

type ProblemView struct {
	model.Problem
	Title   string   `json:"title"`
	Lines   []string `json:"lines"`
	Choices []string `json:"choices"`
	Next    string   `json:"next,omitempty"` // when the reminder comes, in words
}

func (a *App) view() (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	things := []ThingView{}
	for _, t := range a.settings.Things {
		v, err := a.viewOf(t, now)
		if err != nil {
			return nil, err
		}
		things = append(things, v)
	}
	problems := []ProblemView{}
	for _, p := range a.problems {
		if p.End == 0 {
			v := ProblemView{Problem: *p, Title: p.Title(a.settings.Look), Lines: p.Lines(a.settings), Choices: p.Choices(now)}
			if p.RemindAt > now.Unix() {
				v.Next = p.RemindWords(a.settings.Look, a.settings.Location())
			}
			v.Messages, v.Done, v.Tag = nil, nil, "" // the page does not need them
			problems = append(problems, v)
		}
	}
	// What is down comes first, then the oldest.
	slices.SortStableFunc(problems, func(x, y ProblemView) int {
		rank := func(p ProblemView) int {
			switch p.Kind {
			case model.IsBlind:
				return 0
			case model.IsDown:
				return 1
			}
			return 2
		}
		return cmp.Or(cmp.Compare(rank(x), rank(y)), cmp.Compare(x.Start, y.Start))
	})
	lately, err := a.lately(now)
	if err != nil {
		return nil, err
	}
	settings := model.CopyOf(a.settings)
	settings.Things = nil
	ways := a.wayViews()
	return map[string]any{
		"now": now.Unix(), "checked": a.checked.Unix(), "version": Version,
		"things": things, "problems": problems, "settings": settings,
		"ways": ways, "telegram": ways[model.Telegram], "update": a.updateView(), "watchKey": a.secrets.WatchKey,
		"links": a.links(), "fresh": a.newGuests(), "unsaved": a.unsaved(), "oldHealth": a.oldHealth(), "lately": lately,
		"proxmox": a.secrets.Proxmox != "", "size": a.store.Size(), "watchers": a.watchers(now), "before": a.beforeView(), "backup": a.backupView(now),
	}, nil
}

func (a *App) oneThing(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	id, now := r.PathValue("id"), time.Now()
	t, ok := a.settings.Thing(id)
	if !ok {
		return nil, errGone
	}
	v, err := a.viewOf(t, now)
	if err != nil {
		return nil, err
	}
	graphs := map[string][]*float64{}
	name := cmp.Or(r.URL.Query().Get("range"), "day")
	if name != "hour" && name != "day" {
		return nil, bad("Porchlight cannot draw that.")
	}
	span, err := a.store.Fit(name, []string{id}, a.settings.Often, now)
	if err != nil {
		return nil, err
	}
	names := []string{"time"}
	if t.IsServer() {
		names = []string{"cpu", "memory", "disk"}
		if t.IsHost() {
			names = append(names, "heat")
		}
	}
	some := func(v *float64) bool { return v != nil }
	lines, err := a.store.Lines(id, names, span, now)
	if err != nil {
		return nil, err
	}
	for what, line := range lines {
		if slices.ContainsFunc(line, some) {
			graphs[what] = line
		}
	}
	if t.IsServer() {
		if v.FullIn, err = a.fullIn(id, v.Disk, now); err != nil {
			return nil, err
		}
	}
	drives := map[string]map[string][]*float64{}
	health := map[string]model.HealthView{}
	for _, d := range v.Drives {
		lines, err := a.store.Lines(model.DriveKey(id, d.ID), []string{"disk", "heat"}, span, now)
		if err != nil {
			return nil, err
		}
		if isReal(d) && a.settings.Alerts.Health {
			health[d.ID] = a.record(id, d.ID).View(a.settings, now)
		}
		drives[d.ID] = map[string][]*float64{}
		for what, line := range lines {
			if slices.ContainsFunc(line, some) {
				drives[d.ID][what] = line
			}
		}
	}
	outages, err := a.store.Outages(id, now.AddDate(-1, 0, 0))
	if err != nil {
		return nil, err
	}
	gaps, err := a.store.Gaps(now.Add(-span.Length))
	if err != nil {
		return nil, err
	}
	notes, err := a.store.Notes(id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"thing": v, "graphs": graphs, "drives": drives, "health": health, "end": lineEnd(now, span), "step": span.Step, "outages": outages, "gaps": gaps, "notes": notes}, nil
}

func lineEnd(now time.Time, span store.Span) int64 { return now.Unix()/span.Step*span.Step + span.Step }

// fullIn guesses when a disk is full, from how it grew in the last two weeks.
func (a *App) fullIn(id string, disk *float64, now time.Time) (int, error) {
	if disk == nil {
		return 0, nil
	}
	line, err := a.store.Line(id, "disk", store.Span{Length: 14 * 24 * time.Hour, From: store.StepHour, Step: 86400}, now)
	if err != nil {
		return 0, err
	}
	first, at := 0.0, -1
	for i, v := range line {
		if v != nil {
			first, at = *v, i
			break
		}
	}
	days := len(line) - 1 - at
	if at < 0 || days < 3 || *disk-first < 0.5 {
		return 0, nil
	}
	left := (100 - *disk) / ((*disk - first) / float64(days))
	if left > 90 {
		return 0, nil
	}
	return max(1, int(math.Round(left))), nil
}

// mostLines is how many lines the page may ask for at once.
const mostLines = 40

func (a *App) historyFor(w http.ResponseWriter, r *http.Request) (any, error) {
	q := r.URL.Query()
	_, ok := store.Spans[q.Get("range")]
	what := q.Get("what")
	ids := strings.Split(q.Get("things"), ",")
	if !ok || store.Columns[what] == "" || len(ids) > mostLines {
		return nil, bad("Porchlight cannot draw that.")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	span, err := a.store.Fit(q.Get("range"), ids, a.settings.Often, now)
	if err != nil {
		return nil, err
	}
	lines, downs := map[string][]*float64{}, map[string][]store.Outage{}
	for _, id := range ids {
		thing, _, _ := strings.Cut(id, ":") // after it, a drive
		if _, ok := a.settings.Thing(thing); !ok {
			continue
		}
		var err error
		if lines[id], err = a.store.Line(id, what, span, now); err != nil {
			return nil, err
		}
		if downs[id], err = a.store.Outages(thing, now.Add(-span.Length)); err != nil {
			return nil, err
		}
	}
	gaps, err := a.store.Gaps(now.Add(-span.Length))
	if err != nil {
		return nil, err
	}
	return map[string]any{"end": lineEnd(now, span), "step": span.Step, "lines": lines, "downs": downs, "gaps": gaps}, nil
}
