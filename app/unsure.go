package app

import (
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

// "Cannot tell" is a problem too when it lasts. Without this, a container could be gone for
// weeks and nobody would hear about it.

const (
	unsureFor  = 10 * time.Minute
	watcherOut = time.Hour
	goneFor    = 7 * 24 * time.Hour // the owner heard about it, so it does not come back
)

func (a *App) judgeUnsure(now time.Time) {
	blind := !a.state(model.BlindID).FirstFail.IsZero()
	var gone []string
	docker, proxmox := false, false
	hostDown := slices.ContainsFunc(a.settings.Things, func(t model.Thing) bool {
		return t.Kind == model.KindProxmox && t.IsHost() && !a.state(t.ID).FirstFail.IsZero()
	})
	silent := a.docker.At.IsZero() || now.Sub(a.docker.At) > newsLasts
	for _, t := range a.settings.Things {
		st := a.state(t.ID)
		if !st.Unknown || now.Sub(st.Unsure) < unsureFor || t.OkayOff || a.pausedBy(t.ID, now) != "" || a.isAway(t, now) {
			continue
		}
		switch t.Kind {
		case model.KindContainer:
			if _, there := a.container(t.Address); silent {
				docker = true
			} else if !there {
				gone = append(gone, t.Name)
			}
		case model.KindProxmox:
			proxmox = proxmox || a.secrets.Proxmox != "" && !hostDown && !blind
		}
	}
	a.lost(model.LostDocker, docker, nil, "Its helper, porchlight-updater, does not answer.", now)
	a.lost(model.LostProxmox, proxmox, nil, "Proxmox does not answer.", now)
	if !silent { // else nobody knows if they are back
		a.lost(model.LostGone, len(gone) > 0, gone, "", now)
		if p := a.problem("lost-"+model.LostGone, model.IsLost, ""); p != nil && now.Unix()-p.Start >= int64(goneFor/time.Second) {
			if err := a.forgetContainers(p, now); err != nil {
				logs.Error("docker", "could not forget a container", err)
			}
		}
	}
}

// forgetContainers takes containers off the list that Docker does not have any more.
func (a *App) forgetContainers(p *model.Problem, now time.Time) error {
	p.Removed = true
	a.endProblem(p, now)
	for _, t := range slices.Clone(a.settings.Things) {
		if _, there := a.container(t.Address); t.Kind == model.KindContainer && !there && slices.Contains(p.Members, t.Name) {
			if err := a.remove(t.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *App) lost(side string, yes bool, names []string, why string, now time.Time) {
	id := "lost-" + side
	p := a.problem(id, model.IsLost, "")
	switch {
	case yes && p == nil:
		a.openProblem(&model.Problem{Thing: id, Name: "Porchlight", Kind: model.IsLost, Side: side, Members: names, Why: why, Start: now.Add(-unsureFor).Unix()})
	case !yes && p != nil:
		// Taken out of Porchlight is not "back".
		p.Removed = side == model.LostGone && !slices.ContainsFunc(a.settings.Things, func(t model.Thing) bool { return slices.Contains(p.Members, t.Name) })
		a.endProblem(p, now)
	case yes && !slices.Equal(p.Members, names):
		if p.Handled(now) && !model.Knows(p.Members, names) {
			p.Again()
		}
		p.Members = names
		a.save(p)
	}
}

// judgeWatchers tells when a device does not watch Porchlight any more. Nobody would say
// that Porchlight stopped then.
func (a *App) judgeWatchers(now time.Time) {
	silent := map[string]int64{}
	others := 0
	for _, w := range a.watchers(now) {
		if now.Unix()-w.Last >= int64(watcherOut/time.Second) && now.Sub(started) >= watcherOut {
			silent[w.Name] = w.Last
		} else {
			others++
		}
	}
	for name, last := range silent {
		if a.problem("watch-"+name, model.IsWatch, "") == nil {
			why := "If Porchlight stops, nobody tells you now."
			if others > 0 {
				why = "Another device still watches it."
			}
			a.openProblem(&model.Problem{Thing: "watch-" + name, Name: name, Kind: model.IsWatch, Why: why, Start: max(last, started.Unix())})
		}
	}
	for _, p := range a.problems {
		name, ours := strings.CutPrefix(p.Thing, "watch-")
		if !ours || p.Kind != model.IsWatch || p.End != 0 {
			continue
		}
		if _, still := silent[name]; !still {
			_, known := a.secrets.Watchers[name]
			p.Removed = !known
			a.endProblem(p, now)
		}
	}
}
