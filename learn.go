package main

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// seeGuests remembers what Proxmox has. The caller holds the lock.
func (a *App) seeGuests(guests []Guest) {
	first := a.guests == nil
	a.guests = guests
	if a.settings.Seen == nil {
		a.change(func(s *Settings) error { s.Seen = refs(guests); return nil })
	}
	if first {
		nudge(a.learn)
	}
}

func refs(guests []Guest) []string {
	out := []string{}
	for _, g := range guests {
		out = append(out, g.Ref)
	}
	return out
}

// newGuests are in Proxmox, but the owner did not see them yet.
func (a *App) newGuests() []Guest {
	out := []Guest{}
	if a.settings.Seen == nil {
		return out
	}
	for _, g := range a.guests {
		watched := slices.ContainsFunc(a.settings.Things, func(t Thing) bool { return t.Kind == KindProxmox && t.Address == g.Ref })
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
			found := guestAddresses(ctx, link, secret, g)
			lock.Lock()
			defer lock.Unlock()
			byRef[g.Ref] = found
		})
	}
	names := map[string]string{}
	for _, t := range things {
		host := hostOf(t)
		if host == "" || net.ParseIP(host) != nil {
			continue
		}
		look, stop := context.WithTimeout(ctx, 3*time.Second)
		if found, err := findIPs(look, host); err == nil {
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
		if list, ok := byRef[t.Address]; ok && t.Kind == KindProxmox {
			a.ips[t.ID] = slices.DeleteFunc(list, func(ip string) bool { return count[ip] > 1 })
		}
	}
}

// guestAddresses asks for the addresses of one container or VM. A VM only
// knows them when the guest agent is installed in it.
func guestAddresses(ctx context.Context, link ProxmoxLink, secret string, g Guest) []string {
	path := "/nodes/" + url.PathEscape(g.Node) + "/" + g.Ref
	var out []string
	keep := func(text string) {
		ip := net.ParseIP(strings.Split(text, "/")[0])
		if ip != nil && ip.To4() != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !slices.Contains(out, ip.String()) {
			out = append(out, ip.String())
		}
	}
	if g.Type == "lxc" {
		var cards []struct{ Inet string }
		if _, err := proxmoxGet(ctx, link, secret, path+"/interfaces", &cards); err == nil {
			for _, c := range cards {
				keep(c.Inet)
			}
		}
		return out
	}
	var answer struct {
		Result []struct {
			IPs []struct {
				Address string `json:"ip-address"`
			} `json:"ip-addresses"`
		}
	}
	if _, err := proxmoxGet(ctx, link, secret, path+"/agent/network-get-interfaces", &answer); err == nil {
		for _, c := range answer.Result {
			for _, ip := range c.IPs {
				keep(ip.Address)
			}
		}
	}
	return out
}

// hostOf is the address of a thing without its port.
func hostOf(t Thing) string {
	switch t.Kind {
	case KindWebsite:
		if u, err := url.Parse(t.Address); err == nil {
			return u.Hostname()
		}
	case KindPort:
		host, _, _ := splitPort(t.Address)
		return host
	case KindPing:
		return t.Address
	case KindDNS:
		if host, _, err := net.SplitHostPort(t.Address); err == nil {
			return host
		}
		return t.Address
	}
	return ""
}

// serverAt finds the server that has an address. The caller holds the lock.
func (a *App) serverAt(host string) string {
	if ip := a.names[host]; ip != "" {
		host = ip
	}
	for _, t := range a.settings.Things {
		if t.isServer() && slices.Contains(a.ips[t.ID], host) {
			return t.ID
		}
	}
	// Something else on that address may already say where it runs.
	for _, t := range a.settings.Things {
		if on, ok := a.settings.thing(t.RunsOn); ok && on.isServer() && hostOf(t) == host {
			return on.ID
		}
	}
	return ""
}

// Link is a guess: this app runs on that server.
type Link struct {
	Thing  string `json:"thing"`
	Server string `json:"server"`
}

func (a *App) links() []Link {
	out := []Link{}
	for _, t := range a.settings.Things {
		if t.isServer() || t.RunsOn != "" || slices.Contains(a.settings.NoLink, t.ID) {
			continue
		}
		if host := hostOf(t); host != "" {
			if server := a.serverAt(host); server != "" {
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
		i := slices.IndexFunc(guests, func(g Guest) bool { return g.Ref == t.Address })
		if t.Kind != KindProxmox || i < 0 || a.store.hasPast(t.ID) || time.Since(tried[t.ID]) < time.Hour {
			continue
		}
		tried[t.ID] = time.Now()
		if err := a.pastOf(ctx, link, secret, t, guests[i]); err != nil {
			log.Println("could not read the past of", t.Name+":", err)
		}
	}
}

// Past is one moment that Proxmox remembers.
type Past struct {
	Time                                   amount
	CPU, Mem, MaxMem, Disk, MaxDisk        *amount
	MemUsed, MemTotal, RootUsed, RootTotal *amount
}

// percents are the CPU, the memory and the disk of that moment.
func (p Past) percents() (cpu, memory, disk *float64) {
	percent := func(used, total *amount) *float64 {
		if used == nil || total == nil {
			return nil
		}
		return share(int64(*used), int64(*total))
	}
	if p.CPU != nil {
		v := float64(*p.CPU) * 100
		cpu = &v
	}
	return cpu, percent(cmp.Or(p.Mem, p.MemUsed), cmp.Or(p.MaxMem, p.MemTotal)), percent(cmp.Or(p.Disk, p.RootUsed), cmp.Or(p.MaxDisk, p.RootTotal))
}

// fillGaps asks Proxmox what happened while Porchlight was off, like during an update.
func (a *App) fillGaps(ctx context.Context, now time.Time) {
	gaps, err := a.store.emptyGaps(now)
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
		i := slices.IndexFunc(guests, func(g Guest) bool { return g.Ref == t.Address })
		if t.Kind != KindProxmox || i < 0 {
			continue
		}
		var past []Past
		if _, err := proxmoxGet(ctx, link, secret, rrdPath(guests[i])+"?timeframe=day&cf=AVERAGE", &past); err != nil {
			return
		}
		for _, g := range gaps {
			if g.Start < t.Cleared {
				continue
			}
			if err := a.store.fillGap(t.ID, g, past, every); err != nil {
				log.Println("could not fill a gap:", err)
			}
		}
	}
	for _, g := range gaps {
		a.store.gapFilled(g)
	}
}

func rrdPath(g Guest) string {
	path := "/nodes/" + url.PathEscape(g.Node)
	if g.Type != "node" {
		path += "/" + g.Ref
	}
	return path + "/rrddata"
}

// amount is a number that Proxmox sometimes writes as text.
type amount float64

func (n *amount) UnmarshalJSON(data []byte) error {
	v, err := strconv.ParseFloat(strings.Trim(string(data), `"`), 64)
	*n = amount(v)
	return err
}

func (a *App) pastOf(ctx context.Context, link ProxmoxLink, secret string, t Thing, g Guest) error {
	path := rrdPath(g)
	// Small steps for the last day, bigger ones for the month before.
	for _, part := range []struct {
		frame string
		step  int64
	}{{"day", stepFive}, {"day", stepHour}, {"week", stepHour}, {"month", stepHour}} {
		var past []Past
		if _, err := proxmoxGet(ctx, link, secret, fmt.Sprintf("%s?timeframe=%s&cf=AVERAGE", path, part.frame), &past); err != nil {
			return err
		}
		if err := a.store.addPast(t.ID, part.step, past, time.Now()); err != nil {
			return err
		}
	}
	return a.store.markPast(t.ID)
}
