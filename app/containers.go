package app

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

const (
	newsLasts  = 11 * time.Minute  // the helper looks every 5 minutes, also when nothing happens
	settles    = 290 * time.Second // shorter ones are only jobs, and an update takes a container away for a moment
	manyStarts = 4                 // in ten minutes, then something is wrong
	peekLasts  = 2 * time.Minute
)

// Containers is what the helper said about Docker. The caller of everything here holds the lock.
type Containers struct {
	model.DockerNews
	At   time.Time
	Fits bool // our own numbers are right for this server
	// New ones that nobody watches yet, and watched ones that are gone: since when.
	since map[string]time.Time
}

func (a *App) wantsDocker(now time.Time) bool {
	return a.settings.Docker.Watch || now.Before(a.peek)
}

// dockerOrder is what the helper has to change, if there is something.
func (a *App) dockerOrder(hears bool, now time.Time) string {
	switch want := a.wantsDocker(now); {
	case want && (!hears || a.docker.At.IsZero()):
		return "docker on"
	case !want && hears:
		a.docker = Containers{}
		return "docker off"
	}
	return ""
}

func (a *App) takeNews(text string, now time.Time) {
	var news model.DockerNews
	if err := json.Unmarshal([]byte(text), &news); err != nil {
		logs.Warn("docker", "the helper said something about containers that nobody understands", err)
		return
	}
	if a.docker.At.IsZero() {
		nudge(a.hurry)
	}
	if a.docker.since == nil {
		a.docker.since = map[string]time.Time{}
	}
	a.docker.DockerNews, a.docker.At, a.docker.Fits = news, now, check.Fits(news)
	a.followDocker(now)
	nudge(a.news)
}

func (a *App) container(name string) (model.Container, bool) {
	i := slices.IndexFunc(a.docker.List, func(c model.Container) bool { return c.Name == name })
	if i < 0 {
		return model.Container{}, false
	}
	return a.docker.List[i], true
}

// watchedContainers gives the thing of each container that we watch.
func (a *App) watchedContainers() map[string]string {
	out := map[string]string{}
	for _, t := range a.settings.Things {
		if t.Kind == model.KindContainer {
			out[t.Address] = t.ID
		}
	}
	return out
}

// followDocker adds containers that came later, and forgets the ones that the owner removed.
func (a *App) followDocker(now time.Time) {
	d := a.settings.Docker
	if !d.Watch || d.First {
		return
	}
	watched := a.watchedContainers()
	// A name that went away starts again when it comes back.
	maps.DeleteFunc(a.docker.since, func(name string, _ time.Time) bool {
		_, there := a.container(name)
		return there == (watched[name] != "")
	})
	a.welcomeBack()
	long := func(name string) bool {
		if a.docker.since[name].IsZero() {
			a.docker.since[name] = now
		}
		return now.Sub(a.docker.since[name]) >= settles
	}
	var fresh []string
	for _, c := range a.docker.List {
		if d.New && c.Runs() && watched[c.Name] == "" && !slices.Contains(d.Left, c.Name) && long(c.Name) {
			fresh = append(fresh, c.Name)
		}
	}
	for name, id := range watched {
		if _, there := a.container(name); !there && !slices.Contains(a.settings.Docker.Missing, name) && long(name) {
			if err := a.remove(id); err != nil {
				logs.Error("docker", "could not forget a container", err)
			}
		}
	}
	if len(fresh) > 0 {
		if err := a.watchContainers(fresh, now); err != nil {
			logs.Warn("docker", "could not add new containers", err)
		}
	}
}

// welcomeBack takes the containers that are here now off the list of missing ones.
func (a *App) welcomeBack() {
	here := func(name string) bool { _, there := a.container(name); return there }
	if !slices.ContainsFunc(a.settings.Docker.Missing, here) {
		return
	}
	if err := a.change(func(s *model.Settings) error {
		s.Docker.Missing = slices.DeleteFunc(s.Docker.Missing, here)
		return nil
	}); err != nil {
		logs.Error("docker", "could not remember which containers are here", err)
	}
}

// isAway tells if a container of a backup is not on this server yet. Only Docker can say
// that: while it is silent nobody knows, and then nothing may stay quiet because of it.
func (a *App) isAway(t model.Thing, now time.Time) bool {
	if t.Kind != model.KindContainer || !slices.Contains(a.settings.Docker.Missing, t.Address) || a.docker.At.IsZero() || now.Sub(a.docker.At) > newsLasts {
		return false
	}
	_, there := a.container(t.Address)
	return !there
}

