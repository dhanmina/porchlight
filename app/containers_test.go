package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

func dockerHome(t *testing.T, list ...model.Container) (*house, func(time.Duration, ...model.Container)) {
	h := emptyHouse(t)
	h.app.settings.Docker = model.Docker{Watch: true, New: true, Host: "10.0.0.5"}
	tell := func(after time.Duration, list ...model.Container) {
		t.Helper()
		for end := h.now.Add(after); ; h.now = h.now.Add(20 * time.Second) {
			text, _ := json.Marshal(model.DockerNews{List: list})
			h.app.takeNews(string(text), h.now)
			results := map[string]check.Result{}
			for _, x := range h.app.settings.Things {
				if x.Kind != model.KindContainer {
					results[x.ID] = check.Result{OK: true}
				}
			}
			h.app.addContainers(results, h.now)
			h.app.judge(results, h.now)
			if !h.now.Before(end) {
				return
			}
		}
	}
	tell(0, list...)
	return h, tell
}

func openTitles(a *App) string {
	out := []string{}
	for _, p := range a.problems {
		if p.End == 0 {
			out = append(out, p.Title(a.settings.Look)+" / "+strings.Join(p.Lines(a.settings), " "))
		}
	}
	return strings.Join(out, "\n")
}

func box(name, state string) model.Container { return model.Container{Name: name, State: state} }

func containerNames(a *App) string {
	out := []string{}
	for _, t := range a.settings.Things {
		if t.Kind == model.KindContainer {
			out = append(out, t.Name)
		}
	}
	return strings.Join(out, " ")
}

func TestContainersComeAndGo(t *testing.T) {
	h, tell := dockerHome(t, box("web", "running"), box("job", "exited"))
	if got := containerNames(h.app); got != "" {
		t.Fatal("a new one waits first:", got)
	}
	tell(6*time.Minute, box("web", "running"), box("job", "exited"))
	if got := containerNames(h.app); got != "web" {
		t.Fatal("only what runs is added:", got)
	}
	// An update takes it away for a moment.
	tell(40 * time.Second)
	tell(time.Minute, box("web", "running"))
	if got := containerNames(h.app); got != "web" || openTitles(h.app) != "" {
		t.Fatal(got, openTitles(h.app))
	}
	tell(6 * time.Minute)
	if got := containerNames(h.app); got != "web" || openTitles(h.app) != "" {
		t.Fatal("it stays until the owner knows:", got, openTitles(h.app))
	}
}

func TestContainerProblems(t *testing.T) {
	h, tell := dockerHome(t, box("web", "running"))
	tell(6*time.Minute, box("web", "running"))
	broken := box("web", "exited")
	broken.Exit = 1
	tell(20*time.Second, broken)
	tell(time.Minute, box("web", "running"))
	if got := openTitles(h.app); got != "" {
		t.Fatal("back within a minute is no problem:", got)
	}
	tell(2*time.Minute, broken)
	if got := openTitles(h.app); !strings.HasPrefix(got, "web stopped / Since ") || !strings.HasSuffix(got, "It ended with an error.") {
		t.Fatal(got)
	}
	loops := box("web", "running")
	loops.Ends = 6
	tell(0, loops)
	if got := openTitles(h.app); !strings.HasPrefix(got, "web restarts again and again") || !strings.HasSuffix(got, "6 times in the last 10 minutes.") {
		t.Fatal(got)
	}
	sick := box("web", "running")
	sick.Health = "unhealthy"
	tell(0, sick)
	if got := openTitles(h.app); !strings.HasPrefix(got, "web is not healthy") {
		t.Fatal(got)
	}
	tell(0, box("web", "running"))
	if got := openTitles(h.app); got != "" {
		t.Fatal(got)
	}
}

