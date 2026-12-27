package swap

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The helper is a second small container. It is the only part of Porchlight that is always on
// and may talk to Docker. It has no network and no page. It asks Porchlight all the time if
// there is something to do. All that Porchlight can answer is "update" and a version, or if it
// wants to hear about containers (docker.go).

const (
	mainName   = "porchlight"
	helperName = "porchlight-updater"
	swapName   = "porchlight-swap"
	nextName   = "-next" // the helper that takes over after an update
	socket     = "/var/run/docker.sock"
	project    = "com.docker.compose.project"
	port       = "8060/tcp"
	normalPort = "8060"
)

var errPort = errors.New("The port is already used.")

var isVersion = regexp.MustCompile(`^v\d{1,4}(\.\d{1,4}){0,2}$`)

func (c container) does(work string) bool {
	return c.Path == "/porchlight" && len(c.Args) > 0 && c.Args[0] == work
}

func (c container) isPorchlight() bool {
	return c.Path == "/porchlight" && (len(c.Args) == 0 || strings.HasPrefix(c.Args[0], "-")) && !strings.HasSuffix(c.name(), oldName)
}

func (c container) label(key string) string {
	labels, _ := c.Config["Labels"].(object)
	text, _ := labels[key].(string)
	return text
}

// all lists the containers of Porchlight.
func (s *Swapper) all(ctx context.Context) (list []container, err error) {
	type one struct {
		ID      string `json:"Id"`
		Command string
	}
	var ids []one
	if err := s.call(ctx, "GET", "/containers/json?all=1", nil, &ids); err != nil {
		return nil, err
	}
	// Only ours matter, so the others need no closer look.
	if ours := slices.DeleteFunc(slices.Clone(ids), func(x one) bool { return !isOurs(x.Command) }); len(ours) > 0 {
		ids = ours
	}
	for _, x := range ids {
		// One may be gone in the meantime.
		if c, err := s.inspect(ctx, x.ID); err == nil {
			list = append(list, c)
		}
	}
	return list, nil
}

// self is the container that this program runs in.
func (s *Swapper) self(ctx context.Context) (container, error) {
	name, err := os.Hostname()
	if err != nil {
		return container{}, err
	}
	c, err := s.inspect(ctx, name)
	if err != nil {
		return c, fmt.Errorf("Porchlight cannot find its own container: %w", err)
	}
	return c, nil
}

// socketOf is where Docker's socket is on the server itself.
func (c container) socketOf() string {
	for _, m := range c.Mounts {
		if m.Destination == socket && m.Source != "" {
			return m.Source
		}
	}
	return socket
}

