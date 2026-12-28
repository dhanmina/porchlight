package app

import (
	"cmp"
	"context"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

// learnHost remembers the address of this server from the address that the owner opened.
// Behind a proxy that is another server, so then there is no port in it.
func (a *App) learnHost(r *http.Request) {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil || a.settings.Docker.Host != "" || r.Header.Get("X-Forwarded-For") != "" {
		return
	}
	ip := net.ParseIP(host)
	if ip == nil && check.IsLocalHost(host) {
		ctx, stop := context.WithTimeout(r.Context(), 2*time.Second)
		defer stop()
		if ips, err := check.FindIPs(ctx, host); err == nil {
			ip = ips[0]
		}
	}
	if ip == nil || ip.IsLoopback() || ip.IsUnspecified() {
		return
	}
	a.settings.Docker.Host = ip.String()
}

// lookAround fills a new Porchlight with everything that runs on this server.
func (a *App) lookAround(ctx context.Context) {
	for {
		a.mu.Lock()
		first := a.settings.Docker.First
		a.mu.Unlock()
		if first {
			a.firstLook(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-a.around:
		}
	}
}

func (a *App) firstLook(ctx context.Context) {
	// The helper needs a moment. Without one, Porchlight still finds the apps.
	select {
	case <-ctx.Done():
		return
	case <-a.news:
	case <-time.After(20 * time.Second):
	}
	a.mu.Lock()
	host, list := a.settings.Docker.Host, slices.Clone(a.docker.List)
	a.mu.Unlock()
	apps := []check.Found{}
	if host != "" {
		apps = findHere(ctx, host, list)
	}
	if ctx.Err() != nil {
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	news := a.docker
	found := model.Found{At: now.Unix()}
	_, err := a.addNew(now, func(s *model.Settings, add func(model.Thing)) error {
		if news.Fits && !slices.ContainsFunc(s.Things, func(t model.Thing) bool { return t.IsServer() }) {
			add(model.Thing{Name: hereName(news.Host), Kind: model.KindHere})
			found.Server = true
		}
		server := a.dockerServer(s)
		for _, c := range news.List {
			if c.Runs() {
				add(containerThing(c.Name, server))
				found.Containers++
			} else {
				s.Docker.Left = append(s.Docker.Left, c.Name)
			}
		}
		for _, f := range apps {
			if !s.Has(f.Kind, f.Address) {
				add(model.Thing{Name: shortName(cmp.Or(f.Name, f.Address)), Kind: f.Kind, Address: f.Address, Expect: f.Expect, RunsOn: server})
				found.Apps++
			}
		}
		a.placeApps(s, server)
		s.Docker.First = false
		if found.Server || found.Containers+found.Apps > 0 {
			s.Found = &found
		}
		return nil
	})
	if err != nil {
		logs.Warn("docker", "could not add what runs here", err)
		a.settings.Docker.First = false
		return
	}
}

func hereName(host string) string { return cmp.Or(shortName(strings.TrimSpace(host)), "This server") }

// findHere looks for apps at the usual ports, and at the ones that containers open.
func findHere(ctx context.Context, host string, list []model.Container) []check.Found {
	ports := map[int]string{}
	for _, c := range list {
		for _, port := range c.Ports {
			ports[port] = c.Name
		}
	}
	var out []check.Found
	for _, f := range check.FindApps(ctx, host) {
		_, port := hostPort(model.Thing{Kind: f.Kind, Address: f.Address})
		// A database in a container is watched as a container already.
		if f.Minor || f.Kind == model.KindPort && ports[port] != "" {
			continue
		}
		if ports[port] != "" && f.Guess {
			f.Name = ports[port]
		}
		out = append(out, f)
	}
	var group sync.WaitGroup
	var lock sync.Mutex
	slots := make(chan struct{}, 8)
	for port, name := range ports {
		if _, known := check.KnownPorts[port]; known {
			continue
		}
		group.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			look, stop := context.WithTimeout(ctx, 6*time.Second)
			defer stop()
			if page := check.OpenPage(look, host, port); page.Kind != "" && page.Expect == "" && !isPorchlight(look, host, port) {
				page.Name = cmp.Or(page.Name, name)
				lock.Lock()
				defer lock.Unlock()
				out = append(out, page)
			}
		})
	}
	group.Wait()
	slices.SortFunc(out, func(a, b check.Found) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

func isPorchlight(ctx context.Context, host string, port int) bool {
	return check.PageTitle(ctx, "http://"+net.JoinHostPort(host, strconv.Itoa(port))) == "Porchlight"
}
