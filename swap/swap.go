// Package swap puts a new version of Porchlight in the place of the old one, and puts the
// old one back when the new one does not work. It runs for a moment in its own container,
// so the Porchlight that is always on never gets the keys to Docker.
package swap

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

const (
	official = "ghcr.io/dhanmina/porchlight"
	oldName  = "-before-update"
	safeDir  = "before-update" // in the data folder
)

// Docker is the socket of Docker. Data is the data folder of the old container. Patience is
// how long a new version may take to start.
type Swapper struct {
	Socket   string
	Data     string
	Version  string // of the new one, which is this program
	Patience time.Duration
	pause    time.Duration // between two looks at it, shorter in a test
	http     *http.Client
}

type object = map[string]any

func (s *Swapper) call(ctx context.Context, method, path string, send, into any) error {
	res, err := s.open(ctx, method, path, send)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if into != nil && len(data) > 0 {
		return json.Unmarshal(data, into)
	}
	return nil
}

// open asks Docker something. Whoever calls it reads the answer and closes it.
func (s *Swapper) open(ctx context.Context, method, path string, send any) (*http.Response, error) {
	if s.http == nil {
		s.http = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", s.Socket)
		}}}
	}
	var body io.Reader
	if send != nil {
		data, err := json.Marshal(send)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := s.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Docker does not answer: %w", err)
	}
	if res.StatusCode >= 400 {
		defer res.Body.Close()
		var no struct{ Message string }
		json.NewDecoder(res.Body).Decode(&no)
		return nil, fmt.Errorf("Docker says: %s", cmp.Or(no.Message, res.Status))
	}
	return res, nil
}

type container struct {
	ID    string `json:"Id"`
	Name  string
	Image string // the ID of its image
	Path  string // the program, and what it was asked to do
	Args  []string
	State struct {
		Running bool
	}
	RestartCount    int
	Config          object
	HostConfig      object
	NetworkSettings struct{ Networks map[string]object }
	Mounts          []struct{ Type, Name, Source, Destination string }
}

func (c container) name() string { return strings.TrimPrefix(c.Name, "/") }

// data is the folder of the data, in case the owner chose another one.
func (c container) data(normal string) string {
	env, _ := c.Config["Env"].([]any)
	for _, v := range env {
		text, _ := v.(string)
		if path, ok := strings.CutPrefix(text, "PORCHLIGHT_DATA="); ok && filepath.IsAbs(path) {
			return path
		}
	}
	return normal
}

func (s *Swapper) inspect(ctx context.Context, id string) (c container, err error) {
	err = s.call(ctx, "GET", "/containers/"+url.PathEscape(id)+"/json", nil, &c)
	return c, err
}

// Swap replaces a container. Until the last moment the old one keeps running, and
// every error leaves a Porchlight that works.
func (s *Swapper) Swap(ctx context.Context, id string) error {
	old, err := s.inspect(ctx, id)
	if err != nil {
		return err
	}
	if strings.HasSuffix(old.name(), oldName) {
		return errors.New("That is the old container of an update that stopped halfway.")
	}
	if remove, _ := old.HostConfig["AutoRemove"].(bool); remove {
		return errors.New("This container was started with --rm, so Docker would delete it. Start it without that.")
	}
	if !old.State.Running {
		return errors.New("Porchlight does not run, so there is nothing to update.")
	}
	s.Data = old.data(s.Data)
	was, _, err := s.run(ctx, old.ID, "/porchlight", "version")
	if err != nil {
		return err
	}
	if was = strings.TrimSpace(was); !check.IsNewer(s.Version, was) {
		return fmt.Errorf("%s is not newer than %s.", s.Version, was)
	}
	ref, err := s.imageFor(old)
	if err != nil {
		return err
	}
	var image struct{ Config object }
	if err := s.call(ctx, "GET", "/images/"+old.Image+"/json", nil, &image); err != nil {
		return err
	}
	if err := s.enoughSpace(); err != nil {
		return err
	}
	if err := s.nameImage(ctx, ref); err != nil {
		return err
	}
	name := old.name()
	if err := s.rename(ctx, old.ID, name+oldName); err != nil {
		return err
	}
	next, err := s.create(ctx, name, ref, old, image.Config)
	if err != nil {
		return s.goBack(ctx, name, old.ID, next, false, err)
	}
	// From here nothing is checked, so it has to be quick.
	if err := s.stop(ctx, old.ID); err != nil {
		return s.goBack(ctx, name, old.ID, next, false, err)
	}
	if err := s.keepData(); err != nil {
		return s.goBack(ctx, name, old.ID, next, false, err)
	}
	if err := s.start(ctx, next); err != nil {
		return s.goBack(ctx, name, old.ID, next, true, err)
	}
	return s.finish(ctx, old.ID, old.Image, next)
}