// Install starts Porchlight, or updates the one that is there, and puts the helper beside it.
func (s *Swapper) Install(ctx context.Context, wantPort string) (string, error) {
	if _, err := os.Stat(s.Socket); err != nil {
		return "", errors.New("Docker's socket is missing. Copy the whole command, with -v /var/run/docker.sock:/var/run/docker.sock in it.")
	}
	if n, err := strconv.Atoi(cmp.Or(wantPort, normalPort)); err != nil || n < 1 || n > 65535 {
		return "", errors.New("The port must be a number, like: install 9000")
	}
	me, err := s.self(ctx)
	if err != nil {
		return "", err
	}
	list, err := s.all(ctx)
	if err != nil {
		return "", err
	}
	if err := s.call(ctx, "POST", "/images/"+me.Image+"/tag?repo="+url.QueryEscape(official)+"&tag="+s.Version, nil, nil); err != nil {
		return "", err
	}
	if slices.ContainsFunc(list, func(c container) bool { return strings.HasSuffix(c.name(), oldName) }) {
		if err := s.repair(ctx, me); err != nil {
			return "", err
		}
		if list, err = s.all(ctx); err != nil {
			return "", err
		}
	}
	found := slices.DeleteFunc(slices.Clone(list), func(c container) bool { return !c.isPorchlight() })
	said := ""
	switch len(found) {
	case 0:
		p, err := s.firstOn(ctx, wantPort)
		if err != nil {
			return "", err
		}
		said = fmt.Sprintf("Porchlight %s is running.", s.Version)
		if wantPort == "" && p != normalPort {
			said += fmt.Sprintf(" Port %s was already used, so it took %s.", normalPort, p)
		}
		said += fmt.Sprintf("\nOpen http://your-server:%s and choose a password.", p)
	case 1:
		old := found[0]
		if wantPort != "" {
			return "", errors.New("Porchlight is already there and keeps its port. To update it, run the command without the number at the end.")
		}
		if !old.State.Running {
			return "", fmt.Errorf("Porchlight is there, but it does not run. Start it with: docker start %s", old.name())
		}
		// A helper would take our update for one that stopped halfway, so it sleeps until we are done.
		wake := s.sleep(ctx, list)
		switch answer, err := s.swapWith(ctx, me, me.Image, old.ID, old.ID); {
		case err != nil:
			wake()
			return "", err
		case answer == "done":
			said = fmt.Sprintf("Porchlight is now %s. Your settings and history are still there.", s.Version)
		case strings.Contains(answer, "is not newer than"):
			said = "Porchlight is already there, and it is new enough."
		default:
			wake()
			return "", errors.New(answer)
		}
	default:
		return "", errors.New("There is more than one Porchlight here, so nothing was changed.")
	}
	if err := s.addHelper(ctx, me, list); err != nil {
		return "", fmt.Errorf("%s But the button for updates could not be added. %w", strings.ReplaceAll(said, "\n", " "), err)
	}
	return said + "\nFrom now on, you update it with one button on its page.", nil
}

// firstOn tries the port that the owner wants. Without a wish, it takes the next free one.
func (s *Swapper) firstOn(ctx context.Context, want string) (string, error) {
	if want != "" {
		err := s.first(ctx, want)
		if errors.Is(err, errPort) {
			err = fmt.Errorf("Port %s is already used. Nothing was changed. Try another one at the end of the command, like: install 9000", want)
		}
		return want, err
	}
	n, _ := strconv.Atoi(normalPort)
	for last := n + 20; n < last; n++ {
		if err := s.first(ctx, strconv.Itoa(n)); !errors.Is(err, errPort) {
			return strconv.Itoa(n), err
		}
	}
	return "", errors.New("Port 8060 and the ones after it are already used. Put a free one at the end of the command, like: install 9000")
}

// first makes the very first container, with the same rights as in compose.yml.
func (s *Swapper) first(ctx context.Context, hostPort string) error {
	config := object{
		"Image":        official,
		"ExposedPorts": object{port: object{}},
		"HostConfig": object{
			"Binds":          []string{mainName + ":/data"},
			"PortBindings":   object{port: []object{{"HostPort": hostPort}}},
			"RestartPolicy":  object{"Name": "unless-stopped"},
			"ReadonlyRootfs": true,
			"CapDrop":        []string{"ALL"},
			"CapAdd":         []string{"NET_RAW", "DAC_OVERRIDE"},
			"SecurityOpt":    []string{"no-new-privileges:true"},
		},
	}
	var made struct {
		ID string `json:"Id"`
	}
	if err := s.nameImage(ctx, official); err != nil {
		return err
	}
	if err := s.call(ctx, "POST", "/containers/create?name="+mainName, config, &made); err != nil {
		if strings.Contains(err.Error(), "already in use") {
			return errors.New("Another container already has the name porchlight. Rename it first.")
		}
		return err
	}
	err := s.start(ctx, made.ID)
	if err == nil {
		return nil
	}
	s.call(context.WithoutCancel(ctx), "DELETE", "/containers/"+made.ID+"?force=1", nil, nil)
	if text := err.Error(); strings.Contains(text, "already allocated") || strings.Contains(text, "address already in use") {
		return errPort
	}
	return err
}

