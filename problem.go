package main

import (
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"time"
)

const blindID = "porchlight"

// Kinds of problems.
const (
	isDown   = "down"
	isBlind  = "blind"
	isDisk   = "disk"
	isMemory = "memory"
	isHeat   = "heat"
	isCPU    = "cpu"
	isSlow   = "slow"
	isCert   = "cert"
	isGraph  = "graph"
	isGone   = "gone"
	isBackup = "backup"
)

// Problem is one thing to fix. One problem is always one message.
type Problem struct {
	ID       int64    `json:"id"`
	Thing    string   `json:"thing"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Graph    string   `json:"graph,omitempty"` // which graph or drive
	Start    int64    `json:"start"`
	End      int64    `json:"end,omitempty"`
	Members  []string `json:"members,omitempty"` // names of what stopped with it
	Why      string   `json:"why,omitempty"`
	Details  []string `json:"details,omitempty"` // one line for each backup or drive
	Drives   []string `json:"drives,omitempty"`
	Clue     string   `json:"clue,omitempty"`
	Fix      string   `json:"fix,omitempty"`
	Value    float64  `json:"value,omitempty"`
	Limit    float64  `json:"limit,omitempty"`
	Side     string   `json:"side,omitempty"`
	Known    bool     `json:"known"`
	Removed  bool     `json:"removed,omitempty"`
	Paused   bool     `json:"paused,omitempty"`  // the owner is working on it
	Allowed  bool     `json:"allowed,omitempty"` // the owner said it may be off
	Message  int64    `json:"message,omitempty"` // the message in Telegram
	Sent     string   `json:"sent,omitempty"`    // what that message says now
	SentAt   int64    `json:"sentAt,omitempty"`
	Told     bool     `json:"told"` // the last word was said
	Reminded int64    `json:"reminded,omitempty"`
}

func (a *App) problem(thing, kind, graph string) *Problem {
	for _, p := range a.problems {
		if p.Thing == thing && p.Kind == kind && p.Graph == graph && p.End == 0 {
			return p
		}
	}
	return nil
}

func (a *App) openProblem(p *Problem) *Problem {
	a.problems = append(a.problems, p)
	a.save(p)
	return p
}

func (a *App) endProblem(p *Problem, now time.Time) {
	p.End = now.Unix()
	a.save(p)
}

func (a *App) save(p *Problem) {
	if err := a.store.saveProblem(p); err != nil {
		log.Println("could not save a problem:", err)
	}
}

// pausedBy tells what holds this thing in a pause: itself, something it runs on,
// or "all". Empty means it is not paused.
func (a *App) pausedBy(id string, now time.Time) string {
	if now.Unix() < a.settings.Paused[""] {
		return "all"
	}
	for _, one := range append([]string{id}, a.settings.parents(id)...) {
		if now.Unix() < a.settings.Paused[one] {
			return one
		}
	}
	return ""
}

// failingParent finds the highest thing above this one that also fails.
// That one is the real problem.
func (a *App) failingParent(id string) (string, bool) {
	top, found := "", false
	for _, parent := range a.settings.parents(id) {
		t, _ := a.settings.thing(parent)
		if st := a.states[parent]; st != nil && !st.FirstFail.IsZero() && !t.OkayOff {
			top, found = parent, true
		}
	}
	return top, found
}

func (a *App) judgeDown(now time.Time) {
	blind := a.state(blindID)
	if p := a.problem(blindID, isBlind, ""); p == nil && blind.Down {
		a.openProblem(&Problem{Thing: blindID, Name: "Porchlight", Kind: isBlind, Start: blind.FirstFail.Unix()})
	} else if p != nil && blind.FirstFail.IsZero() {
		a.endProblem(p, now)
	}

	for _, t := range a.settings.Things {
		st := a.state(t.ID)
		own := a.problem(t.ID, isDown, "")
		if own != nil && (st.FirstFail.IsZero() || t.OkayOff) {
			own.Allowed = t.OkayOff
			own.Paused = a.pausedBy(t.ID, now) != ""
			a.endProblem(own, now)
			continue
		}
		if !st.Down || t.OkayOff || own != nil || st.Unknown {
			continue
		}
		if parent, ok := a.failingParent(t.ID); ok {
			// Part of a bigger problem. If that one is not sure yet, wait for it.
			if p := a.problem(parent, isDown, ""); p != nil && !slices.Contains(p.Members, t.Name) {
				p.Members = append(p.Members, t.Name)
				a.save(p)
			}
			continue
		}
		if a.parentJustBack(t.ID, now) {
			continue
		}
		p := &Problem{Thing: t.ID, Name: t.Name, Kind: isDown, Start: st.FirstFail.Unix(), Why: st.Why, Fix: t.Fix}
		p.Clue = a.clue(t.ID, st.FirstFail)
		for _, child := range a.settings.Things {
			cst := a.states[child.ID]
			if cst != nil && cst.Down && !cst.Unknown && !child.OkayOff && slices.Contains(a.settings.parents(child.ID), t.ID) && a.problem(child.ID, isDown, "") == nil {
				p.Members = append(p.Members, child.Name)
			}
		}
		a.openProblem(p)
	}
	for _, p := range a.problems {
		if _, ok := a.settings.thing(p.Thing); !ok && p.End == 0 && p.Kind != isBlind && p.Kind != isGraph && p.Kind != isBackup {
			p.Removed = true
			a.endProblem(p, now)
		}
	}
	a.problems = slices.DeleteFunc(a.problems, func(p *Problem) bool { return p.End != 0 && p.Told })
}

// parentJustBack gives apps three minutes to start after their server came back.
func (a *App) parentJustBack(id string, now time.Time) bool {
	for _, parent := range a.settings.parents(id) {
		if st := a.states[parent]; st != nil && !st.BackAt.IsZero() && now.Sub(st.BackAt) < 3*time.Minute {
			return true
		}
	}
	return false
}

// clue looks at the ten minutes before it broke. It says what it saw, never why.
func (a *App) clue(id string, broke time.Time) string {
	for _, server := range append([]string{id}, a.settings.parents(id)...) {
		t, _ := a.settings.thing(server)
		if !t.isServer() {
			continue
		}
		on := ""
		if server != id {
			on = " on " + t.Name
		}
		for _, look := range []struct {
			what, words string
			high        float64
		}{{"memory", "memory", 90}, {"disk", "the disk", 95}, {"cpu", "the CPU", 95}, {"heat", "the temperature", 90}} {
			var most float64
			rows, err := a.store.line(server, look.what, Span{10 * time.Minute, stepRaw, 60}, broke)
			if err != nil {
				return ""
			}
			for _, v := range rows {
				if v != nil {
					most = max(most, *v)
				}
			}
			if most >= look.high {
				unit := "%"
				if look.what == "heat" {
					unit = " °C"
				}
				return fmt.Sprintf("Just before, %s%s was at %.0f%s.", look.words, on, most, unit)
			}
		}
		return ""
	}
	return ""
}

// lasted tells if something has been true for long enough.
func (a *App) lasted(key string, yes bool, long time.Duration, now time.Time) bool {
	if !yes {
		delete(a.over, key)
		return false
	}
	if a.over[key].IsZero() {
		a.over[key] = now
	}
	return now.Sub(a.over[key]) >= long
}

func (a *App) judgeNumbers(now time.Time) {
	alerts := a.settings.Alerts
	for _, t := range a.settings.Things {
		st := a.state(t.ID)
		if a.pausedBy(t.ID, now) != "" {
			for _, p := range a.problems {
				if p.Thing == t.ID && p.End == 0 {
					p.Paused = true
					a.endProblem(p, now)
				}
			}
			continue
		}
		if !st.Known || st.Unknown || !st.FirstFail.IsZero() || t.OkayOff {
			continue
		}
		number := func(kind string, v *float64, limit float64, long time.Duration) {
			a.judgeNumber(t, kind, "", t.Name, v, limit, long, now)
		}
		number(isDisk, st.Disk, float64(or(t.Own.Disk, alerts.Disk)), 30*time.Second)
		number(isMemory, st.Memory, float64(or(t.Own.Memory, alerts.Memory)), 10*time.Minute)
		number(isHeat, st.Heat, float64(or(t.Own.Heat, alerts.Heat)), 2*time.Minute)
		cpu := st.CPU
		if alerts.CPUFor == 0 {
			cpu = nil
		}
		number(isCPU, cpu, 90, time.Duration(alerts.CPUFor)*time.Minute)
		a.judgeDrives(t, st, now)

		if t.Kind == KindWebsite || t.Kind == KindDNS {
			a.judgeSlow(t, now)
		}
		cert := a.problem(t.ID, isCert, "")
		days := float64(st.CertEnd-now.Unix()) / 86400
		soon := alerts.Cert && st.CertEnd != 0 && days < 14 && !isLocal(t.Address)
		if cert == nil && soon {
			a.openProblem(&Problem{Thing: t.ID, Name: t.Name, Kind: isCert, Start: now.Unix(), Value: math.Floor(max(days, 0))})
		} else if cert != nil && !soon {
			a.endProblem(cert, now)
		}
	}
}

// judgeNumber opens a problem when a number is too high for too long. part is a drive, or empty.
func (a *App) judgeNumber(t Thing, kind, part, name string, v *float64, limit float64, long time.Duration, now time.Time) {
	key := t.ID + " " + kind + " " + part
	p := a.problem(t.ID, kind, part)
	high := v != nil && *v > limit
	start := a.lasted(key, high, long, now)
	switch {
	case p == nil && start:
		a.openProblem(&Problem{Thing: t.ID, Name: name, Kind: kind, Graph: part, Start: a.over[key].Unix(), Value: *v, Limit: limit, Fix: t.Fix})
	case p != nil && (v == nil || *v < limit-1):
		a.endProblem(p, now)
	case p != nil && *v > p.Value:
		p.Value = *v
	}
}

// judgeSlow compares the last ten minutes with a normal week.
func (a *App) judgeSlow(t Thing, now time.Time) {
	p := a.problem(t.ID, isSlow, "")
	if !a.settings.Alerts.Slow {
		if p != nil {
			a.endProblem(p, now)
		}
		return
	}
	recent, n, err := a.store.average(t.ID, "time", now.Add(-10*time.Minute), now)
	if err != nil || n < 5 || (p == nil && recent < 300) {
		return // under 0.3 seconds nobody notices
	}
	usual, hours, err := a.store.usual(t.ID, now)
	if err != nil || hours < 24 {
		return
	}
	switch {
	case p == nil && recent > usual*3:
		a.openProblem(&Problem{Thing: t.ID, Name: t.Name, Kind: isSlow, Start: now.Add(-10 * time.Minute).Unix(), Value: recent, Limit: usual})
	case p != nil && recent < max(usual*2, 200):
		a.endProblem(p, now)
	}
}

// judgeGraphs looks at the graphs that should warn. A short spike is not enough.
func (a *App) judgeGraphs(now time.Time) {
	alive := map[string]bool{}
	for _, g := range a.settings.Graphs {
		if !g.Warn {
			continue
		}
		for _, key := range g.Things {
			id, drive, isDrive := strings.Cut(key, ":")
			t, ok := a.settings.thing(id)
			st := a.states[id]
			if !ok || st == nil || !st.Known {
				continue
			}
			name, graph, v := t.Name, g.ID, st.number(g.What)
			if isDrive {
				name, graph, v = "", g.ID+":"+drive, nil
				for _, d := range st.Drives {
					if d.ID == drive && !d.Gone {
						name, v = t.Name+": "+d.Name, d.number(g.What)
					}
				}
			}
			alive[graph+id] = true
			p := a.problem(id, isGraph, graph)
			if v == nil || !st.FirstFail.IsZero() || st.Unknown || a.pausedBy(id, now) != "" {
				continue
			}
			beyond := func(v float64) bool {
				if g.Side == "below" {
					return v < g.Limit
				}
				return v > g.Limit
			}
			key := id + " graph " + graph
			if a.lasted(key, beyond(*v), 2*time.Minute, now) && p == nil {
				a.openProblem(&Problem{Thing: id, Name: name, Kind: isGraph, Graph: graph, Why: g.What, Side: g.Side, Start: a.over[key].Unix(), Value: *v, Limit: g.Limit})
			} else if p != nil && !beyond(*v) {
				a.endProblem(p, now)
			}
		}
	}
	for _, p := range a.problems {
		if p.Kind == isGraph && p.End == 0 && !alive[p.Graph+p.Thing] {
			p.Removed = true
			a.endProblem(p, now)
		}
	}
}

func (d Drive) number(what string) *float64 {
	switch what {
	case "disk":
		return d.Disk
	case "heat":
		return d.Heat
	}
	return nil
}

func (s *State) number(what string) *float64 {
	switch what {
	case "cpu":
		return s.CPU
	case "memory":
		return s.Memory
	case "disk":
		return s.Disk
	case "heat":
		return s.Heat
	case "time":
		return s.MS
	}
	return nil
}

// title is the first line of the message, and the sentence on the main page.
func (p *Problem) title(look Look) string {
	is := " is "
	if len(p.Drives) > 1 {
		is = " are "
	}
	if p.End != 0 {
		switch {
		case p.Removed:
			return p.Name + is + "not watched any more"
		case p.Paused:
			return p.Name + is + "paused"
		case p.Allowed:
			return p.Name + is + "okay to be off"
		case p.Kind == isDown:
			return p.Name + is + "working again"
		case p.Kind == isGone:
			return p.Name + is + "back"
		case p.Kind == isBackup:
			return "The backups are fine again"
		case p.Kind == isBlind:
			return "Porchlight can see your network again"
		case p.Kind == isSlow:
			return p.Name + is + "as fast as usual again"
		case p.Kind == isCert:
			return p.Name + " has a good certificate again"
		}
		return p.Name + is + "fine again"
	}
	value := fmt.Sprintf("%.0f%%", p.Value)
	if p.Kind == isBackup {
		if len(p.Members) == 1 {
			return p.Members[0] + " has no fresh backup"
		}
		return count(len(p.Members), "server") + " have no fresh backup"
	}
	switch p.Kind {
	case isDown:
		return p.Name + is + "down"
	case isBlind:
		return "Porchlight cannot reach your network"
	case isDisk:
		return p.Name + is + "almost full (" + value + ")"
	case isMemory:
		return p.Name + is + "low on memory (" + value + " used)"
	case isGone:
		return p.Name + is + "gone"
	case isHeat:
		return p.Name + is + "hot (" + heatWords(p.Value, look) + ")"
	case isCPU:
		return p.Name + is + "very busy"
	case isSlow:
		return p.Name + is + "slower than usual"
	case isCert:
		return p.Name + "'s certificate stops working in " + count(int(p.Value), "day")
	case isGraph:
		what := map[string]string{"cpu": "CPU", "memory": "memory", "disk": "disk", "heat": "temperature", "time": "answer time"}[p.Why]
		side := "above"
		if p.Side == "below" {
			side = "below"
		}
		return fmt.Sprintf("%s: %s is %s %s", p.Name, what, side, valueWords(p.Why, p.Limit, look))
	}
	return p.Name
}

// lines are the details under the title.
func (p *Problem) lines(s Settings) []string {
	var out []string
	zone := s.location()
	start := time.Unix(p.Start, 0).In(zone)
	if p.Paused {
		return []string{"You are working on it, so there are no messages until the pause is over."}
	}
	if p.Allowed {
		return []string{"You will not hear about it when it is off."}
	}
	if p.Kind == isBackup {
		if p.End != 0 {
			return nil
		}
		return p.Details
	}
	if p.End != 0 {
		end := time.Unix(p.End, 0).In(zone)
		if p.Kind == isDown {
			out = append(out, fmt.Sprintf("It was down for %s, from %s to %s.", spanWords(end.Sub(start)), clockWords(start, s.Look), clockWords(end, s.Look)))
		} else if p.Kind != isCert {
			out = append(out, fmt.Sprintf("It took %s, from %s to %s.", spanWords(end.Sub(start)), clockWords(start, s.Look), clockWords(end, s.Look)))
		}
	} else if p.Kind != isCert {
		out = append(out, "Since "+clockWords(start, s.Look)+".")
	}
	if p.End == 0 && p.Kind == isDown && p.Why != "" {
		out = append(out, p.Why)
	}
	if len(p.Drives) > 1 && p.End == 0 {
		out = append(out, p.Details...)
	}
	if p.Kind == isGone && p.End == 0 {
		what := "this drive"
		if len(p.Drives) > 1 {
			what = "them"
		}
		out = append(out, "The server does not see "+what+" any more. Check the cables and the health.")
	}
	if p.Kind == isSlow && p.End == 0 {
		out = append(out, fmt.Sprintf("It answers in %s, normally %s.", msWords(p.Value), msWords(p.Limit)))
	}
	if len(p.Members) > 0 {
		out = append(out, "Stopped with it: "+strings.Join(p.Members, ", ")+".")
	}
	if p.Clue != "" {
		out = append(out, p.Clue)
	}
	return out
}
