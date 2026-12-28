package app

import (
	"cmp"
	"context"
	"crypto/subtle"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

// The helper is a second container (swap/helper.go). It asks us all the time if there is
// something to do. We never get the keys to Docker: all we can say is "update" and a
// version, and the helper takes only the official image.

const (
	helperWaits = 50 * time.Second // how long one question stays open
	helperQuiet = 3 * time.Minute  // it is gone when it is silent for longer
	updateTakes = 15 * time.Minute // then something is wrong
)

// helperState tells if the helper is there: "", "on" or "gone". The caller holds the lock.
func (a *App) helperState(now time.Time) (state string, busy string) {
	s := a.secrets
	if s.Updating != nil {
		busy = s.Updating.Version
	}
	switch {
	case s.UpdateKey == "" || s.Helper == 0:
		return "", busy
	case busy == "" && now.Sub(time.Unix(s.Helper, 0)) > helperQuiet && now.Sub(started) > helperQuiet:
		return "gone", busy
	}
	return "on", busy
}

// updateStep is what the page shows during an update. The caller holds the lock. While we are
// off, the page knows by itself that the new version starts.
func (a *App) updateStep() string {
	job := a.secrets.Updating
	switch {
	case job == nil:
		return ""
	case job.Version == Version:
		return "check"
	case job.Step == "copy" && started.Unix() > job.At:
		return "back" // the new one did not work, and we are the old one again
	}
	return cmp.Or(job.Step, "download")
}

// makeUpdaterKey makes the key that only the helper can read, inside our container.
func (a *App) makeUpdaterKey() error {
	if a.secrets.UpdateKey != "" {
		return nil
	}
	a.secrets.UpdateKey = model.NewID(16)
	return a.files.SaveSecrets(a.secrets)
}

// updateNow takes the newest version, also when the page shows an older one.
func (a *App) updateNow(w http.ResponseWriter, r *http.Request) (any, error) {
	a.lookIfOld(r.Context(), pressAge)
	a.mu.Lock()
	defer a.mu.Unlock()
	state, busy := a.helperState(time.Now())
	switch {
	case busy != "":
		return done, nil
	case state != "on":
		return nil, bad("The helper does not answer. Is it still on your server?")
	case !check.IsNewer(a.update.Version, Version):
		return nil, bad("There is no newer version.")
	}
	return done, a.orderUpdate(false, time.Now())
}

// orderUpdate writes down what the helper has to do. The caller holds the lock.
func (a *App) orderUpdate(auto bool, now time.Time) error {
	if a.replacing {
		return bad("A backup is on its way. Try again in a minute.")
	}
	a.secrets.Updating = &model.Updating{Version: a.update.Version, From: Version, News: a.update.News, Auto: auto, At: now.Unix()}
	if err := a.files.SaveSecrets(a.secrets); err != nil {
		a.secrets.Updating = nil
		return err
	}
	nudge(a.order)
	return nil
}

// willUpdateItself tells if nobody has to hear about the new version, because it comes at
// night anyway. A version that failed once is not tried again. The caller holds the lock.
func (a *App) willUpdateItself(now time.Time) bool {
	state, _ := a.helperState(now)
	last := a.secrets.LastUpdate
	return a.settings.AutoUpdate && state == "on" && a.ready() && (last == nil || last.OK || last.Version != a.update.Version)
}

func (a *App) updateAtNight(now time.Time) {
	if !a.isTheNight(now) {
		return
	}
	a.lookIfOld(context.Background(), lookAge)
	if !a.isTheNight(now) { // the newest one failed before, or something broke
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.orderUpdate(true, now); err != nil {
		logs.Warn("update", "could not start the update", err)
	}
}

func (a *App) isTheNight(now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	wrong := slices.ContainsFunc(a.problems, func(p *model.Problem) bool { return p.End == 0 && p.Kind != model.IsCert && p.Kind != model.IsDomain })
	return a.secrets.Updating == nil && !a.replacing && !a.sending && !a.holds(now) && !wrong && a.willUpdateItself(now) && now.In(a.settings.Location()).Hour() == a.settings.AutoHour
}

// updaterTalks answers the helper with one line. It says how an update went, or it
// asks, and then the answer waits until there is something to do.
func (a *App) updaterTalks(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	said := strings.TrimSpace(r.PostFormValue("say"))
	now := time.Now()
	a.mu.Lock()
	if a.secrets.UpdateKey == "" || subtle.ConstantTimeCompare([]byte(key), []byte(a.secrets.UpdateKey)) != 1 {
		a.mu.Unlock()
		http.Error(w, "unknown key", http.StatusUnauthorized)
		return
	}
	known := a.secrets.Helper
	a.secrets.Helper = now.Unix()
	var tell func()
	word, rest, _ := strings.Cut(said, " ")
	switch word {
	case "step":
		if job := a.secrets.Updating; job != nil && (rest == "download" || rest == "copy") {
			job.Step = rest
		}
	case "ok", "failed":
		version, why, _ := strings.Cut(rest, " ")
		tell = a.endUpdate(version, word == "ok", why, now)
	case "docker":
		a.takeNews(rest, now)
	case "", "ready":
		a.hears = word == "ready"
		// It asks for work, but we are the new version: a power cut came before it could say so.
		if job := a.secrets.Updating; job != nil && job.Version == Version {
			tell = a.endUpdate(Version, true, "", now)
			known = 0
		}
	}
	asks := word == "" || word == "ready"
	// Once an hour is enough for the disk, when nothing else changed.
	if !asks && word != "docker" || now.Unix()/3600 != known/3600 {
		if err := a.files.SaveSecrets(a.secrets); err != nil {
			logs.Error("update", "could not save what the helper said", err)
		}
	}
	a.mu.Unlock()
	if tell != nil {
		go tell()
	}
	if !asks {
		io.WriteString(w, "thanks\n")
		return
	}
	end := time.After(helperWaits)
	for {
		a.mu.Lock()
		job, order := a.secrets.Updating, ""
		if word == "ready" {
			order = a.dockerOrder(rest == "docker", time.Now())
		}
		a.mu.Unlock()
		if job != nil && job.From == Version {
			fmt.Fprintf(w, "update %s\n", job.Version)
			return
		}
		if order != "" {
			io.WriteString(w, order+"\n")
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-a.closing:
			return
		case <-a.order:
		case <-end:
			io.WriteString(w, "wait\n")
			return
		}
	}
}

// endUpdate remembers how it went, and gives the message for it. The caller holds the lock.
func (a *App) endUpdate(version string, good bool, why string, now time.Time) func() {
	job := a.secrets.Updating
	if job == nil || job.Version != version {
		return nil
	}
	// What runs now counts, whatever the helper thinks.
	switch {
	case Version == version:
		good, why = true, ""
	case good:
		good, why = false, "Porchlight is still "+Version+"."
	}
	if len(why) > 300 {
		why = why[:300]
	}
	a.secrets.Updating = nil
	if good {
		job.News = changesSince(job.From, job.News)
	}
	a.secrets.LastUpdate = &model.UpdateResult{Version: version, From: job.From, OK: good, Why: why, At: now.Unix(), Auto: job.Auto, News: job.News}
	m := model.Message{Title: "Porchlight updated itself to " + version, Lines: newsLines(job.News)}
	if !good {
		// We just started again, and do not know yet that there is a new version.
		if a.update.Version == "" {
			a.update.Release = check.Release{Version: version, News: job.News}
		}
		m = model.Message{Title: "The update to " + version + " did not work", Lines: []string{Version + " is running again, and nothing was lost.", why}}
	} else if !job.Auto || a.secrets.UpdateNote != nil {
		return nil // the owner pressed the button and sees it, or the first message changes
	}
	return func() { a.tellAll(context.Background(), m, nil) }
}

// updateNotice is what the settings icon says: "ready", "updated", "failed" or nothing. The
// caller holds the lock.
func (a *App) updateNotice(now time.Time) string {
	last := a.secrets.LastUpdate
	switch {
	case a.secrets.Updating != nil:
		return ""
	case last != nil && !last.OK && last.Version == a.update.Version:
		if last.Seen || !a.ready() {
			return ""
		}
		return "failed"
	case a.ready() && !a.willUpdateItself(now):
		return "ready"
	case last != nil && last.OK && last.Auto && !last.Seen && last.Version == Version && now.Sub(time.Unix(last.At, 0)) < 24*time.Hour:
		return "updated"
	}
	return ""
}

func (a *App) updateSeen(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if last := a.secrets.LastUpdate; last != nil && !last.Seen {
		last.Seen = true
		return done, a.files.SaveSecrets(a.secrets)
	}
	return done, nil
}

// lostUpdate ends an update that nobody talks about any more.
func (a *App) lostUpdate(ctx context.Context, now time.Time) {
	a.mu.Lock()
	job := a.secrets.Updating
	if job == nil || now.Sub(time.Unix(job.At, 0)) < updateTakes {
		a.mu.Unlock()
		return
	}
	tell := a.endUpdate(job.Version, Version == job.Version, "The helper on your server did not say why.", now)
	if err := a.files.SaveSecrets(a.secrets); err != nil {
		logs.Error("update", "could not save how the update went", err)
	}
	a.mu.Unlock()
	if tell != nil {
		tell()
	}
}
