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
)

// A number that is too high needs a reason. This looks for one in the other numbers, and only
// says what it sees: never "maybe", and "cannot see why" when there is nothing.

const (
	enoughHours = 24       // of history, before anything is called normal
	warmer      = 3.0      // degrees above its own week
	busier      = 25.0     // points of the CPU above its week
	moves       = 20 << 20 // bytes in a second, of one container or VM
	lookBack    = 30 * time.Minute
)

// flow is how much a container or VM read and wrote since it started.
type flow struct {
	at    time.Time
	bytes int64
}

// remember keeps the last half hour of each guest. The caller holds the lock.
func (a *App) rememberFlow(guests []check.Guest, now time.Time) {
	fresh := map[string][]flow{}
	for _, g := range guests {
		if g.Type == "node" || !g.Up {
			continue
		}
		list := slices.DeleteFunc(slices.Clone(a.flows[g.Ref]), func(f flow) bool { return now.Sub(f.at) > lookBack+time.Minute || f.at.After(now) || f.bytes > g.Moved })
		fresh[g.Ref] = append(list, flow{now, g.Moved})
	}
	a.flows = fresh
}

// mover is who reads and writes a lot since when, or nobody.
func (a *App) mover(node string) (name string, since time.Time) {
	most := 0.0
	for _, g := range a.guests {
		list := a.flows[g.Ref]
		if g.Node != node || len(list) < 2 {
			continue
		}
		// From the newest back, as long as it is a lot in each part of about two minutes.
		start, last := len(list)-1, list[len(list)-1]
		for i := len(list) - 2; i >= 0; i-- {
			long := list[start].at.Sub(list[i].at)
			if long < 2*time.Minute {
				continue
			}
			if float64(list[start].bytes-list[i].bytes)/long.Seconds() < moves {
				break
			}
			start = i
		}
		long := last.at.Sub(list[start].at).Seconds()
		if long < 240 {
			continue
		}
		if speed := float64(last.bytes-list[start].bytes) / long; speed > most {
			most, name, since = speed, g.Name, list[start].at
		}
	}
	return name, since
}

// week is how a number was before this began.
func (a *App) week(key, what string, now time.Time) (low, high, middle float64, known bool) {
	low, high, middle, hours, err := a.store.Range(key, what, now.AddDate(0, 0, -7), now.Add(-2*time.Hour))
	if err != nil {
		logs.Warn("history", "could not read what is normal", err)
	}
	return low, high, middle, err == nil && hours >= enoughHours
}

// reason gives the lines under a number that is too high: the limit, what is normal, and why.
// The caller holds the lock.
func (a *App) reason(t model.Thing, kind string, drives []string, value, limit float64, now time.Time) string {
	what := map[string]string{model.IsDisk: "disk", model.IsMemory: "memory", model.IsHeat: "heat", model.IsCPU: "cpu"}[kind]
	key := t.ID
	if len(drives) == 1 {
		key = model.DriveKey(t.ID, drives[0])
	}
	look := a.settings.Look
	say := func(v float64) string { return model.ValueWords(what, v, look) }
	var first, lines []string
	if kind != model.IsCPU && len(drives) < 2 {
		first = append(first, "Your limit is "+say(limit)+".")
	}
	low, high, middle, known := 0.0, 0.0, 0.0, false
	if len(drives) < 2 {
		low, high, middle, known = a.week(key, what, now)
	}
	if known {
		normal := say(high)
		if from := say(low); from != normal {
			normal = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(from, "%"), " °C"), " °F") + " to " + normal
		}
		first = append(first, "In the last week it was "+normal+".")
	}
	if len(first) > 0 {
		lines = append(lines, strings.Join(first, " "))
	}
	why := ""
	switch kind {
	case model.IsHeat:
		why = a.whyHot(t, drives, value, high, middle, known, now)
	case model.IsMemory, model.IsCPU:
		if why = a.whoUses(t, kind); why == "" && known {
			why = cannotSee
		}
	case model.IsDisk:
		why = a.howItGrew(t, key, drives, value, now)
	}
	if why != "" {
		lines = append(lines, why)
	}
	return strings.Join(lines, "\n")
}

