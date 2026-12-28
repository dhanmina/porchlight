package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/dhanmina/porchlight/backup"
	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

// Backups that go out by themselves, every week or month. The password is never kept, only a key
// that comes from it. So the owner types it once, and again after it changed in the Terminal.

const (
	tryAgain  = time.Hour      // the internet is down, or something else that ends by itself
	askAgain  = 24 * time.Hour // the owner has to do something first
	failsLong = 72 * time.Hour // then the Overview says it too
	oldBackup = 30 * 24 * time.Hour
)

// fileWays can keep a file, the one that takes the biggest first. A file on ntfy is gone after
// some hours.
var fileWays = []string{model.Telegram, model.Email, model.Discord}

var errNoSpace = errors.New("The disk of Porchlight has no space for a backup.")

// sendBackups is awake once a minute, and as soon as the owner changes something.
func (a *App) sendBackups(ctx context.Context) {
	for {
		a.backupRound(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-a.backupNow:
		case <-time.After(time.Minute):
		}
	}
}

// ownMinute is different for each Porchlight, and stays the same. The caller holds the lock.
func (a *App) ownMinute() int { return int(a.settings.Installed() % 20) }

// backupStops says why no backup can go out: "", "password", "weak", "where", "trying" or
// "wait". The caller holds the lock.
func (a *App) backupStops(now time.Time) string {
	auto := a.settings.AutoBackup
	switch {
	case a.settings.Trying:
		return "trying"
	case len(auto.To) == 0:
		return "where"
	case auto.Weak:
		return "weak"
	case a.secrets.BackupKey == nil:
		return "password"
	case a.holds(now), a.replacing, a.secrets.Updating != nil:
		return "wait"
	}
	return ""
}

// backupRound sends to every way that waits for one. When a file is too big for one of them,
// only that one gets a smaller file.
func (a *App) backupRound(ctx context.Context, now time.Time) {
	a.mu.Lock()
	auto := a.settings.AutoBackup
	var left []string
	if auto != nil && a.backupStops(now) == "" {
		left = auto.Due(a.ownMinute(), now.In(a.settings.Location()))
	}
	if len(left) == 0 {
		a.mu.Unlock()
		return
	}
	a.sending = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.sending = false
		a.mu.Unlock()
	}()
	for less := store.Whole; len(left) > 0; less++ {
		left = a.sendTo(ctx, left, less, now)
		if ctx.Err() != nil {
			return
		}
	}
}

// readyBackup is one file that can go out.
type readyBackup struct {
	path string
	size int64
	key  *backup.Key
	less int
}