func TestContainerAndItsWebsiteAreOneProblem(t *testing.T) {
	h, tell := dockerHome(t)
	h.app.settings.Things = append(h.app.settings.Things, model.Thing{ID: "photos", Name: "Photos", Kind: model.KindWebsite, Address: "http://10.0.0.5:2283", Added: 1})
	photos := box("immich", "running")
	photos.Ports = []int{2283}
	tell(6*time.Minute, photos)
	site, _ := h.app.settings.Thing("photos")
	on, _ := h.app.settings.Thing(site.RunsOn)
	if on.Name != "immich" {
		t.Fatal("the website belongs to its container:", on)
	}
	if err := h.app.remove(on.ID); err != nil {
		t.Fatal(err)
	}
	if site, _ = h.app.settings.Thing("photos"); site.RunsOn != "" || len(h.app.settings.Docker.Left) != 1 {
		t.Fatal(site, h.app.settings.Docker)
	}
	tell(10*time.Minute, photos)
	if got := containerNames(h.app); got != "" {
		t.Fatal("what the owner removed does not come back:", got)
	}
}

func TestHelperGoneIsNoAlarm(t *testing.T) {
	h, tell := dockerHome(t, box("web", "running"))
	tell(6*time.Minute, box("web", "running"))
	h.now = h.now.Add(20 * time.Minute)
	results := map[string]check.Result{}
	h.app.addContainers(results, h.now)
	h.app.judge(results, h.now)
	for id, r := range results {
		if !r.Unknown || openTitles(h.app) != "" {
			t.Fatal(id, r, openTitles(h.app))
		}
	}
}