// Recover goes on after a power cut in the middle of an update. Nothing halfway means nothing to do.
func (s *Swapper) Recover(ctx context.Context) error {
	var list []struct {
		ID    string `json:"Id"`
		Names []string
	}
	if err := s.call(ctx, "GET", "/containers/json?all=1", nil, &list); err != nil {
		return err
	}
	for _, c := range list {
		for _, name := range c.Names {
			name, half := strings.CutSuffix(strings.TrimPrefix(name, "/"), oldName)
			if !half {
				continue
			}
			old, err := s.inspect(ctx, c.ID)
			if err != nil {
				return err
			}
			s.Data = old.data(s.Data)
			next := ""
			if new, err := s.inspect(ctx, name); err == nil {
				next = new.ID
			}
			safe := filepath.Join(s.Data, safeDir)
			if _, err := os.Stat(filepath.Join(safe, "done")); err == nil && next != "" {
				return s.finish(ctx, c.ID, old.Image, next)
			}
			_, err = os.Stat(filepath.Join(safe, "ready"))
			return s.goBack(ctx, name, c.ID, next, err == nil, errors.New("The server restarted in the middle of the update."))
		}
	}
	return nil
}

func (s *Swapper) finish(ctx context.Context, old, oldImage, next string) error {
	// The new version works. After this mark nobody goes back, also when Docker or the
	// power goes away now.
	safe := filepath.Join(s.Data, safeDir)
	if err := model.WriteFile(filepath.Join(safe, "done"), nil); err != nil {
		return err
	}
	if err := s.call(ctx, "DELETE", "/containers/"+old, nil, nil); err != nil {
		fmt.Fprintln(os.Stderr, "could not remove the old container:", err)
		return nil // Recover does it later, and needs the mark
	}
	os.RemoveAll(safe)
	// The new image and the one before it stay, older ones of Porchlight go.
	now, err := s.inspect(ctx, next)
	if err != nil {
		return nil
	}
	var images []struct {
		ID       string `json:"Id"`
		RepoTags []string
	}
	filter := url.QueryEscape(`{"reference":["` + official + `"]}`)
	if s.call(ctx, "GET", "/images/json?filters="+filter, nil, &images) != nil {
		return nil
	}
	for _, image := range images {
		if image.ID == oldImage || image.ID == now.Image {
			continue
		}
		for _, tag := range image.RepoTags {
			s.call(ctx, "DELETE", "/images/"+tag, nil, nil)
		}
	}
	return nil
}

// goBack puts the old container back. The reason of the trouble comes back as the error.
func (s *Swapper) goBack(ctx context.Context, name, old, next string, data bool, reason error) error {
	ctx = context.WithoutCancel(ctx)
	if next != "" {
		if err := s.call(ctx, "DELETE", "/containers/"+next+"?force=1", nil, nil); err != nil {
			return errors.Join(reason, err)
		}
	}
	if data {
		if err := s.returnData(); err != nil {
			return errors.Join(reason, fmt.Errorf("could not bring the data back: %w", err))
		}
	}
	os.RemoveAll(filepath.Join(s.Data, safeDir))
	c, err := s.inspect(ctx, old)
	// The name comes last. Until then Recover knows that something is not finished.
	if err == nil && !c.State.Running {
		err = s.call(ctx, "POST", "/containers/"+old+"/start", nil, nil)
	}
	if err == nil && c.name() != name {
		err = s.rename(ctx, old, name)
	}
	return errors.Join(reason, err)
}

// imageFor decides how the new image is called in the new container.
func (s *Swapper) imageFor(old container) (string, error) {
	ref, _ := old.Config["Image"].(string)
	repo, tag, _ := strings.Cut(ref, ":")
	if repo == official && (tag == "" || tag == "latest") {
		return ref, nil
	}
	labels, _ := old.Config["Labels"].(object)
	if _, compose := labels["com.docker.compose.project"]; compose {
		return "", fmt.Errorf("Your compose.yml asks for the image %s. Change it to %s, and run it once more.", ref, official)
	}
	return official, nil
}

