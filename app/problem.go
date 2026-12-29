package app

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

func (a *App) problem(thing, kind, graph string) *model.Problem {
	for _, p := range a.problems {
		if p.Thing == thing && p.Kind == kind && p.Graph == graph && p.End == 0 {
			return p
		}
	}
	return nil
}

func (a *App) openProblem(p *model.Problem) *model.Problem {
	a.problems = append(a.problems, p)
	a.save(p)
	logs.Info("problem", p.Title(a.settings.Look))
	return p
}

func (a *App) endProblem(p *model.Problem, now time.Time) {
	p.End = now.Unix()
	a.save(p)
	logs.Info("problem", p.Title(a.settings.Look))
}

func (a *App) save(p *model.Problem) {
	if err := a.store.SaveProblem(p); err != nil {
		logs.Error("history", "could not save a problem", err)
	}
}

// pausedBy tells what holds this thing in a pause: itself, something it runs on,
// or "all". Empty means it is not paused.
func (a *App) pausedBy(id string, now time.Time) string {
	if now.Unix() < a.settings.Paused[""] {
		return "all"
	}
	for _, one := range append([]string{id}, a.settings.Parents(id)...) {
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
	for _, parent := range a.settings.Parents(id) {
		t, _ := a.settings.Thing(parent)
		if st := a.states[parent]; st != nil && !st.FirstFail.IsZero() && !t.OkayOff {
			top, found = parent, true
		}
	}
	return top, found
}

func (a *App) judgeDown(now time.Time) {
	blind := a.state(model.BlindID)
	if p := a.problem(model.BlindID, model.IsBlind, ""); p == nil && blind.Down {
		a.openProblem(&model.Problem{Thing: model.BlindID, Name: "Porchlight", Kind: model.IsBlind, Start: blind.FirstFail.Unix()})
	} else if p != nil && blind.FirstFail.IsZero() {
		a.endProblem(p, now)
	}

	var fresh []*model.Problem
	for _, t := range a.settings.Things {
		st := a.state(t.ID)
		own := a.problem(t.ID, model.IsDown, "")
		if own != nil && (st.FirstFail.IsZero() && !own.Flaps || t.OkayOff || own.Flaps && a.pausedBy(t.ID, now) != "") {
			own.Allowed = t.OkayOff
			own.Paused = a.pausedBy(t.ID, now) != ""
			a.endProblem(own, now)
			continue
		}
		if own != nil && own.Flaps {
			a.judgeFlaps(own, st, now)
			continue
		}
		if own != nil && !st.Unknown && own.Side != st.How {
			own.Side, own.Why = st.How, st.Why // it broke in another way
			a.save(own)
		}
		if !st.Down || t.OkayOff || own != nil || st.Unknown {
			continue
		}
		if parent, ok := a.failingParent(t.ID); ok {
			// Part of a bigger problem. If that one is not sure yet, wait for it.
			if p := a.problem(parent, model.IsDown, ""); p != nil && !slices.Contains(p.Members, t.Name) {
				p.Members = append(p.Members, t.Name)
				a.save(p)
			}
			continue
		}
		if a.parentJustBack(t.ID, now) {
			continue
		}
		p := &model.Problem{Thing: t.ID, Name: t.Name, Kind: model.IsDown, Start: st.FirstFail.Unix(), Why: st.Why, Side: st.How, Fix: t.Fix}
		p.Clue = a.clue(t.ID, st.FirstFail)
		for _, child := range a.settings.Things {
			cst := a.states[child.ID]
			if cst != nil && cst.Down && !cst.Unknown && !child.OkayOff && slices.Contains(a.settings.Parents(child.ID), t.ID) && a.problem(child.ID, model.IsDown, "") == nil {
				p.Members = append(p.Members, child.Name)
			}
		}
		if start, times := a.downsOf(t.ID, st, now); times >= flapsAt {
			p.Flaps, p.Times, p.Start, p.Clue = true, times, start, ""
		}
		a.openProblem(p)
		if !p.Flaps {
			fresh = append(fresh, p)
		}
	}
	a.tellTogether(fresh, now)
	for _, p := range a.problems {
		if _, ok := a.settings.Thing(p.Thing); !ok && p.End == 0 && !p.Apart() {
			p.Removed = true
			a.endProblem(p, now)
		}
	}
	a.judgeMany(now)
	a.problems = slices.DeleteFunc(a.problems, func(p *model.Problem) bool { return p.End != 0 && p.Told })
}

// parentJustBack gives apps three minutes to start after their server came back.
func (a *App) parentJustBack(id string, now time.Time) bool {
	for _, parent := range a.settings.Parents(id) {
		if st := a.states[parent]; st != nil && !st.BackAt.IsZero() && now.Sub(st.BackAt) < 3*time.Minute {
			return true
		}
	}
	return false
}

// clue looks at the ten minutes before it broke. It says what it saw, never why.
func (a *App) clue(id string, broke time.Time) string {
	for _, server := range append([]string{id}, a.settings.Parents(id)...) {
		t, _ := a.settings.Thing(server)
		if !t.IsServer() {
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
			rows, err := a.store.Line(server, look.what, store.Span{Length: 10 * time.Minute, From: store.StepRaw, Step: 60}, broke)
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
		number(model.IsDisk, st.Disk, float64(model.Or(t.Own.Disk, alerts.Disk)), 30*time.Second)
		number(model.IsMemory, st.Memory, float64(model.Or(t.Own.Memory, alerts.Memory)), 10*time.Minute)
		number(model.IsHeat, st.Heat, float64(model.Or(t.Own.Heat, alerts.Heat)), 2*time.Minute)
		cpu := st.CPU
		if alerts.CPUFor == 0 {
			cpu = nil
		}
		number(model.IsCPU, cpu, 90, time.Duration(alerts.CPUFor)*time.Minute)
		a.judgeDrives(t, st, now)
		a.judgeHealth(t, st, now)

		if t.Kind == model.KindWebsite || t.Kind == model.KindDNS {
			a.judgeSlow(t, now)
		}
		cert := a.problem(t.ID, model.IsCert, "")
		days := float64(st.CertEnd-now.Unix()) / 86400
		soon := alerts.Cert && st.CertEnd != 0 && days < 14 && !check.IsLocal(t.Address)
		if cert == nil && soon {
			a.openProblem(&model.Problem{Thing: t.ID, Name: t.Name, Kind: model.IsCert, Start: now.Unix(), Value: math.Floor(max(days, 0))})
		} else if cert != nil && !soon {
			a.endProblem(cert, now)
		} else if left := math.Floor(max(days, 0)); cert != nil && left != cert.Value {
			if left <= 1 && cert.Value > 1 {
				cert.Again() // the last day
			}
			cert.Value = left
			a.save(cert)
		}
	}
}

// calmFor is how long a number has to be good again. One that moves around its limit would
// send a message every few minutes.
const calmFor = 5 * time.Minute

// calm tells if a problem with a number is over. A disk does not go up and down by itself.
func (a *App) calm(key, kind string, gone, good bool, now time.Time) bool {
	long := calmFor
	if kind == model.IsDisk {
		long = 0
	}
	return gone || a.lasted(key+" calm", good, long, now)
}

// veryFull is when a full disk needs another message.
const veryFull = 95

// gotWorse says it again when the owner heard "85%" and it is 95% now.
func (a *App) gotWorse(p *model.Problem) {
	if p.Kind == model.IsDisk && p.Value >= veryFull && !p.Worse {
		p.Worse = true
		p.Again()
		a.save(p)
	}
}

// judgeNumber opens a problem when a number is too high for too long. part is a drive, or empty.
func (a *App) judgeNumber(t model.Thing, kind, part, name string, v *float64, limit float64, long time.Duration, now time.Time) {
	key := t.ID + " " + kind + " " + part
	p := a.problem(t.ID, kind, part)
	high := v != nil && *v > limit
	start := a.lasted(key, high, long, now)
	switch {
	case p == nil && start:
		a.openProblem(&model.Problem{Thing: t.ID, Name: name, Kind: kind, Graph: part, Start: a.over[key].Unix(), Value: *v, Limit: limit, Fix: t.Fix, Worse: kind == model.IsDisk && *v >= veryFull, Clue: a.reason(t, kind, nil, *v, limit, now)})
	case p != nil && a.calm(key, kind, v == nil, v != nil && *v < limit-1, now):
		a.endProblem(p, now)
	case p != nil && v != nil && *v > p.Value:
		p.Value = *v
		a.gotWorse(p)
	}
}

// judgeSlow compares the last ten minutes with a normal week.
func (a *App) judgeSlow(t model.Thing, now time.Time) {
	p := a.problem(t.ID, model.IsSlow, "")
	if !a.settings.Alerts.Slow {
		if p != nil {
			a.endProblem(p, now)
		}
		return
	}
	recent, all := 0.0, a.state(t.ID).Recent
	for _, s := range all {
		recent += s.ms / float64(len(all))
	}
	if len(all) < 5 || (p == nil && (recent < 300 || a.away.ran < a.away.calm)) {
		return // under 0.3 seconds nobody notices
	}
	usual, hours, err := a.store.Usual(t.ID, now)
	if err != nil || hours < 24 {
		return
	}
	switch {
	case p == nil && recent > usual*3:
		a.openProblem(&model.Problem{Thing: t.ID, Name: t.Name, Kind: model.IsSlow, Start: now.Add(-10 * time.Minute).Unix(), Value: recent, Limit: usual})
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
			t, ok := a.settings.Thing(id)
			st := a.states[id]
			if !ok || st == nil || !st.Known {
				continue
			}
			name, graph, v := t.Name, g.ID, st.number(g.What)
			if isDrive {
				name, graph, v = "", g.ID+":"+drive, nil
				for _, d := range st.Drives {
					if d.ID == drive && !d.Gone {
						name, v = t.Name+": "+d.Name, d.Number(g.What)
					}
				}
			}
			alive[graph+id] = true
			p := a.problem(id, model.IsGraph, graph)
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
				a.openProblem(&model.Problem{Thing: id, Name: name, Kind: model.IsGraph, Graph: graph, Why: g.What, Side: g.Side, Start: a.over[key].Unix(), Value: *v, Limit: g.Limit})
			} else if p != nil && a.calm(key, model.IsGraph, false, !beyond(*v), now) {
				a.endProblem(p, now)
			}
		}
	}
	for _, p := range a.problems {
		if p.Kind == model.IsGraph && p.End == 0 && !alive[p.Graph+p.Thing] {
			p.Removed = true
			a.endProblem(p, now)
		}
	}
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