func TestHelperHearsWhatTheOwnerWants(t *testing.T) {
	a := emptyHouse(t).app
	if err := a.makeUpdaterKey(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a.routes())
	defer server.Close()
	say := func(words string) string {
		req, _ := http.NewRequest("POST", server.URL+"/updater", strings.NewReader(url.Values{"say": {words}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer "+a.secrets.UpdateKey)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		text, _ := io.ReadAll(res.Body)
		return strings.TrimSpace(string(text))
	}
	if got := say("ready docker"); got != "docker off" {
		t.Fatal(got)
	}
	a.settings.Docker.Watch = true
	if got := say("ready"); got != "docker on" {
		t.Fatal(got)
	}
	if got := say(`docker {"memory":1,"list":[{"name":"web","state":"running"}]}`); got != "thanks" || len(a.docker.List) != 1 {
		t.Fatal(got, a.docker)
	}
	if a.docker.Fits {
		t.Fatal("other memory means that our numbers are not the ones of this server")
	}
	if got := say("docker nonsense"); got != "thanks" || len(a.docker.List) != 1 {
		t.Fatal(got, a.docker)
	}
}

func TestDomains(t *testing.T) {
	end := map[string]string{"example.com": "2030-05-01T04:00:00Z", "example.co.uk": "2031-01-02T00:00:00Z"}
	asked := 0
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path == "/list" {
			io.WriteString(w, `{"services":[[["com","uk"],["http://`+r.Host+`/"]]]}`)
			return
		}
		date := end[strings.TrimPrefix(r.URL.Path, "/domain/")]
		if date == "" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"events":[{"eventAction":"registration","eventDate":"2001-01-01T00:00:00Z"},{"eventAction":"expiration","eventDate":"`+date+`"}]}`)
	}))
	defer registry.Close()
	old := check.DomainList
	check.DomainList = registry.URL + "/list"
	defer func() { check.DomainList = old }()
	h := emptyHouse(t)
	a := h.app
	for id, address := range map[string]string{"a": "https://www.example.com", "b": "https://shop.example.com/x", "c": "https://www.example.co.uk", "d": "https://example.ph", "e": "https://me.duckdns.org", "f": "http://10.0.0.7", "g": "http://nas.lan"} {
		a.settings.Things = append(a.settings.Things, model.Thing{ID: id, Name: id, Kind: model.KindWebsite, Address: address, Added: 1})
	}
	tried := map[string]time.Time{}
	now := time.Date(2030, 4, 1, 0, 0, 0, 0, time.UTC)
	a.away.ran = time.Hour
	a.askDomains(context.Background(), tried, now)
	if len(a.domains) != 4 || a.domains["www.example.co.uk"].Name != "example.co.uk" || !a.domains["example.ph"].Silent || a.domains["www.example.com"].End == 0 {
		t.Fatal(a.domains)
	}
	was := asked
	a.askDomains(context.Background(), tried, now.Add(10*time.Minute))
	if asked != was {
		t.Fatal("once a day is enough")
	}
	at := func(day int, want string) *model.Problem {
		t.Helper()
		a.judgeDomains(time.Date(2030, 4, day, 5, 0, 0, 0, time.UTC))
		got := openTitles(a)
		if !strings.HasPrefix(got, want) || want == "" && got != "" || strings.Contains(got, "\n") {
			t.Fatal(day, got)
		}
		for _, p := range a.problems {
			if p.Kind == model.IsDomain && p.End == 0 {
				return p
			}
		}
		return nil
	}
	at(5, "")
	at(10, "example.com ends in 20 days / Renew it").SetSent("telegram", model.Sent{ID: "1"})
	if len(at(15, "example.com ends in 15 days").Messages) != 1 {
		t.Fatal("the same message only changes")
	}
	if p := at(24, "example.com ends in 6 days"); p.Messages["telegram"].ID != "" || p.Handled(h.now) {
		t.Fatal("a week before, it is a new message")
	}
	at(30, "example.com ends today")
	for host, d := range a.domains {
		if d.Name == "example.com" {
			d.End += 365 * 86400
			a.domains[host] = d
		}
	}
	at(30, "")
}

// emptyHouse watches only the internet.
func emptyHouse(t *testing.T) *house {
	h := newHouse(t)
	h.app.settings.Things = h.app.settings.Things[:1]
	return h
}

func TestContainersThatAreNotHereYet(t *testing.T) {
	h, tell := dockerHome(t, box("web", "running"), box("db", "running"))
	tell(6*time.Minute, box("web", "running"), box("db", "running"))
	ids := h.app.watchedContainers()
	h.app.settings.Things = append(h.app.settings.Things, model.Thing{ID: "page", Name: "page", Kind: model.KindWebsite, Address: "http://10.0.0.5:81", RunsOn: ids["web"]})
	h.app.store.StartOutage(ids["web"], h.now)
	h.app.store.EndOutage(ids["web"], h.now.Add(time.Second))
	h.app.settings.Docker.Missing = []string{"web", "db"}
	h.app.docker = Containers{}
	status := func() string { return h.app.viewOf(mustThing(t, h.app, ids["web"]), nil, nil, h.now).Status }
	page := func(long time.Duration, list ...model.Container) {
		for end := h.now.Add(long); h.now.Before(end); h.now = h.now.Add(20 * time.Second) {
			if list != nil {
				text, _ := json.Marshal(model.DockerNews{List: list})
				h.app.takeNews(string(text), h.now)
			}
			r := map[string]check.Result{model.InternetID: {OK: true}, "page": check.Failed("It does not answer.")}
			h.app.addContainers(r, h.now)
			h.app.judge(r, h.now)
		}
	}
	page(30*time.Minute, box("db", "running"))
	if got := containerNames(h.app); got != "web db" || status() != "away" || openTitles(h.app) != "" {
		t.Fatal(got, status(), openTitles(h.app))
	}
	if out, _ := h.app.store.Outages(ids["web"], h.now.Add(-24*time.Hour)); len(out) != 1 {
		t.Fatal("its history is gone")
	}
	// Nobody hears from Docker any more, so the page is not quiet because of it.
	page(15 * time.Minute)
	if status() == "away" || !strings.HasPrefix(openTitles(h.app), "page is down") {
		t.Fatal(status(), openTitles(h.app))
	}
	page(time.Minute, box("db", "running"), box("web", "running"))
	if len(h.app.settings.Docker.Missing) != 0 || status() != "working" {
		t.Fatal(h.app.settings.Docker.Missing, status())
	}
	// From now on it is like any other.
	page(6*time.Minute, box("db", "running"))
	if got := containerNames(h.app); got != "web db" {
		t.Fatal(got)
	}
	h.app.settings.Docker.Missing = []string{"db"}
	if err := h.app.remove(ids["db"]); err != nil || len(h.app.settings.Docker.Missing) != 0 {
		t.Fatal("a forgotten one is still waited for", err)
	}
}

func mustThing(t *testing.T, a *App, id string) model.Thing {
	t.Helper()
	x, ok := a.settings.Thing(id)
	if !ok {
		t.Fatal("no thing", id)
	}
	return x
}