func (s *Swapper) nameImage(ctx context.Context, ref string) error {
	repo, tag, _ := strings.Cut(ref, ":")
	return s.call(ctx, "POST", "/images/"+official+":"+s.Version+"/tag?repo="+url.QueryEscape(repo)+"&tag="+cmp.Or(tag, "latest"), nil, nil)
}

// create makes the new container just like the old one. What came from the old image, and
// not from the owner, is left out, so the new image can have its own.
func (s *Swapper) create(ctx context.Context, name, ref string, old container, image object) (string, error) {
	config := maps.Clone(old.Config)
	config["Image"] = ref
	if host, _ := config["Hostname"].(string); host != "" && strings.HasPrefix(old.ID, host) {
		delete(config, "Hostname")
	}
	for _, key := range []string{"Cmd", "Entrypoint", "WorkingDir", "User", "Healthcheck", "ExposedPorts", "Volumes", "StopSignal", "Shell"} {
		if same(config[key], image[key]) {
			delete(config, key)
		}
	}
	if env, _ := config["Env"].([]any); env != nil {
		usual, _ := image["Env"].([]any)
		config["Env"] = slices.DeleteFunc(slices.Clone(env), func(v any) bool { return slices.Contains(usual, v) })
	}
	if labels, _ := config["Labels"].(object); labels != nil {
		usual, _ := image["Labels"].(object)
		labels = maps.Clone(labels)
		maps.DeleteFunc(labels, func(k string, v any) bool { return usual[k] == v })
		// Compose compares this one, and would make the container once more without it.
		if _, ok := labels["com.docker.compose.image"]; ok {
			var new struct {
				ID string `json:"Id"`
			}
			if err := s.call(ctx, "GET", "/images/"+official+":"+s.Version+"/json", nil, &new); err != nil {
				return "", err
			}
			labels["com.docker.compose.image"] = new.ID
		}
		config["Labels"] = labels
	}
	host := maps.Clone(old.HostConfig)
	// Without -v, Docker made a volume without a name. The data in it must come along.
	binds, _ := host["Binds"].([]any)
	binds = slices.Clone(binds)
	for _, m := range old.Mounts {
		if m.Type == "volume" && m.Name != "" && !hasMount(host, m.Destination) {
			binds = append(binds, m.Name+":"+m.Destination)
		}
	}
	host["Binds"] = binds
	config["HostConfig"] = host

	networks := map[string]object{}
	mode, _ := host["NetworkMode"].(string)
	if mode != "host" && mode != "none" && !strings.HasPrefix(mode, "container:") {
		for net, was := range old.NetworkSettings.Networks {
			if net == "bridge" {
				continue
			}
			end := object{"IPAMConfig": was["IPAMConfig"], "Links": was["Links"], "DriverOpts": was["DriverOpts"]}
			if aliases, _ := was["Aliases"].([]any); aliases != nil {
				end["Aliases"] = slices.DeleteFunc(slices.Clone(aliases), func(v any) bool { a, _ := v.(string); return a != "" && strings.HasPrefix(old.ID, a) })
			}
			networks[net] = end
		}
	}
	// Older versions of Docker take only one network here, the others are added after it.
	first := mode
	if _, ok := networks[first]; !ok {
		first = ""
	} else {
		config["NetworkingConfig"] = object{"EndpointsConfig": object{first: networks[first]}}
	}
	var made struct {
		ID string `json:"Id"`
	}
	if err := s.call(ctx, "POST", "/containers/create?name="+url.QueryEscape(name), config, &made); err != nil {
		return "", err
	}
	for net, end := range networks {
		if net == first {
			continue
		}
		if err := s.call(ctx, "POST", "/networks/"+url.PathEscape(net)+"/connect", object{"Container": made.ID, "EndpointConfig": end}, nil); err != nil {
			return made.ID, err
		}
	}
	return made.ID, nil
}

func same(x, y any) bool {
	a, _ := json.Marshal(x)
	b, _ := json.Marshal(y)
	return bytes.Equal(a, b)
}

func hasMount(host object, destination string) bool {
	binds, _ := host["Binds"].([]any)
	for _, b := range binds {
		text, _ := b.(string)
		if parts := strings.Split(text, ":"); len(parts) > 1 && parts[1] == destination {
			return true
		}
	}
	mounts, _ := host["Mounts"].([]any)
	for _, m := range mounts {
		if one, _ := m.(object); one["Target"] == destination {
			return true
		}
	}
	return false
}