// sendTo makes one file and sends it to some ways. It gives those that need a smaller one.
func (a *App) sendTo(ctx context.Context, ways []string, less int, now time.Time) (tooBig []string) {
	file, forget, err := a.lockedBackup(now, less)
	defer forget()
	if err != nil {
		if !errors.Is(err, errNoSpace) {
			log.Println("could not make the backup:", err)
			err = errors.New("Porchlight could not make the backup. The log has more about it.")
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, way := range ways {
			a.noteBackup(way, file, now, err)
		}
		return nil
	}
	var group sync.WaitGroup
	for _, way := range ways {
		a.mu.Lock()
		send, about := a.fileSender(way), a.backupWords(way, less)
		a.mu.Unlock()
		group.Go(func() {
			most, err := send(ctx, about, file.path)
			a.mu.Lock()
			defer a.mu.Unlock()
			a.noteRoom(way, most, file)
			var big *check.TooBig
			switch {
			case ctx.Err() != nil: // Porchlight stops, so the next start sends it
			case errors.As(err, &big) && less < store.NoGraphs:
				tooBig = append(tooBig, way)
			default:
				a.noteBackup(way, file, now, err)
			}
		})
	}
	group.Wait()
	return tooBig
}

// lockedBackup makes one file, and reads it again from the start to the end.
func (a *App) lockedBackup(now time.Time, less int) (file readyBackup, forget func(), err error) {
	defer func() {
		if store.IsFull(err) {
			err = errNoSpace
		}
	}()
	if !a.roomForBackup() {
		return file, func() {}, errNoSpace
	}
	paths, forget, err := a.packBackup(now, less)
	if err != nil {
		return file, forget, err
	}
	a.mu.Lock()
	auto, name := a.settings.AutoBackup, a.serverName()
	file.key, file.less = a.secrets.BackupKey, less
	file.path = filepath.Join(filepath.Dir(paths[backup.Files[0]]), backupName(name, now.In(a.settings.Location())))
	a.mu.Unlock()
	if auto == nil || file.key == nil {
		return file, forget, errors.New("it was turned off")
	}
	if err := store.IsWhole(paths["history.db"]); err != nil {
		return file, forget, err
	}
	err = lockFile(file.path, *file.key, backup.About{Version: Version, At: now.Unix()}, paths)
	// Sending can take long, and the copies are not locked.
	for _, copied := range paths {
		os.Remove(copied)
	}
	if info, err := os.Stat(file.path); err == nil {
		file.size = info.Size()
	}
	return file, forget, err
}

// roomForBackup looks for space for a second history, and for the file.
func (a *App) roomForBackup() bool {
	free, ok := freeSpace(a.files.Dir)
	return !ok || free >= 2*a.store.Size()+lowSpace/2
}

// counter only counts.
type counter int64

func (c *counter) Write(p []byte) (int, error) {
	*c += counter(len(p))
	return len(p), nil
}

// backupSize says how big a file with everything is, before the first one goes out. A guess
// can be wrong by half, so it makes one and throws it away.
func (a *App) backupSize(w http.ResponseWriter, r *http.Request) (any, error) {
	a.counting.Lock()
	defer a.counting.Unlock()
	a.mu.Lock()
	size := a.whole
	if auto := a.settings.AutoBackup; auto != nil && auto.Whole > 0 {
		size = auto.Whole
	}
	a.mu.Unlock()
	if size > 0 {
		return map[string]int64{"size": size}, nil
	}
	if !a.roomForBackup() {
		return nil, bad(errNoSpace.Error())
	}
	paths, forget, err := a.packBackup(time.Now(), store.Whole)
	defer forget()
	if err != nil {
		return nil, err
	}
	key := backup.Key{Salt: make([]byte, 16), Raw: make([]byte, 32)} // nobody gets this file
	var count counter
	lock, err := backup.LockWith(&count, key)
	if err == nil {
		err = backup.Write(lock, backup.About{Version: Version, At: time.Now().Unix()}, paths)
	}
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.whole = int64(count)
	return map[string]int64{"size": a.whole}, nil
}

func lockFile(path string, key backup.Key, about backup.About, paths map[string]string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	lock, err := backup.LockWith(file, key)
	if err != nil {
		return err
	}
	if err := backup.Write(lock, about, paths); err != nil {
		return err
	}
	if _, err := file.Seek(0, 0); err != nil {
		return err
	}
	open, err := backup.OpenWith(file, key)
	if err != nil {
		return err
	}
	return backup.Verify(open, paths)
}

// backupWords is the message with the file. It explains only what is new since the last one.
// The caller holds the lock.
func (a *App) backupWords(way string, less int) model.Message {
	m := model.Message{Title: "Weekly backup"}
	auto := a.settings.AutoBackup
	if auto == nil {
		return m
	}
	if auto.Every == model.EveryMonth {
		m.Title = "Monthly backup"
	}
	if name := a.serverName(); name != "" {
		m.Title += " of " + name
	}
	m.Title += []string{"", ", with simpler graphs", ", without the graphs"}[less]
	var last model.SentBackup
	if sent := auto.Sent[way]; sent != nil {
		last = *sent
	}
	if less > last.Less {
		m.Lines = append(m.Lines, "The whole file is too big for "+wayNames[way]+". To get all of it, press \"Save a backup\" in Porchlight's settings.")
	}
	switch {
	case last.At == 0:
		m.Lines = append(m.Lines, "To use it, press \"Open a backup\" in Porchlight's settings. You need today's password.")
	case last.Word:
		m.Lines = append(m.Lines, "It opens with your new password.")
	}
	return m
}

var wayNames = map[string]string{model.Telegram: "Telegram", model.Email: "your email", model.Discord: "Discord"}

// noteRoom remembers how much fits into one way. The caller holds the lock.
func (a *App) noteRoom(way string, most int64, file readyBackup) {
	auto := a.settings.AutoBackup
	if auto == nil || !slices.Contains(auto.To, way) {
		return
	}
	err := a.change(func(s *model.Settings) error {
		b, sent := s.AutoBackup, s.AutoBackup.Of(way)
		if file.less == store.Whole {
			b.Whole = file.size
		}
		if most > 0 {
			sent.Most = most
		}
		if b.Whole < sent.Most*8/10 {
			sent.Told = false // it fits again, so say it again when it does not
		}
		return nil
	})
	if err != nil {
		log.Println("could not remember the size:", err)
	}
}

// noteBackup remembers how it went with one way. The caller holds the lock.
func (a *App) noteBackup(way string, file readyBackup, now time.Time, err error) {
	if a.settings.AutoBackup == nil || !slices.Contains(a.settings.AutoBackup.To, way) {
		return // turned off in the meantime
	}
	if err != nil {
		log.Println("No backup for "+way+":", err)
	}
	saved := a.change(func(s *model.Settings) error {
		sent := s.AutoBackup.Of(way)
		if err == nil {
			// With a new password in the meantime, one more has to go out.
			again := file.key != a.secrets.BackupKey
			*sent = model.SentBackup{At: now.Unix(), Size: file.size, Less: file.less, Most: sent.Most, Told: sent.Told, Now: again, Word: again}
			s.SavedAt = max(s.SavedAt, now.Unix())
			return nil
		}
		wait := tryAgain
		var refused *check.Refused
		var big *check.TooBig
		sent.Refuse = errors.As(err, &refused) && refused.After == 0 || errors.As(err, &big)
		if sent.Refuse {
			wait = askAgain
		} else if refused != nil {
			wait = max(wait, time.Duration(refused.After)*time.Second)
		}
		if sent.Since == 0 {
			sent.Since = now.Unix()
		}
		sent.Error, sent.Retry = err.Error(), now.Add(wait).Unix()
		return nil
	})
	if saved != nil {
		log.Println("could not remember the backup:", saved)
	}
}

// fileFunc also gives the biggest file that fits there, or 0 when nobody knows.
type fileFunc func(ctx context.Context, m model.Message, path string) (most int64, err error)

// fileSender gives the function that sends a file. The caller holds the lock.
func (a *App) fileSender(way string) fileFunc {
	s, chat := a.secrets, a.settings.Telegram.Chat
	return func(ctx context.Context, m model.Message, path string) (int64, error) {
		switch way {
		case model.Telegram:
			return check.TelegramFile, check.SendTelegramFile(ctx, s.Telegram, chat, m, path)
		case model.Discord:
			return check.DiscordFile, check.SendDiscordFile(ctx, s.Discord, m, path)
		case model.Email:
			return check.SendEmailFile(ctx, s.Email, m, path)
		}
		return 0, fmt.Errorf("%s cannot keep a file", way)
	}
}

// keepKey makes the key for a password that somebody just typed. A weak one is not enough: the
// file lies in a chat for years, so there is a lot of time to guess.
func keepKey(settings *model.Settings, secrets *model.Secrets, password string) error {
	secrets.BackupKey = nil
	if settings.AutoBackup == nil {
		return nil
	}
	settings.AutoBackup.Weak = strength(password) < good
	if settings.AutoBackup.Weak {
		return nil
	}
	key, err := backup.MakeKey(password)
	if err == nil {
		secrets.BackupKey = &key
	}
	return err
}

// typedPassword is for a password that is right. If backups wait for it, they go on. A new one
// also sends a fresh file, so the newest file always opens with the password of now.
func (a *App) typedPassword(password string, isNew bool) {
	a.mu.Lock()
	auto := a.settings.AutoBackup
	needs := auto != nil && (isNew || a.secrets.BackupKey == nil) && !(auto.Weak && strength(password) < good)
	hash := a.secrets.Password
	a.mu.Unlock()
	if !needs {
		return
	}
	settings, secrets := model.Settings{AutoBackup: &model.AutoBackup{}}, model.Secrets{}
	err := keepKey(&settings, &secrets, password) // this takes a moment, so without the lock
	a.mu.Lock()
	defer a.mu.Unlock()
	if err == nil && a.settings.AutoBackup != nil && a.secrets.Password == hash {
		a.secrets.BackupKey = secrets.BackupKey
		err = errors.Join(a.files.SaveSecrets(a.secrets), a.change(func(s *model.Settings) error {
			if s.AutoBackup.Weak = settings.AutoBackup.Weak; !s.AutoBackup.Weak {
				s.AutoBackup.Again()
				for _, sent := range s.AutoBackup.Sent {
					sent.Word = sent.Word || isNew
				}
			}
			return nil
		}))
	}
	if err != nil {
		log.Println("could not get the backups ready:", err)
	}
	nudge(a.backupNow)
}

// setAutoBackup turns it on or changes it. Only turning it on needs the password.
func (a *App) setAutoBackup(wrong *guesses) handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct {
			Password, Every string
			To              []string
			Anyway          bool
			Day, Hour       int
		}
		if err := read(r, &in); err != nil {
			return nil, err
		}
		in.To = slices.DeleteFunc(slices.Clone(fileWays), func(way string) bool { return !slices.Contains(in.To, way) })
		if len(in.To) == 0 {
			return nil, bad("Choose where to send it.")
		}
		if in.Every != model.EveryWeek && in.Every != model.EveryMonth {
			return nil, bad("Choose every week or every month.")
		}
		a.mu.Lock()
		hash, needs := a.secrets.Password, a.settings.AutoBackup == nil || a.secrets.BackupKey == nil
		a.mu.Unlock()
		var key *backup.Key
		if needs {
			if err := a.checkPassword(wrong, r, in.Password); err != nil {
				return nil, err
			}
			switch s := strength(in.Password); {
			case s < good:
				return map[string]bool{"weak": true}, nil
			case s < strong && !in.Anyway: // the owner decides
				return map[string]bool{"good": true}, nil
			}
			made, err := backup.MakeKey(in.Password)
			if err != nil {
				return nil, err
			}
			key = &made
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if slices.ContainsFunc(in.To, func(way string) bool { return !a.hasWay(way) }) {
			return nil, bad("Connect it first, in Messages.")
		}
		if a.secrets.Password != hash || key == nil && a.secrets.BackupKey == nil {
			return nil, bad("Something changed in the meantime. Try again.")
		}
		if key != nil {
			a.secrets.BackupKey = key
			if err := a.files.SaveSecrets(a.secrets); err != nil {
				return nil, err
			}
		}
		defer nudge(a.backupNow)
		return done, a.change(func(s *model.Settings) error {
			if s.AutoBackup == nil {
				s.AutoBackup = &model.AutoBackup{}
			}
			b := s.AutoBackup
			b.To, b.Every, b.Day, b.Hour, b.Weak = in.To, in.Every, in.Day, in.Hour, false
			for way := range b.Sent {
				if !slices.Contains(b.To, way) {
					delete(b.Sent, way)
				}
			}
			if key != nil {
				b.Again() // so the owner sees that it works
			}
			return nil
		})
	}
}

