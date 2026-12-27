package app

import (
	"cmp"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/dhanmina/porchlight/backup"
	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

// A backup is everything in one file. It is locked with the password of Porchlight, so there
// is no second password that somebody could forget.

// ErrRestart means that a restored backup waits, and Porchlight has to start again.
var ErrRestart = errors.New("start again")

const (
	linkLasts  = 2 * time.Minute
	waitLasts  = 10 * time.Minute
	mostUpload = 4 << 30
	uploadTime = 30 * time.Minute
)

// backupLink is a download that is ready. It works once.
type backupLink struct {
	id, password string
	until        time.Time
}

// askBackup checks the password and gives a link. A normal download is the only way that
// works for big files on every device.
func (a *App) askBackup(wrong *guesses) handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct {
			Password string
			Anyway   bool // also with an easy password
		}
		if err := read(r, &in); err != nil {
			return nil, err
		}
		if err := a.checkPassword(wrong, r, in.Password); err != nil {
			return nil, err
		}
		if !in.Anyway && strength(in.Password) < good {
			return map[string]bool{"weak": true}, nil
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		a.link = backupLink{id: model.NewID(16), password: in.Password, until: time.Now().Add(linkLasts)}
		return map[string]string{"link": "/api/backup/" + a.link.id}, nil
	}
}

func (a *App) checkPassword(wrong *guesses, r *http.Request, password string) error {
	if !wrong.allow(r.RemoteAddr, time.Now()) {
		return errTries
	}
	a.mu.Lock()
	hash := a.secrets.Password
	a.mu.Unlock()
	free, ok := hashSlot()
	if !ok {
		return errTries
	}
	defer free()
	if !rightPassword(password, hash) {
		return bad("That is not the password.")
	}
	wrong.forget(r.RemoteAddr)
	return nil
}

