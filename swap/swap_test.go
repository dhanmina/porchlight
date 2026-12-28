package swap

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// docker is a pretend Docker. It can break at every question, or lose its power there.
type docker struct {
	t          *testing.T
	mu         sync.Mutex
	data       string // the folder that both versions share
	containers map[string]*box
	images     map[string]string // name, ID
	execs      map[string]*run
	made       int

	calls    int
	breakAt  int  // this question gets an error
	cutAt    int  // from this one on, nobody answers
	late     bool // the question still works, but the answer is lost
	bad      bool // the new version does not start
	sick     bool // it starts, but does not answer
	asked    []string
	networks []string
}

type box struct {
	id, name, image string
	config          map[string]any
	host            map[string]any
	nets            map[string]any
	running         bool
	starts          int
}

type run struct {
	of   *box
	what string
}

func newDocker(t *testing.T) (*docker, *Swapper) {
	d := &docker{t: t, data: t.TempDir(), containers: map[string]*box{}, images: map[string]string{official + ":v1.0": "img-old", official + ":latest": "img-old", official + ":v2.0": "img-new"}, execs: map[string]*run{}}
	d.containers["old1"] = &box{id: "old1", name: "porchlight", image: "img-old", running: true, starts: 1,
		config: map[string]any{"Image": official, "Env": []any{"PORCHLIGHT_DATA=" + d.data, "TZ=Asia/Manila", "FROM=old"}, "Hostname": "old1", "Cmd": nil, "Labels": map[string]any{"mine": "yes", "version": "v1.0"}},
		host:   map[string]any{"NetworkMode": "bridge", "PortBindings": map[string]any{port: []any{map[string]any{"HostPort": "9000"}}}, "RestartPolicy": map[string]any{"Name": "unless-stopped"}},
		nets:   map[string]any{"bridge": map[string]any{}, "home": map[string]any{"Aliases": []any{"old1", "light"}}}}
	d.write("settings.json", "old settings")
	d.write("history.db", "old history")
	path := filepath.Join(t.TempDir(), "s")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: d}}
	server.Start()
	t.Cleanup(server.Close)
	return d, &Swapper{Socket: path, Data: "/data", Version: "v2.0", Patience: 5 * time.Second, pause: time.Millisecond}
}

func (d *docker) write(name, text string) {
	if err := os.WriteFile(filepath.Join(d.data, name), []byte(text), 0o600); err != nil {
		d.t.Fatal(err)
	}
}

func (d *docker) read(name string) string {
	data, _ := os.ReadFile(filepath.Join(d.data, name))
	return string(data)
}

func (d *docker) find(key string) *box {
	if c := d.containers[key]; c != nil {
		return c
	}
	for _, c := range d.containers {
		if c.name == key {
			return c
		}
	}
	return nil
}

func (d *docker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls++
	if d.cutAt != 0 && d.calls >= d.cutAt && !(d.late && d.calls == d.cutAt) {
		panic(http.ErrAbortHandler)
	}
	if d.calls == d.breakAt {
		w.WriteHeader(500)
		fmt.Fprint(w, `{"message":"pretend trouble"}`)
		return
	}
	d.asked = append(d.asked, r.Method+" "+r.URL.Path)
	code, answer := d.answer(r)
	if d.cutAt != 0 && d.calls == d.cutAt {
		panic(http.ErrAbortHandler)
	}
	w.WriteHeader(code)
	if text, ok := answer.(string); ok {
		fmt.Fprint(w, text)
	} else if answer != nil {
		json.NewEncoder(w).Encode(answer)
	}
}