// sleep stops the helpers, and gives a way to start them again.
func (s *Swapper) sleep(ctx context.Context, list []container) (wake func()) {
	helpers := slices.DeleteFunc(slices.Clone(list), func(c container) bool { return !c.does("updater") || !c.State.Running })
	for _, c := range helpers {
		s.call(ctx, "POST", "/containers/"+c.ID+"/stop?t=3", nil, nil)
	}
	return func() {
		for _, c := range helpers {
			s.call(context.WithoutCancel(ctx), "POST", "/containers/"+c.ID+"/start", nil, nil)
		}
	}
}

func (s *Swapper) addHelper(ctx context.Context, me container, list []container) error {
	for _, c := range list {
		if !c.does("updater") {
			continue
		}
		if c.label(project) != "" { // it belongs to a compose.yml
			return s.call(ctx, "POST", "/containers/"+c.ID+"/start", nil, nil) // fine too when it runs
		}
		if err := s.call(ctx, "DELETE", "/containers/"+c.ID+"?force=1", nil, nil); err != nil {
			return err
		}
	}
	if err := s.nameImage(ctx, official); err != nil {
		return err
	}
	return s.startNew(ctx, helperName, object{
		"Image":       official,
		"Cmd":         []string{"updater"},
		"Healthcheck": object{"Test": []string{"NONE"}},
		"HostConfig": object{
			"Binds":          []string{me.socketOf() + ":" + socket},
			"Tmpfs":          object{"/data": ""},
			"NetworkMode":    "none",
			"RestartPolicy":  object{"Name": "unless-stopped"},
			"ReadonlyRootfs": true,
			"CapDrop":        []string{"ALL"},
			"CapAdd":         []string{"DAC_OVERRIDE"},
			"SecurityOpt":    []string{"no-new-privileges:true", "label=disable"},
		},
	})
}

func (s *Swapper) startNew(ctx context.Context, name string, config object) error {
	var made struct {
		ID string `json:"Id"`
	}
	if err := s.call(ctx, "POST", "/containers/create?name="+url.QueryEscape(name), config, &made); err != nil {
		return err
	}
	return s.call(ctx, "POST", "/containers/"+made.ID+"/start", nil, nil)
}

// swapWith runs the swap from an image, with the data of a container. The answer is one line.
func (s *Swapper) swapWith(ctx context.Context, me container, image, data string, what string) (string, error) {
	s.call(ctx, "DELETE", "/containers/"+swapName+"?force=1", nil, nil) // from a power cut
	var made struct {
		ID string `json:"Id"`
	}
	err := s.call(ctx, "POST", "/containers/create?name="+swapName, object{
		"Image":       image,
		"Cmd":         []string{"swap", what},
		"Healthcheck": object{"Test": []string{"NONE"}},
		"HostConfig": object{
			"Binds":       []string{me.socketOf() + ":" + socket},
			"VolumesFrom": []string{data},
			"NetworkMode": "none",
			"SecurityOpt": []string{"label=disable"},
		},
	}, &made)
	if err != nil {
		return "", err
	}
	defer s.call(context.WithoutCancel(ctx), "DELETE", "/containers/"+made.ID+"?force=1&v=1", nil, nil)
	if err := s.call(ctx, "POST", "/containers/"+made.ID+"/start", nil, nil); err != nil {
		return "", err
	}
	if err := s.call(ctx, "POST", "/containers/"+made.ID+"/wait", nil, nil); err != nil {
		return "", err
	}
	out, err := s.logs(ctx, made.ID)
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return cmp.Or(lines[len(lines)-1], "It stopped without a reason."), nil
}

func (s *Swapper) logs(ctx context.Context, id string) (string, error) {
	res, err := s.open(ctx, "GET", "/containers/"+id+"/logs?stdout=1&stderr=1&tail=20", nil)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var out strings.Builder
	// Docker puts eight bytes before each piece, the last four are its length.
	head := make([]byte, 8)
	for {
		if _, err := io.ReadFull(res.Body, head); err != nil {
			return out.String(), nil
		}
		if _, err := io.CopyN(&out, res.Body, int64(binary.BigEndian.Uint32(head[4:]))); err != nil {
			return out.String(), nil
		}
	}
}

