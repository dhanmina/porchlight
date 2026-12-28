package app

import (
	"slices"
	"time"

	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

// Many messages at once are as bad as none. What goes up and down is one problem, and so are
// many things that break in the same moment.

const (
	flapsAt    = 3                // times down in one hour
	steadyFor  = 30 * time.Minute // then we trust it again
	staysDown  = 10 * time.Minute // then it is not up and down any more, only down
	togetherAt = 3                // things in about a minute
)

// downsOf counts how often it went down in the last hour, with now, and since when.
func (a *App) downsOf(id string, st *State, now time.Time) (start int64, times int) {
	list, err := a.store.Outages(id, now.Add(-time.Hour))
	if err != nil {
		logs.Error("history", "could not read how often something was down", err)
		return 0, 0
	}
	start = st.FirstFail.Unix()
	since := now.Add(-time.Hour).Unix()
	for _, o := range list {
		if o.Start >= since {
			start, times = min(start, o.Start), times+1
		}
	}
	return start, times
}

// judgeFlaps goes on with something that goes up and down.
func (a *App) judgeFlaps(p *model.Problem, st *State, now time.Time) {
	switch {
	case st.Unknown:
	case !st.FirstFail.IsZero():
		if st.Down && now.Sub(st.FirstFail) >= staysDown {
			p.Side, p.Steady = model.Stays, st.FirstFail.Unix() // now it is a normal one, with its own message
			a.endProblem(p, now)
			t, _ := a.settings.Thing(p.Thing)
			a.openProblem(&model.Problem{Thing: p.Thing, Name: p.Name, Kind: model.IsDown, Start: st.FirstFail.Unix(), Why: st.Why, Side: st.How, Fix: t.Fix})
			return
		}
		if st.Down && p.Steady != 0 {
			p.Steady, p.Times = 0, p.Times+1
			a.save(p)
		}
	case p.Steady == 0:
		p.Steady = now.Unix()
		a.save(p)
	case now.Unix()-p.Steady >= int64(steadyFor/time.Second):
		a.endProblem(p, now)
	}
}

const manyID = "many"

// tellTogether makes one message for what broke in the same round of checks.
func (a *App) tellTogether(fresh []*model.Problem, now time.Time) {
	if len(fresh) < 2 {
		return
	}
	// Some notice it one round of checks earlier than the others, and have their message already.
	count := 0
	for _, p := range a.problems {
		if p.Kind == model.IsDown && p.End == 0 && p.Batch == 0 && !p.Flaps && now.Sub(time.Unix(p.Start, 0)) < 3*time.Minute {
			count++
		}
	}
	if count < togetherAt {
		return
	}
	all := &model.Problem{Thing: manyID, Name: "Many things", Kind: model.IsMany, Start: fresh[0].Start}
	for _, p := range fresh {
		all.Start = min(all.Start, p.Start)
		all.Parts = append(all.Parts, model.Part{ID: p.ID, Name: p.Name})
	}
	a.openProblem(all)
	for _, p := range fresh {
		p.Batch = all.ID
		a.save(p)
	}
}

// judgeMany ends one message for many when all of them are over.
func (a *App) judgeMany(now time.Time) {
	for _, all := range a.problems {
		if all.Kind != model.IsMany || all.End != 0 {
			continue
		}
		left, removed, changed := 0, true, false
		all.Parts = slices.Clone(all.Parts)
		for i := range all.Parts {
			one := &all.Parts[i]
			if one.Over {
				removed = false
				continue
			}
			at := slices.IndexFunc(a.problems, func(p *model.Problem) bool { return p.ID == one.ID })
			if at >= 0 && a.problems[at].End == 0 {
				left++
				continue
			}
			one.Over, changed = true, true
			removed = removed && at >= 0 && !a.problems[at].Finished()
		}
		if left == 0 {
			all.Paused = removed // nothing came back, the owner took all of them away
			a.endProblem(all, now)
		} else if changed {
			a.save(all)
		}
	}
}
