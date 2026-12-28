package app

import (
	"cmp"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/dhanmina/porchlight/logs"
)

// Another device can watch Porchlight with watch.sh. It asks /healthz every minute
// and says its name, so the page can tell who watches and when it last did.

const (
	maxWatchers  = 8
	watcherQuiet = 3 * time.Minute // it stopped when it is silent for longer
)

var (
	watcherName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	started     = time.Now()
)

type WatcherView struct {
	Name    string `json:"name"`
	Last    int64  `json:"last"`
	Stopped bool   `json:"stopped"`
}

// noteWatcher remembers who asked. Only the script knows the number of the chat, or
// the key from its command, so other apps that open this address are not counted.
func (a *App) noteWatcher(r *http.Request, now time.Time) error {
	q := r.URL.Query()
	name := q.Get("watch")
	if !watcherName.MatchString(name) {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	chat, key := a.settings.Telegram.Chat, a.secrets.WatchKey
	byChat := chat != 0 && q.Get("chat") == strconv.FormatInt(chat, 10)
	if !byChat && (key == "" || q.Get("key") != key) {
		return nil
	}
	last, known := a.secrets.Watchers[name]
	if q.Has("gone") {
		if !known {
			return nil
		}
		delete(a.secrets.Watchers, name)
		return a.files.SaveSecrets(a.secrets)
	}
	if !known && len(a.secrets.Watchers) >= maxWatchers {
		return nil
	}
	if a.secrets.Watchers == nil {
		a.secrets.Watchers = map[string]int64{}
	}
	a.secrets.Watchers[name] = now.Unix()
	if err := a.movedHere("", name); err != nil {
		return err
	}
	// Once an hour is enough for the disk. A normal stop writes the last one.
	if known && now.Unix()/3600 == last/3600 {
		return nil
	}
	return a.files.SaveSecrets(a.secrets)
}

func (a *App) forgetWatcher(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	name := r.PathValue("name")
	delete(a.secrets.Watchers, name)
	if err := a.movedHere("", name); err != nil {
		return nil, err
	}
	return done, a.files.SaveSecrets(a.secrets)
}

// watchers lists them by name. After a start, they get some time to come back.
// The caller holds the lock.
func (a *App) watchers(now time.Time) []WatcherView {
	list := []WatcherView{}
	for name, last := range a.secrets.Watchers {
		silent := now.Sub(time.Unix(last, 0)) > watcherQuiet
		list = append(list, WatcherView{name, last, silent && now.Sub(started) > watcherQuiet})
	}
	slices.SortFunc(list, func(x, y WatcherView) int { return cmp.Compare(x.Name, y.Name) })
	return list
}

// stopped tells if the checks do not go on. The caller holds the lock.
func (a *App) stopped(now time.Time) bool {
	often := time.Duration(a.settings.Often) * time.Second
	return !a.checked.IsZero() && now.Sub(a.checked) > often+2*time.Minute
}

// healthy is for Docker and for other devices: does Porchlight still check?
func (a *App) healthy(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	stopped := a.stopped(time.Now())
	a.mu.Unlock()
	if stopped {
		http.Error(w, "the checks stopped", 503)
		return
	}
	if err := a.noteWatcher(r, time.Now()); err != nil {
		logs.Error("page", "could not save who watches", err)
	}
	io.WriteString(w, "ok\n")
}