func (a *App) stopAutoBackup(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.secrets.BackupKey = nil
	if err := a.files.SaveSecrets(a.secrets); err != nil {
		return nil, err
	}
	return done, a.change(func(s *model.Settings) error { s.AutoBackup = nil; return nil })
}

// sendBackupNow does not wait for the next night.
func (a *App) sendBackupNow(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settings.AutoBackup == nil {
		return nil, errGone
	}
	if why := a.backupStops(time.Now()); why == "wait" {
		return nil, bad("Porchlight is busy with something else. Try again in a moment.")
	} else if why != "" {
		return nil, bad("It cannot send right now.")
	}
	defer nudge(a.backupNow)
	return done, a.change(func(s *model.Settings) error { s.AutoBackup.Again(); return nil })
}

// changedWay is for a way that the owner just connected again or removed. The caller holds the lock.
func changedWay(s *model.Settings, way string, connected bool) {
	b := s.AutoBackup
	if b == nil {
		return
	}
	if !connected {
		b.To = slices.DeleteFunc(b.To, func(x string) bool { return x == way })
		delete(b.Sent, way)
	} else if sent := b.Sent[way]; sent != nil {
		sent.Retry, sent.Most, sent.Told = 0, 0, false // maybe it is another server
	}
}

// knowsSize is for "Okay" under the line that a file gets too big.
func (a *App) knowsSize(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return done, a.change(func(s *model.Settings) error {
		if s.AutoBackup == nil {
			return nil
		}
		for _, way := range s.AutoBackup.Tight() {
			s.AutoBackup.Of(way).Told = true
		}
		return nil
	})
}