// pull downloads one version of the official image. One that is already here is fine too,
// because a version never changes.
func (s *Swapper) pull(ctx context.Context, version string) error {
	res, err := s.open(ctx, "POST", "/images/create?fromImage="+url.QueryEscape(official)+"&tag="+version, nil)
	if err == nil {
		defer res.Body.Close()
		for lines := json.NewDecoder(res.Body); ; {
			var line struct{ Error string }
			if lines.Decode(&line) != nil {
				break
			}
			if line.Error != "" {
				err = errors.New(line.Error)
			}
		}
	}
	if have := s.call(ctx, "GET", "/images/"+official+":"+version+"/json", nil, nil); have == nil {
		return nil
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "could not download", version+":", err)
	}
	return fmt.Errorf("Docker could not download %s. Is the internet of your server working?", version)
}

// repair goes on after a power cut in the middle of an update.
func (s *Swapper) repair(ctx context.Context, me container) error {
	// An update that still runs is not broken. It only needs time.
	if c, err := s.inspect(ctx, swapName); err == nil && c.State.Running {
		return s.call(ctx, "POST", "/containers/"+c.ID+"/wait", nil, nil)
	}
	list, err := s.all(ctx)
	if err != nil {
		return err
	}
	for _, c := range list {
		if strings.HasSuffix(c.name(), oldName) {
			_, err := s.swapWith(ctx, me, me.Image, c.ID, "recover")
			return err
		}
	}
	return nil
}

// Help is the work of the helper. It never ends.
func (s *Swapper) Help(ctx context.Context) error {
	me, err := s.self(ctx)
	if err != nil {
		return err
	}
	if err := s.takeOver(ctx, &me); err != nil {
		fmt.Fprintln(os.Stderr, "could not take over from the old helper:", err)
	}
	ears := &ears{stop: func() {}}
	defer func() { ears.stop() }()
	for ctx.Err() == nil {
		if err := s.helpOnce(ctx, me, ears); err != nil {
			fmt.Fprintln(os.Stderr, err)
			select {
			case <-ctx.Done():
			case <-time.After(15 * time.Second):
			}
		}
	}
	return nil
}

// takeOver removes the helpers of the versions before, and takes their name. There must be only
// one, because two of them would do the same update at the same time.
func (s *Swapper) takeOver(ctx context.Context, me *container) error {
	name := me.name()
	for strings.HasSuffix(name, nextName) {
		name = strings.TrimSuffix(name, nextName)
	}
	if name == me.name() {
		return nil
	}
	list, err := s.all(ctx)
	if err != nil {
		return err
	}
	for _, c := range list {
		if c.ID != me.ID && c.does("updater") && c.label(project) == me.label(project) {
			if err := s.call(ctx, "DELETE", "/containers/"+c.ID+"?force=1", nil, nil); err != nil {
				return err
			}
		}
	}
	if err := s.rename(ctx, me.ID, name); err != nil {
		return err
	}
	me.Name = "/" + name // the next helper gets its name from this one
	return nil
}

// ears is the part that listens to Docker, when the owner wants that.
type ears struct {
	stop  func()
	ended chan struct{}
	id    string // of the Porchlight that hears it
}

func (e *ears) open(id string) bool {
	select {
	case <-e.ended:
		return false
	default:
		return e.ended != nil && e.id == id
	}
}