func (d *docker) answer(r *http.Request) (int, any) {
	var in map[string]any
	json.NewDecoder(r.Body).Decode(&in)
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	last := parts[len(parts)-1]
	no := func(code int, text string) (int, any) { return code, map[string]string{"message": text} }
	switch parts[0] {
	case "containers":
		if parts[1] == "json" {
			list := []any{}
			for _, c := range d.containers {
				list = append(list, map[string]any{"Id": c.id, "Names": []string{"/" + c.name}, "Command": "/porchlight"})
			}
			return 200, list
		}
		if parts[1] == "create" {
			name := r.URL.Query().Get("name")
			if d.find(name) != nil {
				return no(409, "the name is taken")
			}
			d.made++
			c := &box{id: fmt.Sprint("new", d.made), name: name, image: d.images[in["Image"].(string)+":latest"], config: in, nets: map[string]any{}}
			c.host, _ = in["HostConfig"].(map[string]any)
			d.containers[c.id] = c
			return 201, map[string]string{"Id": c.id}
		}
		c := d.find(parts[1])
		if c == nil {
			return no(404, "no such container: "+parts[1])
		}
		switch last {
		case "json":
			return 200, map[string]any{"Id": c.id, "Name": "/" + c.name, "Image": c.image, "Path": "/porchlight", "Args": []string{}, "State": map[string]any{"Running": c.running}, "RestartCount": 0, "Config": c.config, "HostConfig": c.host, "NetworkSettings": map[string]any{"Networks": c.nets}, "Mounts": []any{}}
		case "rename":
			name := r.URL.Query().Get("name")
			if d.find(name) != nil {
				return no(409, "the name is taken")
			}
			c.name = name
		case "stop":
			c.running = false
		case "start":
			for _, other := range d.containers {
				if other != c && other.running {
					d.t.Error("two at the same time")
				}
			}
			c.running, c.starts = true, c.starts+1
			if c.image == "img-new" {
				d.write("settings.json", "new settings") // the new version changes the files
				d.write("more.json", "only the new one knows this")
				if d.bad {
					c.running = false
				}
			}
		case "exec":
			id := fmt.Sprint("exec", len(d.execs))
			d.execs[id] = &run{c, fmt.Sprint(in["Cmd"])}
			return 201, map[string]string{"Id": id}
		default:
			if r.Method == "DELETE" {
				delete(d.containers, c.id)
			}
		}
		return 204, nil
	case "exec":
		e := d.execs[parts[1]]
		if last == "start" {
			if strings.Contains(e.what, "version") {
				return 200, map[string]string{"img-old": "v1.0", "img-new": "v2.0"}[e.of.image] + "\n"
			}
			return 200, ""
		}
		code := 0
		if d.sick && e.of.image == "img-new" {
			code = 1
		}
		return 200, map[string]int{"ExitCode": code}
	case "images":
		if last == "json" && len(parts) == 2 {
			list := []any{}
			for name, id := range d.images {
				list = append(list, map[string]any{"Id": id, "RepoTags": []string{name}})
			}
			return 200, list
		}
		if last == "tag" {
			d.images[r.URL.Query().Get("repo")+":"+r.URL.Query().Get("tag")] = d.images[strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/images/"), "/tag")]
			return 201, nil
		}
		if r.Method == "DELETE" {
			delete(d.images, strings.TrimPrefix(r.URL.Path, "/images/"))
			return 200, nil
		}
		return 200, map[string]any{"Id": "img-new", "Config": map[string]any{"Env": []any{"FROM=old"}, "Labels": map[string]any{"version": "v1.0"}}}
	case "networks":
		d.networks = append(d.networks, parts[1])
		return 200, nil
	}
	return no(404, "what is "+r.URL.Path)
}

// whole checks that one Porchlight runs, under its own name, with the data that belongs to it.
func (d *docker) whole(t *testing.T, what string) (isNew bool) {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.containers) != 1 {
		for _, c := range d.containers {
			t.Logf("%+v", *c)
		}
		t.Fatalf("%s: %d containers", what, len(d.containers))
	}
	for _, c := range d.containers {
		if c.name != "porchlight" || !c.running {
			t.Fatalf("%s: %+v", what, *c)
		}
		isNew = c.image == "img-new"
	}
	settings, more := "old settings", ""
	if isNew {
		settings, more = "new settings", "only the new one knows this"
	}
	if d.read("settings.json") != settings || d.read("history.db") != "old history" || d.read("more.json") != more {
		t.Fatalf("%s: new %v, but the data is %q %q %q", what, isNew, d.read("settings.json"), d.read("history.db"), d.read("more.json"))
	}
	return isNew
}