// watchContainers adds things for these containers. Apps that we already watch and that run in
// one of them now belong to it, so one problem stays one message.
func (a *App) watchContainers(names []string, now time.Time) error {
	_, err := a.addNew(now, func(s *model.Settings, add func(model.Thing)) error {
		server := a.dockerServer(s)
		for _, name := range names {
			if !s.Has(model.KindContainer, name) {
				add(containerThing(name, server))
			}
		}
		a.placeApps(s, server)
		return nil
	})
	return err
}

func containerThing(name, server string) model.Thing {
	return model.Thing{Name: shortName(name), Kind: model.KindContainer, Address: name, RunsOn: server}
}

func shortName(name string) string { return name[:min(len(name), 80)] }

// dockerServer is the server that Docker runs on, if we watch it.
func (a *App) dockerServer(s *model.Settings) string {
	for _, t := range s.Things {
		if t.Kind == model.KindHere {
			return t.ID
		}
	}
	if s.Docker.Host == "" {
		return ""
	}
	return a.servers()(s.Docker.Host)
}

func (a *App) placeApps(s *model.Settings, server string) {
	owner := map[int]string{}
	for _, t := range s.Things {
		if t.Kind != model.KindContainer {
			continue
		}
		c, _ := a.container(t.Address)
		for _, port := range c.Ports {
			owner[port] = t.ID
		}
	}
	for i := range s.Things {
		t := &s.Things[i]
		host, port := hostPort(*t)
		if s.Docker.Host == "" || owner[port] == "" || t.RunsOn != "" && t.RunsOn != server {
			continue
		}
		if ip := a.names[host]; ip != "" {
			host = ip
		}
		if host == s.Docker.Host || server != "" && slices.Contains(a.ips[server], host) {
			t.RunsOn = owner[port]
		}
	}
}

// hostPort is where a website, port or DNS server answers.
func hostPort(t model.Thing) (string, int) {
	switch t.Kind {
	case model.KindWebsite:
		scheme, rest, _ := strings.Cut(t.Address, "://")
		at, _, _ := strings.Cut(rest, "/")
		if host, port, err := model.SplitPort(at); err == nil {
			return host, port
		}
		if scheme == "https" {
			return at, 443
		}
		return at, 80
	case model.KindPort:
		host, port, _ := model.SplitPort(t.Address)
		return host, port
	case model.KindDNS:
		return check.HostOf(t), 53
	}
	return "", 0
}

// addContainers puts what Docker says into the results.
func (a *App) addContainers(results map[string]check.Result, now time.Time) {
	for _, t := range a.settings.Things {
		if t.Kind != model.KindContainer {
			continue
		}
		c, there := a.container(t.Address)
		r := check.Result{Bare: true}
		switch {
		case a.docker.At.IsZero():
			r.Unknown, r.Why = true, "Waiting for Docker."
		case now.Sub(a.docker.At) > newsLasts:
			r.Unknown, r.Why = true, "The helper of Porchlight does not say anything about it."
		case a.isAway(t, now):
			r.Unknown, r.Why = true, "It is not on this server yet."
		case !there:
			r.Unknown, r.Why = true, "Docker does not have it right now."
		case c.Ends >= manyStarts:
			r.How, r.Why = model.Loops, fmt.Sprintf("%d times in the last 10 minutes.", c.Ends)
		case c.State == "running" && c.Health == "unhealthy":
			r.How, r.Why = model.Sick, "It runs, but its own check says that something is wrong."
		case c.State == "running":
			r.OK = true
		default:
			r.How, r.Why, r.Off = model.Stopped, whyStopped(c), true
		}
		results[t.ID] = r
	}
	// An app cannot work before its container is here.
	for _, t := range a.settings.Things {
		r, ok := results[t.ID]
		if !ok || r.OK || r.Unknown {
			continue
		}
		if a.docker.At.IsZero() && a.asksDocker(t.ID, now) {
			results[t.ID] = check.Result{Unknown: true, Why: "Waiting for Docker."}
		} else if parent, ok := a.waitsFor(t.ID, now); ok {
			results[t.ID] = check.Result{Unknown: true, Why: "It waits for " + parent.Name + ", which is not on this server yet."}
		}
	}
}

