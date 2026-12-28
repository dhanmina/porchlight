package app

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/backup"
	"github.com/dhanmina/porchlight/model"
)

// packBackup copies everything that belongs into a backup to a new folder. It gives where each
// file is, and forget removes the folder.
func (a *App) packBackup(now time.Time, less int) (paths map[string]string, forget func(), err error) {
	dir, err := os.MkdirTemp(a.files.Dir, backup.Unfinished)
	if err != nil {
		return nil, func() {}, err
	}
	a.mu.Lock()
	settings, secrets := model.CopyOf(a.settings), model.CopyOf(a.secrets)
	settings.Move = a.whatMoves(now)
	a.mu.Unlock()
	// These are only for this device and this server.
	settings.HadCode = settings.HadCode || secrets.Second != nil
	secrets.Sessions, secrets.Devices, secrets.Known, secrets.Second = nil, nil, nil, nil
	secrets.UpdateKey, secrets.Helper = "", 0
	secrets.Updating, secrets.LastUpdate, secrets.UpdateNote = nil, nil, nil
	secrets.BackupKey = nil // only the password opens a backup, so it has no key in it
	settings.SavedAt, settings.Restored, settings.HoldUntil, settings.Trying = now.Unix(), nil, 0, false
	files := model.Files{Dir: dir}
	paths = map[string]string{}
	for _, name := range backup.Files {
		paths[name] = filepath.Join(dir, name)
	}
	err = errors.Join(files.SaveSettings(settings), files.SaveSecrets(secrets), a.store.CopyTo(paths["history.db"], less))
	return paths, func() { os.RemoveAll(dir) }, err
}

// whatMoves lists who sends something to this Porchlight right now. After a move, the new one
// waits for all of them. The caller holds the lock.
func (a *App) whatMoves(now time.Time) *model.Move {
	m := &model.Move{From: now.Unix()}
	for _, t := range a.settings.Things {
		if r := a.reports[t.ID]; !r.Waiting && now.Sub(r.At) < time.Hour {
			m.Scripts = append(m.Scripts, t.ID)
		}
	}
	for _, w := range a.watchers(now) {
		if now.Sub(time.Unix(w.Last, 0)) < time.Hour {
			m.Watchers = append(m.Watchers, w.Name)
		}
	}
	return m
}

var notInName = regexp.MustCompile(`[^a-z0-9]+`)

// backupName is the name of the file. With two Porchlights, the server in it keeps them apart.
func backupName(server string, at time.Time) string {
	server = strings.Trim(notInName.ReplaceAllString(strings.ToLower(server), "-"), "-")
	if len(server) > 30 {
		server = strings.TrimRight(server[:30], "-")
	}
	if server != "" && server != "porchlight" {
		server += "-"
	} else {
		server = ""
	}
	return "porchlight-" + server + at.Format("2006-01-02-150405") + ".porch"
}

// serverName is what the owner calls the server that Porchlight runs on, or nothing. The caller
// holds the lock.
func (a *App) serverName() string {
	for _, t := range a.settings.Things {
		if t.Kind == model.KindHere {
			return t.Name
		}
	}
	return ""
}
