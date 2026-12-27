package app

import (
	"context"
	"log"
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
	Checked int64  // when it last worked
	Error   string // why the last look did not work
	tried   time.Time
}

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
	off := a.settings.NoUpdates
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
	a.update = Update{Release: found, Checked: time.Now().Unix()}
	nudge(a.tell)
	return nil
}

// ready tells if there is a version that the owner should know about. The caller holds the lock.
func (a *App) ready() bool {
	return !a.settings.NoUpdates && check.IsNewer(a.update.Version, Version) && a.settings.Skip != a.update.Version
}

func (a *App) updateView() map[string]any {
	helper, busy := a.helperState(time.Now())
	return map[string]any{
		"helper": helper, "helperName": a.secrets.HelperName, "busy": busy, "notice": a.updateNotice(time.Now()), "last": a.secrets.LastUpdate,
		"ready": a.ready(), "version": a.update.Version, "news": a.update.News, "checked": a.update.Checked, "error": a.update.Error,
		"can": check.IsNewer(Version, "v0"),
	}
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

// tellUpdate sends one quiet message for each new version, never a second one.
func (a *App) tellUpdate(ctx context.Context) {
	a.mu.Lock()
	version, news := a.update.Version, a.update.News
	tell := a.ready() && a.settings.ToldUpdate != version && len(a.connected()) > 0 && a.settings.Paused[""] < time.Now().Unix() &&
		!a.willUpdateItself(time.Now()) &&
		time.Since(a.update.tried) > time.Hour
	if tell {
		a.update.tried = time.Now()
	}
	a.mu.Unlock()
	if !tell {
		return
	}
	m := model.Message{Title: "Porchlight " + version + " is ready", Lines: append([]string{"You have " + Version + "."}, newsLines(news)...)}
	m.Lines = append(m.Lines, "To update, open Settings, then Updates.")
	if !a.tellAll(ctx, m) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.change(func(s *model.Settings) error { s.ToldUpdate = version; return nil }); err != nil {
		log.Println("Could not save that the message about the update went out:", err)
		a.settings.ToldUpdate = version
	}
}