func (s *Swapper) helpOnce(ctx context.Context, me container, ears *ears) error {
	if err := s.repair(ctx, me); err != nil {
		return err
	}
	id, err := s.mine(ctx, me)
	if err != nil {
		return err
	}
	say := "ready"
	if ears.open(id) {
		say = "ready docker"
	}
	answer, err := s.talk(ctx, id, say)
	if err == nil && answer == "thanks" { // an older Porchlight does not know that word
		answer, err = s.talk(ctx, id, "")
	}
	if err != nil {
		return err
	}
	switch answer {
	case "": // it is just going off
		time.Sleep(2 * time.Second)
		return nil
	case "docker on":
		ears.stop()
		stop, ended, err := s.listen(ctx, id)
		if err != nil {
			ears.ended = nil
			return err
		}
		ears.stop, ears.ended, ears.id = stop, ended, id
		return nil
	case "docker off":
		ears.stop()
		ears.ended = nil
		return nil
	}
	version, do := strings.CutPrefix(answer, "update ")
	if !do || !isVersion.MatchString(version) {
		return nil
	}
	fmt.Println("Updating Porchlight to", version)
	result := "ok " + version
	if err := s.update(ctx, me, id, version); err != nil {
		result = "failed " + version + " " + strings.Join(strings.Fields(err.Error()), " ")
	}
	fmt.Println(result)
	// Porchlight needs a moment to start.
	for range 12 {
		if id, err = s.mine(ctx, me); err == nil {
			if _, err = s.talk(ctx, id, result); err == nil {
				break
			}
		}
		time.Sleep(5 * time.Second)
	}
	if strings.HasPrefix(result, "ok") {
		// From here the new helper goes on, and removes this one.
		if err := s.renew(ctx, me, version); err != nil {
			return fmt.Errorf("could not start the new helper, so the old one stays: %w", err)
		}
		time.Sleep(time.Minute)
	}
	return nil
}

func (s *Swapper) update(ctx context.Context, me container, id, version string) error {
	// The page shows these. When it does not hear them, the update goes on all the same.
	s.talk(ctx, id, "step download")
	if err := s.pull(ctx, version); err != nil {
		return err
	}
	s.talk(ctx, id, "step copy")
	answer, err := s.swapWith(ctx, me, official+":"+version, id, id)
	if err == nil && answer != "done" {
		err = errors.New(answer)
	}
	return err
}

// renew starts the helper of the new version beside this one.
func (s *Swapper) renew(ctx context.Context, me container, version string) error {
	var old, new struct {
		ID     string `json:"Id"`
		Config object
	}
	if err := s.call(ctx, "GET", "/images/"+me.Image+"/json", nil, &old); err != nil {
		return err
	}
	if err := s.call(ctx, "GET", "/images/"+official+":"+version+"/json", nil, &new); err != nil {
		return err
	}
	name := me.name() + nextName
	s.call(ctx, "DELETE", "/containers/"+url.PathEscape(name)+"?force=1", nil, nil)
	next := &Swapper{Socket: s.Socket, Version: version}
	ref, _ := me.Config["Image"].(string)
	id, err := next.create(ctx, name, ref, me, old.Config)
	if err != nil {
		return err
	}
	return s.call(ctx, "POST", "/containers/"+id+"/start", nil, nil)
}

// mine is the Porchlight that this helper looks after.
func (s *Swapper) mine(ctx context.Context, me container) (string, error) {
	list, err := s.all(ctx)
	if err != nil {
		return "", err
	}
	list = slices.DeleteFunc(list, func(c container) bool { return !c.isPorchlight() || !c.State.Running })
	if mine := me.label(project); mine != "" {
		list = slices.DeleteFunc(list, func(c container) bool { return c.label(project) != mine })
	}
	if len(list) != 1 {
		return "", fmt.Errorf("found %d running Porchlights, and need exactly one", len(list))
	}
	return list[0].ID, nil
}

// talk asks Porchlight from inside its own container, so it works with every network and port.
func (s *Swapper) talk(ctx context.Context, id, say string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	out, code, err := s.run(ctx, id, "/porchlight", "ask", say)
	if err == nil && code != 0 {
		err = fmt.Errorf("Porchlight does not answer yet: %s", strings.TrimSpace(out))
	}
	return strings.TrimSpace(out), err
}

// Ask is the other side of talk. It runs beside Porchlight, where its key is.
func Ask(listen, key, say string) (string, error) {
	if listen[0] == ':' {
		listen = "127.0.0.1" + listen
	}
	req, err := http.NewRequest("POST", "http://"+listen+"/updater", strings.NewReader(url.Values{"say": {say}}.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := (&http.Client{Timeout: 70 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	out, err := io.ReadAll(io.LimitReader(res.Body, 1<<10))
	if err == nil && res.StatusCode != http.StatusOK {
		err = fmt.Errorf("%s", res.Status)
	}
	return string(out), err
}