func (s *Swapper) rename(ctx context.Context, id, name string) error {
	return s.call(ctx, "POST", "/containers/"+id+"/rename?name="+url.QueryEscape(name), nil, nil)
}

// stop gives Porchlight time to write what it has in memory.
func (s *Swapper) stop(ctx context.Context, id string) error {
	return s.call(ctx, "POST", "/containers/"+id+"/stop?t=60", nil, nil)
}

// start waits until the new one says that it is well.
func (s *Swapper) start(ctx context.Context, id string) error {
	if err := s.call(ctx, "POST", "/containers/"+id+"/start", nil, nil); err != nil {
		return err
	}
	end := time.Now().Add(cmp.Or(s.Patience, 90*time.Second))
	good := 0
	for time.Now().Before(end) {
		time.Sleep(cmp.Or(s.pause, time.Second))
		c, err := s.inspect(ctx, id)
		if err != nil {
			return err
		}
		if !c.State.Running || c.RestartCount > 0 {
			return errors.New("The new version stopped right after its start.")
		}
		if _, code, err := s.run(ctx, id, "/porchlight", "health"); err != nil || code != 0 {
			good = 0
			continue
		}
		// Three times in a row, so one that falls over after a second does not pass.
		if good++; good == 3 {
			return nil
		}
	}
	return errors.New("The new version did not answer in time.")
}

// run does one command in a container and gives its output.
func (s *Swapper) run(ctx context.Context, id string, command ...string) (string, int, error) {
	var made struct {
		ID string `json:"Id"`
	}
	if err := s.call(ctx, "POST", "/containers/"+id+"/exec", object{"Cmd": command, "AttachStdout": true, "Tty": true}, &made); err != nil {
		return "", 0, err
	}
	data, err := json.Marshal(object{"Tty": true})
	if err != nil {
		return "", 0, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://docker/exec/"+made.ID+"/start", bytes.NewReader(data))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := s.http.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	if err != nil {
		return "", 0, err
	}
	var after struct{ ExitCode int }
	err = s.call(ctx, "GET", "/exec/"+made.ID+"/json", nil, &after)
	return string(out), after.ExitCode, err
}

// The new version may change the files, so a copy waits until it works.

func (s *Swapper) files() []string {
	list, _ := filepath.Glob(filepath.Join(s.Data, "*"))
	return slices.DeleteFunc(list, func(path string) bool {
		info, err := os.Lstat(path)
		return err != nil || !info.Mode().IsRegular()
	})
}

func (s *Swapper) enoughSpace() error {
	need := int64(20 << 20)
	for _, path := range s.files() {
		if info, err := os.Stat(path); err == nil {
			need += info.Size()
		}
	}
	var disk syscall.Statfs_t
	if err := syscall.Statfs(s.Data, &disk); err != nil {
		return err
	}
	if int64(disk.Bavail)*int64(disk.Bsize) < need {
		return fmt.Errorf("The disk of Porchlight needs %d MB of space for the update.", need>>20)
	}
	return nil
}

func (s *Swapper) keepData() error {
	safe := filepath.Join(s.Data, safeDir)
	if err := os.RemoveAll(safe); err != nil {
		return err
	}
	if err := os.Mkdir(safe, 0o700); err != nil {
		return err
	}
	for _, path := range s.files() {
		if err := copyFile(path, filepath.Join(safe, filepath.Base(path))); err != nil {
			return err
		}
	}
	// Only a full copy may go back.
	return model.WriteFile(filepath.Join(safe, "ready"), nil)
}

func (s *Swapper) returnData() error {
	safe := filepath.Join(s.Data, safeDir)
	kept, err := os.ReadDir(safe)
	if err != nil {
		return err
	}
	for _, path := range s.files() {
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	for _, file := range kept {
		if file.Name() == "ready" || file.Name() == "done" {
			continue
		}
		if err := copyFile(filepath.Join(safe, file.Name()), filepath.Join(s.Data, file.Name())); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if owner, ok := info.Sys().(*syscall.Stat_t); ok {
		out.Chown(int(owner.Uid), int(owner.Gid))
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return errors.Join(out.Sync(), out.Close())
}
