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
		"helper": helper, "helperName": a.secrets.HelperName, "busy": busy, "step": a.updateStep(), "since": a.updateSince(), "notice": a.updateNotice(time.Now()), "last": a.secrets.LastUpdate,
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
	m.Lines = append(m.Lines, "To update, open Porchlight and press \"Update ready\".")
	sent := a.tellAll(ctx, m)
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
	m := model.Message{Title: "Porchlight is updated to " + Version, Lines: append([]string{"It was " + note.From + "."}, newsLines(note.News)...)}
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