func (a *App) sendBackup(w http.ResponseWriter, r *http.Request) (any, error) {
	now := time.Now()
	a.mu.Lock()
	link := a.link
	right := link.id != "" && link.id == r.PathValue("id") && now.Before(link.until)
	if right {
		a.link = backupLink{}
	}
	settings, secrets, zone := model.CopyOf(a.settings), model.CopyOf(a.secrets), a.settings.Location()
	a.mu.Unlock()
	if !right {
		return nil, problemFor{404, "This link does not work any more. Save the backup again."}
	}
	dir, err := os.MkdirTemp(a.files.Dir, backup.Unfinished)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	// These are only for this device and this server.
	secrets.Sessions, secrets.UpdateKey, secrets.Helper = nil, "", 0
	secrets.Updating, secrets.LastUpdate, secrets.UpdateNote = nil, nil, nil
	settings.SavedAt, settings.Restored = now.Unix(), nil
	files := model.Files{Dir: dir}
	history := filepath.Join(dir, "history.db")
	if err := errors.Join(files.SaveSettings(settings), files.SaveSecrets(secrets), a.store.CopyTo(history)); err != nil {
		return nil, err
	}
	http.NewResponseController(w).SetWriteDeadline(time.Time{}) // a big history takes longer
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="porchlight-`+now.In(zone).Format("2006-01-02-150405")+`.backup"`)
	paths := map[string]string{}
	for _, name := range backup.Files {
		paths[name] = filepath.Join(dir, name)
	}
	if err := backup.Write(w, link.password, backup.About{Version: Version, At: now.Unix()}, paths); err != nil {
		log.Println("could not send the backup:", err)
		panic(http.ErrAbortHandler) // so the browser knows that the file is not complete
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.change(func(s *model.Settings) error { s.SavedAt = now.Unix(); return nil }); err != nil {
		log.Println("could not remember the backup:", err)
	}
	return nil, nil
}

// waiting is a checked backup. Nothing is replaced before the owner says yes.
type waiting struct {
	id    string
	until time.Time
}

// mayRestore is for the owner, and for everybody when Porchlight is new and has no password yet.
func (a *App) mayRestore(r *http.Request) bool {
	a.mu.Lock()
	isNew := a.secrets.Password == "" && a.doorClosed() == ""
	a.mu.Unlock()
	return isNew || a.signedIn(r)
}

// restore checks a backup and says what is in it.
func (a *App) restore(wrong *guesses) handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		if !a.mayRestore(r) {
			return nil, problemFor{401, "Sign in first."}
		}
		if !wrong.allow(r.RemoteAddr, time.Now()) {
			return nil, errTries
		}
		if !a.restoring.TryLock() {
			return nil, bad("Another backup is on its way. Wait a moment.")
		}
		defer a.restoring.Unlock()
		http.NewResponseController(w).SetReadDeadline(time.Now().Add(uploadTime))
		http.NewResponseController(w).SetWriteDeadline(time.Now().Add(uploadTime))
		password, file, err := readUpload(r)
		if err != nil {
			return nil, err
		}
		dir := filepath.Join(a.files.Dir, backup.Folder)
		if err := errors.Join(os.RemoveAll(dir), os.Mkdir(dir, 0o700)); err != nil {
			return nil, err
		}
		keep := false
		defer func() {
			if !keep {
				os.RemoveAll(dir)
			}
		}()
		a.mu.Lock()
		a.waiting = waiting{}
		a.mu.Unlock()
		free, ok := hashSlot()
		if !ok {
			return nil, errTries
		}
		open, err := backup.Open(file, password)
		free()
		var about backup.About
		if err == nil {
			about, err = backup.Unpack(open, dir)
		}
		for _, known := range []error{backup.ErrOther, backup.ErrLock, backup.ErrHalf} {
			if errors.Is(err, known) {
				return nil, bad(known.Error())
			}
		}
		if err != nil {
			return nil, err
		}
		if check.IsNewer(about.Version, Version) {
			return nil, bad("This backup is from " + about.Version + ", and this is " + Version + ". Update this Porchlight first.")
		}
		what, err := a.prepare(dir, password, about.At)
		if err != nil {
			return nil, err
		}
		keep = true
		wrong.forget(r.RemoteAddr)
		one := waiting{id: model.NewID(16), until: time.Now().Add(waitLasts)}
		a.mu.Lock()
		a.waiting = one
		a.mu.Unlock()
		time.AfterFunc(waitLasts, func() { a.forgetBackup(one.id) })
		return map[string]any{"id": one.id, "at": what.At, "things": what.Things, "containers": what.Containers}, nil
	}
}

// forgetBackup removes one that nobody wanted, because it has secrets in it.
func (a *App) forgetBackup(id string) {
	a.restoring.Lock()
	defer a.restoring.Unlock()
	a.mu.Lock()
	mine := a.waiting.id == id
	if mine {
		a.waiting = waiting{}
	}
	a.mu.Unlock()
	if mine {
		os.RemoveAll(filepath.Join(a.files.Dir, backup.Folder))
	}
}

// useBackup is the yes. Porchlight starts again with what is in the backup.
func (a *App) useBackup(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		ID string
		No bool // the owner does not want it
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if !a.mayRestore(r) { // maybe somebody chose a password in the meantime
		return nil, problemFor{401, "Sign in first."}
	}
	if in.No {
		a.forgetBackup(in.ID)
		return done, nil
	}
	a.restoring.Lock()
	defer a.restoring.Unlock()
	a.mu.Lock()
	right := in.ID != "" && in.ID == a.waiting.id && time.Now().Before(a.waiting.until)
	if right {
		a.waiting = waiting{}
	}
	a.mu.Unlock()
	if !right {
		return nil, bad("That took too long. Open the backup again.")
	}
	files := model.Files{Dir: filepath.Join(a.files.Dir, backup.Folder)}
	_, secrets, _, err := files.Load()
	if err != nil {
		return nil, err
	}
	newCookie(w, r, &secrets)
	if err := cmp.Or(files.SaveSecrets(secrets), backup.Ready(a.files.Dir)); err != nil {
		return nil, err
	}
	nudge(a.restart)
	return done, nil
}

// readUpload gives the password, which comes first, and the file after it.
func readUpload(r *http.Request) (password string, file io.Reader, err error) {
	parts, err := r.MultipartReader()
	if err != nil {
		return "", nil, bad("Choose a file first.")
	}
	for {
		part, err := parts.NextPart()
		if err != nil {
			return "", nil, bad("Choose a file first.")
		}
		switch part.FormName() {
		case "password":
			text, err := io.ReadAll(io.LimitReader(part, 201))
			if err != nil || len(text) > 200 {
				return "", nil, bad(backup.ErrLock.Error())
			}
			password = string(text)
		case "file":
			return password, part, nil
		}
	}
}

// prepare checks what came out of a backup, and makes it fit this server.
func (a *App) prepare(dir, password string, at int64) (what model.Restored, err error) {
	files := model.Files{Dir: dir}
	settings, secrets, _, err := files.Load()
	if err != nil || !rightPassword(password, secrets.Password) {
		return what, bad(backup.ErrHalf.Error())
	}
	if settings.Form > model.Form {
		return what, bad("This backup is from a newer Porchlight. Update this one first.")
	}
	if err := store.Try(dir); err != nil {
		return what, bad(backup.ErrHalf.Error())
	}
	what.At = at
	for _, t := range settings.Things {
		switch t.Kind {
		case model.KindInternet:
		case model.KindContainer:
			what.Containers++
		default:
			what.Things++
		}
	}
	settings.Restored = &what
	settings.Docker.Host, settings.Docker.First, settings.Found = "", false, nil // maybe it is another server
	a.mu.Lock()
	secrets.UpdateKey, secrets.Helper = a.secrets.UpdateKey, a.secrets.Helper
	a.mu.Unlock()
	return what, cmp.Or(files.SaveSettings(settings), files.SaveSecrets(secrets))
}
