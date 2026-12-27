package app

import (
	"context"
	"log"
	"maps"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

// Update is what we know about new versions.
type Update struct {
	check.Release
	Checked int64     // when it last worked
	Error   string    // why the last look did not work
	tried   time.Time // to send the message about it
	asked   time.Time // GitHub, also when it did not answer
}

const (
	lookAge  = time.Minute      // what the page shows is never older when somebody opens it
	pressAge = 10 * time.Second // the page looked a moment ago
	lookTime = 5 * time.Second  // then what we know already is good enough
)

// updates looks for a new version once a day, but not in the first minute.
// The extra time is different everywhere, so not every Porchlight asks at once.
func (a *App) updates(ctx context.Context) {
	wait := time.Minute + rand.N(time.Minute)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = 23*time.Hour + rand.N(2*time.Hour)
		if err := a.lookForUpdate(ctx); err != nil {
			wait = time.Hour + rand.N(time.Hour)
		}
	}
}

func (a *App) lookForUpdate(ctx context.Context) error {
	a.mu.Lock()
	off := a.settings.NoUpdates || a.secrets.Updating != nil || a.replacing
	if !off {
		a.update.asked = time.Now()
	}
	a.mu.Unlock()
	if off || !check.IsNewer(Version, "v0") { // a build by hand has no version to compare
		return nil
	}
	found, err := check.Newest(ctx, Version)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		if a.update.Error != err.Error() {
			log.Println("Could not look for a new version:", err)
		}
		a.update.Error = err.Error()
		return err
	}
	if found.Version != a.update.Version {
		a.update.tried = time.Time{} // nobody heard about this one
	}
	a.update.Release, a.update.Checked, a.update.Error = found, time.Now().Unix(), ""
	nudge(a.tell)
	return nil
}

// lookIfOld looks again when the last look is older than this. Two devices that ask at the same
// time wait for one look. What we know already stays when GitHub does not answer.
func (a *App) lookIfOld(ctx context.Context, age time.Duration) {
	a.looking.Lock()
	defer a.looking.Unlock()
	a.mu.Lock()
	fresh := time.Since(a.update.asked) < age
	a.mu.Unlock()
	if fresh {
		return
	}
	ctx, stop := context.WithTimeout(ctx, lookTime)
	defer stop()
	a.lookForUpdate(ctx)
}

// lookAgain is for a page that somebody opens, so it always offers the newest version.
func (a *App) lookAgain(w http.ResponseWriter, r *http.Request) (any, error) {
	a.lookIfOld(r.Context(), lookAge)
	return done, nil
}

// ready tells if there is a version that the owner should know about. The caller holds the lock.
func (a *App) ready() bool {
	return !a.settings.NoUpdates && check.IsNewer(a.update.Version, Version) && a.settings.Skip != a.update.Version
}

func (a *App) updateView() map[string]any {
	helper, busy := a.helperState(time.Now())
	return map[string]any{
		"helper": helper, "busy": busy, "step": a.updateStep(), "since": a.updateSince(), "notice": a.updateNotice(time.Now()), "last": a.secrets.LastUpdate,
		"ready": a.ready(), "version": a.update.Version, "news": a.update.News, "checked": a.update.Checked, "error": a.update.Error,
		"can": check.IsNewer(Version, "v0"),
	}
}

func (a *App) updateSince() int64 {
	if job := a.secrets.Updating; job != nil {
		return job.At
	}
	return 0
}

func (a *App) lookNow(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.lookForUpdate(r.Context()); err != nil {
		return nil, bad(err.Error())
	}
	return done, nil
}

// newsLines is for a message: only the titles, the page has the rest.
func newsLines(news []string) []string {
	if len(news) == 0 {
		return nil
	}
	lines := []string{"New:"}
	for _, line := range news {
		title, _, _ := strings.Cut(line, ": ")
		lines = append(lines, "• "+title)
	}
	return lines
}

// tellUpdate sends one quiet message about an update. When another version comes before the
// owner updated, the same message changes. An email cannot change, so the first one stays.
func (a *App) tellUpdate(ctx context.Context) {
	a.mu.Lock()
	version, news := a.update.Version, a.update.News
	tell := a.ready() && a.settings.ToldUpdate != version && len(a.connected()) > 0 && a.settings.Paused[""] < time.Now().Unix() &&
		!a.willUpdateItself(time.Now()) &&
		time.Since(a.update.tried) > time.Hour
	if tell {
		a.update.tried = time.Now()
	}
	old := map[string]string{}
	if note := a.secrets.UpdateNote; note != nil && check.IsNewer(note.Version, Version) {
		old = maps.Clone(note.Sent)
	}
	a.mu.Unlock()
	if !tell {
		return
	}
	m := model.Message{Title: "Porchlight " + version + " is ready", Lines: append([]string{"You have " + Version + "."}, newsLines(news)...)}
	m.Lines = append(m.Lines, "To update, open Porchlight and press \"Update ready\".")
	sent := a.tellAll(ctx, m, old)
	if len(sent) == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.secrets.UpdateNote = &model.UpdateNote{Version: version, From: Version, News: news, At: time.Now().Unix(), Sent: sent}
	if err := a.files.SaveSecrets(a.secrets); err != nil {
		log.Println("Could not save where the message about the update is:", err)
	}
	if err := a.change(func(s *model.Settings) error { s.ToldUpdate = version; return nil }); err != nil {
		log.Println("Could not save that the message about the update went out:", err)
		a.settings.ToldUpdate = version
	}
}

// finishNote changes "is ready" into "is updated", without a sound and without a new message.
// It does not matter how the new version came.
func (a *App) finishNote(ctx context.Context, now time.Time) {
	a.mu.Lock()
	note := a.secrets.UpdateNote
	if note == nil || a.secrets.Updating != nil || check.IsNewer(note.Version, Version) {
		a.mu.Unlock()
		return
	}
	senders := map[string]sendFunc{}
	for name := range note.Sent {
		if name != model.Email && a.hasWay(name) { // an email cannot change
			senders[name] = a.sender(name)
		}
	}
	a.mu.Unlock()
	m := model.Message{Title: "Porchlight is updated to " + Version, Lines: newsLines(note.News)}
	left := map[string]string{}
	for name, send := range senders {
		if _, err := send(ctx, m, note.Sent[name], "porchlight-update", true); err != nil {
			left[name] = note.Sent[name]
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	// Without internet it tries again, but not for ever.
	if note.Sent = left; len(left) == 0 || now.Unix()-note.At > 30*24*3600 {
		a.secrets.UpdateNote = nil
	}
	if err := a.files.SaveSecrets(a.secrets); err != nil {
		log.Println("Could not save that the message about the update changed:", err)
	}
}