// AutoBackupView is what the page needs beside the settings.
type AutoBackupView struct {
	Ways    []string `json:"ways"`           // connected ones that can keep a file
	Size    int64    `json:"size,omitempty"` // of a file with everything, when we know it
	Most    any      `json:"most"`           // the biggest file for each way
	Tight   []string `json:"tight"`          // where a file almost does not fit, or not any more
	Sending bool     `json:"sending"`
	Stops   string   `json:"stops,omitempty"`
	Next    int64    `json:"next,omitempty"`
	Fails   []string `json:"fails"`         // the Overview tells about these
	Old     bool     `json:"old,omitempty"` // the last backup is too old, or there is none
}

// backupView is for the page. The caller holds the lock.
func (a *App) backupView(now time.Time) AutoBackupView {
	set, auto := a.settings, a.settings.AutoBackup
	v := AutoBackupView{Ways: slices.DeleteFunc(slices.Clone(fileWays), func(w string) bool { return !a.hasWay(w) }), Fails: []string{}, Sending: a.sending}
	most := map[string]int64{model.Telegram: check.TelegramFile, model.Discord: check.DiscordFile}
	v.Size, v.Most, v.Tight = a.whole, most, []string{}
	if auto == nil {
		last := max(set.SavedAt, set.Installed())
		calm := !slices.ContainsFunc(a.problems, func(p *model.Problem) bool { return p.End == 0 })
		v.Old = calm && !set.Trying && !set.NoAskSave && set.Move == nil && set.Restored == nil && len(set.Things) > 1 && now.Sub(time.Unix(last, 0)) > oldBackup
		return v
	}
	v.Stops = a.backupStops(now)
	if auto.Whole > 0 {
		v.Size = auto.Whole
	}
	if v.Stops == "" {
		v.Tight = auto.Tight()
	}
	var next time.Time
	for _, way := range auto.To {
		if at := auto.Next(way, a.ownMinute(), now.In(set.Location())); next.IsZero() || at.Before(next) {
			next = at
		}
		sent := auto.Sent[way]
		if sent == nil {
			continue
		}
		if sent.Most > 0 {
			most[way] = sent.Most
		}
		if v.Stops == "" && sent.Error != "" && (sent.Refuse || now.Sub(time.Unix(sent.Since, 0)) > failsLong) {
			v.Fails = append(v.Fails, way)
		}
	}
	if len(auto.To) > 0 {
		v.Next = next.Unix()
	}
	return v
}
