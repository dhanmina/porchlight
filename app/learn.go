package app

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

// seeGuests remembers what Proxmox has. The caller holds the lock.
func (a *App) seeGuests(guests []check.Guest) {
	first := a.guests == nil
	a.guests = guests
	if a.settings.Seen == nil {
		a.change(func(s *model.Settings) error { s.Seen = refs(guests); return nil })
	}
	if first {
		nudge(a.learn)
	}
}

func refs(guests []check.Guest) []string {
	out := []string{}
	for _, g := range guests {
		out = append(out, g.Ref)
	}
	return out
}

// newGuests are in Proxmox, but the owner did not see them yet.
func (a *App) newGuests() []check.Guest {
	out := []check.Guest{}
	if a.settings.Seen == nil {
		return out
	}
	for _, g := range a.guests {
		watched := slices.ContainsFunc(a.settings.Things, func(t model.Thing) bool { return t.Kind == model.KindProxmox && t.Address == g.Ref })
		if !watched && !slices.Contains(a.settings.Seen, g.Ref) {
			out = append(out, g)
		}
	}
	return out
}

// study learns from Proxmox which server has which address, and what the graphs
// looked like before Porchlight was here.
func (a *App) study(ctx context.Context) {
	tried := map[string]time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.learn:
		case <-time.After(5 * time.Minute):
		}
		a.learnAddresses(ctx)
		a.learnPast(ctx, tried)
		a.readBackups(ctx, time.Now())
		a.fillGaps(ctx, time.Now())
	}
}

func (a *App) learnAddresses(ctx context.Context) {
	a.mu.Lock()
	link, secret := a.settings.Proxmox, a.secrets.Proxmox
	guests, things := slices.Clone(a.guests), slices.Clone(a.settings.Things)
	a.mu.Unlock()

	byRef := map[string][]string{}
	var lock sync.Mutex
	var group sync.WaitGroup
	slots := make(chan struct{}, 4)
	nodes := 0
	for _, g := range guests {
		if g.Type == "node" {
			nodes++
		}
		if !g.Up || g.Type == "node" {
			continue
		}
		group.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			found := check.GuestAddresses(ctx, link, secret, g)
			lock.Lock()
			defer lock.Unlock()
			byRef[g.Ref] = found
		})
	}
	names := map[string]string{}
	for _, t := range things {
		host := check.HostOf(t)
		if host == "" || net.ParseIP(host) != nil {
			continue
		}
		look, stop := context.WithTimeout(ctx, 3*time.Second)
		if found, err := check.FindIPs(look, host); err == nil {
			names[host] = found[0].String()
		}
		stop()
	}
	group.Wait()
	// With one Proxmox host, its address is the one we talk to.
	if u, err := url.Parse(link.Address); err == nil && nodes == 1 {
		for _, g := range guests {
			if g.Type == "node" {
				byRef[g.Ref] = []string{u.Hostname()}
			}
		}
	}
	// Docker gives the same address inside many servers, so that one says nothing.
	count := map[string]int{}
	for _, list := range byRef {
		for _, ip := range list {
			count[ip]++
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.names = names
	for _, t := range things {
		if list, ok := byRef[t.Address]; ok && t.Kind == model.KindProxmox {
			a.ips[t.ID] = slices.DeleteFunc(list, func(ip string) bool { return count[ip] > 1 })
		}
	}
}

// servers tells which server is at an address. The caller holds the lock.
func (a *App) servers() func(host string) string {
	at, on := map[string]string{}, map[string]bool{}
	for i := range a.settings.Things {
		t := &a.settings.Things[i]
		if !t.IsServer() {
			continue
		}
		on[t.ID] = true
		for _, ip := range a.ips[t.ID] {
			if at[ip] == "" {
				at[ip] = t.ID
			}
		}
	}
	// Something else on that address may already say where it runs.
	for _, t := range a.settings.Things {
		if host := check.HostOf(t); host != "" && on[t.RunsOn] && at[host] == "" {
			at[host] = t.RunsOn
		}
	}
	return func(host string) string {
		if ip := a.names[host]; ip != "" {
			host = ip
		}
		return at[host]
	}
}

// Link is a guess: this app runs on that server.
type Link struct {
	Thing  string `json:"thing"`
	Server string `json:"server"`
}

func (a *App) links() []Link {
	out, serverAt := []Link{}, a.servers()
	for _, t := range a.settings.Things {
		if t.IsServer() || t.RunsOn != "" || slices.Contains(a.settings.NoLink, t.ID) {
			continue
		}
		if host := check.HostOf(t); host != "" {
			if server := serverAt(host); server != "" {
				out = append(out, Link{t.ID, server})
			}
		}
	}
	return out
}

// learnPast fills the graphs with what Proxmox remembers.
func (a *App) learnPast(ctx context.Context, tried map[string]time.Time) {
	a.mu.Lock()
	link, secret := a.settings.Proxmox, a.secrets.Proxmox
	guests, things := slices.Clone(a.guests), slices.Clone(a.settings.Things)
	a.mu.Unlock()
	for _, t := range things {
		i := slices.IndexFunc(guests, func(g check.Guest) bool { return g.Ref == t.Address })
		if t.Kind != model.KindProxmox || i < 0 || a.store.HasPast(t.ID) || time.Since(tried[t.ID]) < time.Hour {
			continue
		}
		tried[t.ID] = time.Now()
		if err := a.pastOf(ctx, link, secret, t, guests[i]); err != nil {
			logs.Warn("proxmox", "could not read the past of "+t.Name, err)
		}
	}
}

func (a *App) pastOf(ctx context.Context, link model.ProxmoxLink, secret string, t model.Thing, g check.Guest) error {
	path := check.RrdPath(g)
	// Small steps for the last day, bigger ones for the month before.
	for _, part := range []struct {
		frame string
		step  int64
	}{{"day", store.StepFive}, {"day", store.StepHour}, {"week", store.StepHour}, {"month", store.StepHour}} {
		var past []check.Past
		if _, err := check.ProxmoxGet(ctx, link, secret, fmt.Sprintf("%s?timeframe=%s&cf=AVERAGE", path, part.frame), &past); err != nil {
			return err
		}
		if err := a.store.AddPast(t.ID, part.step, past, time.Now()); err != nil {
			return err
		}
	}
	return a.store.MarkPast(t.ID)
}

// fillGaps asks Proxmox what happened while Porchlight was off, like during an update.
func (a *App) fillGaps(ctx context.Context, now time.Time) {
	gaps, err := a.store.EmptyGaps(now)
	if err != nil || len(gaps) == 0 {
		return
	}
	a.mu.Lock()
	link, secret, every := a.settings.Proxmox, a.secrets.Proxmox, int64(a.settings.Often)
	guests, things := slices.Clone(a.guests), slices.Clone(a.settings.Things)
	a.mu.Unlock()
	if link.Address != "" && len(guests) == 0 {
		return // not connected yet, try again later
	}
	for _, t := range things {
		i := slices.IndexFunc(guests, func(g check.Guest) bool { return g.Ref == t.Address })
		if t.Kind != model.KindProxmox || i < 0 {
			continue
		}
		var past []check.Past
		if _, err := check.ProxmoxGet(ctx, link, secret, check.RrdPath(guests[i])+"?timeframe=day&cf=AVERAGE", &past); err != nil {
			return
		}
		for _, g := range gaps {
			if g.Start < t.Cleared {
				continue
			}
			if err := a.store.FillGap(t.ID, g, past, every); err != nil {
				logs.Warn("proxmox", "could not fill a gap", err)
			}
		}
	}
	for _, g := range gaps {
		a.store.GapFilled(g)
	}
}