// asksDocker is for the first moment after a restore, when Docker did not say yet if the
// container of an app is here at all.
func (a *App) asksDocker(id string, now time.Time) bool {
	if young := now.Sub(started); !a.docker.At.IsZero() || young < 0 || young > peekLasts {
		return false
	}
	missing := func(id string) bool {
		t, _ := a.settings.Thing(id)
		return t.Kind == model.KindContainer && slices.Contains(a.settings.Docker.Missing, t.Address)
	}
	return missing(id) || slices.ContainsFunc(a.settings.Parents(id), missing)
}

// waitsFor finds the container that has to come first.
func (a *App) waitsFor(id string, now time.Time) (model.Thing, bool) {
	for _, one := range a.settings.Parents(id) {
		if parent, _ := a.settings.Thing(one); a.isAway(parent, now) {
			return parent, true
		}
	}
	return model.Thing{}, false
}

func whyStopped(c model.Container) string {
	switch {
	case c.State == "paused":
		return "Somebody paused it."
	case c.State == "created":
		return "It was made, but it did not start."
	case c.Exit == 137 || c.Exit == 143: // something told it to stop
		return ""
	case c.Exit != 0:
		return "It ended with an error."
	}
	return "It ended without an error."
}

// ContainerView is one line in the list where the owner chooses.
type ContainerView struct {
	Name  string `json:"name"`
	Runs  bool   `json:"runs"`
	Thing string `json:"thing,omitempty"` // when it is watched
}

func (a *App) listContainers(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	a.learnHost(r)
	a.peek = now.Add(peekLasts)
	nudge(a.order)
	helper, _ := a.helperState(now)
	list, watched := []ContainerView{}, a.watchedContainers()
	for _, c := range a.docker.List {
		v := ContainerView{Name: c.Name, Runs: c.Runs(), Thing: watched[c.Name]}
		list = append(list, v)
	}
	server := a.dockerServer(&a.settings)
	return map[string]any{
		"helper": helper == "on" && a.hears, "ready": !a.docker.At.IsZero(), "list": list, "here": a.docker.Fits && server == "", "host": hereName(a.docker.Host),
	}, nil
}

// chooseContainers takes the names of all containers to watch. The others are left alone.
func (a *App) chooseContainers(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Names []string
		New   *bool
		Off   bool // do not watch containers any more
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.docker.At.IsZero() && !in.Off {
		return nil, bad("Docker did not answer yet. Try again in a moment.")
	}
	for _, name := range in.Names {
		if _, ok := a.container(name); !ok {
			return nil, bad("There is no container with the name " + name + " any more.")
		}
	}
	a.learnHost(r)
	for _, t := range slices.Clone(a.settings.Things) {
		_, there := a.container(t.Address)
		if t.Kind == model.KindContainer && (in.Off || there && !slices.Contains(in.Names, t.Address)) {
			if err := a.remove(t.ID); err != nil {
				return nil, err
			}
		}
	}
	err := a.change(func(s *model.Settings) error {
		s.Docker.Watch, s.Docker.Left = !in.Off, nil
		if in.New != nil {
			s.Docker.New = *in.New
		}
		for _, c := range a.docker.List {
			if !in.Off && !slices.Contains(in.Names, c.Name) {
				s.Docker.Left = append(s.Docker.Left, c.Name)
			}
		}
		return nil
	})
	if err == nil {
		err = a.watchContainers(in.Names, time.Now())
	}
	nudge(a.order)
	nudge(a.hurry)
	return done, err
}

// watchHere adds the server that Porchlight runs on.
func (a *App) watchHere(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.docker.Fits {
		return nil, bad("Porchlight cannot read the numbers of this server.")
	}
	return a.addNew(time.Now(), func(s *model.Settings, add func(model.Thing)) error {
		if s.Has(model.KindHere, "") {
			return bad("You already watch this server.")
		}
		add(model.Thing{Name: hereName(a.docker.Host), Kind: model.KindHere})
		server := a.dockerServer(s)
		for i := range s.Things {
			if t := &s.Things[i]; t.Kind == model.KindContainer && t.RunsOn == "" {
				t.RunsOn = server
			}
		}
		return nil
	})
}