const cannotSee = "Porchlight cannot see why."

func (a *App) whyHot(t model.Thing, drives []string, value, high, middle float64, known bool, now time.Time) string {
	st := a.state(t.ID)
	if len(drives) < 2 {
		if !known {
			return ""
		}
		if value <= high+0.5 {
			return "That is not warmer than usual."
		}
	}
	// What else in this server has a temperature, and is it warmer too?
	others, up := 0, 0
	see := func(key string, v *float64) {
		if v == nil {
			return
		}
		if _, _, normal, known := a.week(key, "heat", now); known {
			if others++; *v >= normal+warmer {
				up++
			}
		}
	}
	if len(drives) > 0 {
		see(t.ID, st.Heat)
	}
	for _, d := range st.Drives {
		if isReal(d) && !slices.Contains(drives, d.ID) {
			see(model.DriveKey(t.ID, d.ID), d.Heat)
		}
	}
	if up > 0 && up*2 >= others {
		return "The whole server is warmer, so look at the room and the fan."
	}
	if len(drives) == 0 {
		if _, _, normal, known := a.week(t.ID, "cpu", now); known && st.CPU != nil && *st.CPU >= normal+busier {
			who := a.whoUses(t, model.IsCPU)
			return strings.TrimSpace(fmt.Sprintf("The CPU works more than usual, %.0f%%. ", *st.CPU) + who)
		}
	} else if node, ok := strings.CutPrefix(t.Address, "node/"); ok && t.Kind == model.KindProxmox {
		if name, since := a.mover(node); name != "" {
			return name + " reads and writes a lot since " + model.ClockWords(since.In(a.settings.Location()), a.settings.Look) + "."
		}
	}
	switch {
	case others == 0:
		return cannotSee
	case len(drives) == 0:
		return "Only the CPU is warmer. Look at its fan."
	case len(drives) == 1:
		return "Only this drive is warmer. Look if air gets to it."
	}
	return "Only these drives are warmer. Look if air gets to them."
}

// whoUses names the container or VM that takes the most of a Proxmox host.
func (a *App) whoUses(t model.Thing, kind string) string {
	node, ok := strings.CutPrefix(t.Address, "node/")
	if !ok || t.Kind != model.KindProxmox {
		return ""
	}
	name, most, all := "", 0.0, 0.0
	for _, g := range a.guests {
		if g.Node != node || g.Type == "node" || !g.Up {
			continue
		}
		v := float64(g.Result.MemUsed)
		if kind == model.IsCPU {
			v = g.Cores
		}
		if v > most {
			name, most = g.Name, v
		}
		all += v
	}
	whole := float64(a.state(t.ID).MemUsed)
	if kind == model.IsCPU {
		whole = all
	}
	if name == "" || most < whole/5 {
		return ""
	}
	size := ""
	if kind == model.IsMemory {
		size = ", " + model.ByteWords(int64(most))
	}
	if most > whole/2 {
		return "Most of it is " + name + size + "."
	}
	return name + " uses the most" + size + "."
}

// howItGrew looks at the space of yesterday, and then of a week ago.
func (a *App) howItGrew(t model.Thing, key string, drives []string, value float64, now time.Time) string {
	st := a.state(t.ID)
	total := st.DiskTotal
	if len(drives) > 1 {
		return ""
	}
	for _, d := range st.Drives {
		if slices.Contains(drives, d.ID) {
			total = d.Total
		}
	}
	for _, one := range []struct {
		days  int
		words string
	}{{1, " more since yesterday."}, {7, " more than a week ago."}} {
		then := now.AddDate(0, 0, -one.days)
		_, _, was, hours, err := a.store.Range(key, "disk", then.Add(-90*time.Minute), then.Add(90*time.Minute))
		if err != nil || hours == 0 || total <= 0 {
			continue
		}
		if more := (value - was) / 100 * float64(total); value-was >= 1 && more >= 1<<30 {
			return model.ByteWords(int64(math.Round(more))) + one.words
		}
	}
	return ""
}