func TestSwap(t *testing.T) {
	d, s := newDocker(t)
	if err := s.Swap(t.Context(), "porchlight"); err != nil {
		t.Fatal(err)
	}
	if !d.whole(t, "a good update") {
		t.Fatal("it is still the old one")
	}
	c := d.find("porchlight")
	config, _ := json.Marshal(c.config)
	for _, keep := range []string{"TZ=Asia/Manila", `"mine":"yes"`, `"HostPort":"9000"`, "unless-stopped", "PORCHLIGHT_DATA"} {
		if !strings.Contains(string(config), keep) {
			t.Errorf("%s is lost", keep)
		}
	}
	for _, away := range []string{"FROM=old", `"version":"v1.0"`, `"Hostname"`} {
		if strings.Contains(string(config), away) {
			t.Errorf("%s came along from the old version", away)
		}
	}
	if fmt.Sprint(d.networks) != "[home]" {
		t.Error(d.networks)
	}
	if _, err := os.Stat(filepath.Join(d.data, safeDir)); err == nil {
		t.Error("the copy of the data is still there")
	}
}

func TestBadVersionGoesBack(t *testing.T) {
	for _, what := range []string{"it stops", "it does not answer"} {
		d, s := newDocker(t)
		d.bad, d.sick = what == "it stops", what != "it stops"
		s.Patience = 50 * time.Millisecond
		if err := s.Swap(t.Context(), "porchlight"); err == nil {
			t.Fatal(what, "and nobody says it")
		}
		if d.whole(t, what) {
			t.Fatal(what)
		}
	}
}

// Every question to Docker breaks once. The owner always has a Porchlight that works.
func TestEveryStepBreaks(t *testing.T) {
	d, s := newDocker(t)
	if err := s.Swap(t.Context(), "porchlight"); err != nil {
		t.Fatal(err)
	}
	steps := d.calls
	for step := 1; step <= steps; step++ {
		d, s := newDocker(t)
		d.breakAt = step
		s.Swap(t.Context(), "porchlight")
		what := fmt.Sprintf("step %d breaks", step)
		if len(d.containers) == 2 { // only the old one could not be removed
			if old := d.find("old1"); old == nil || old.running || !d.find("porchlight").running {
				t.Fatal(what, d.asked)
			}
			continue
		}
		d.whole(t, what)
	}
}

// The power goes away at every step, before or after Docker did it, also while a bad version
// goes back. The next start repairs it.
func TestPowerCutAtEveryStep(t *testing.T) {
	for _, bad := range []bool{false, true} {
		d, s := newDocker(t)
		d.bad = bad
		s.Swap(t.Context(), "porchlight")
		steps := d.calls
		for step := 1; step <= steps; step++ {
			for _, late := range []bool{false, true} {
				d, s := newDocker(t)
				d.bad, d.cutAt, d.late = bad, step, late
				s.Swap(t.Context(), "porchlight")
				what := fmt.Sprintf("bad %v, no power at step %d, done %v", bad, step, late)
				d.mu.Lock()
				d.cutAt = 0
				d.mu.Unlock()
				err := (&Swapper{Socket: s.Socket, Data: "/data", Version: "v2.0"}).Recover(context.Background())
				if err != nil && !strings.Contains(err.Error(), "restarted in the middle") {
					t.Fatal(what, err)
				}
				if isNew := d.whole(t, what); isNew && bad {
					t.Fatal(what, "and the bad one stays")
				}
			}
		}
	}
}
