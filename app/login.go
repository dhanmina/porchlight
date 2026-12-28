package app

import (
	"cmp"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

const (
	cookieName = "porchlight"
	cookieDays = 90
	knownName  = "porchlight-known" // it opens nothing, it only says that this device signed in once
	knownDays  = 365
	mostKnown  = 20
)

// hashRepeats makes guessing the password slow. Tests use less.
var hashRepeats = 600_000

func trimLine(s string) string { return strings.TrimRight(s, "\r\n") }

func hashPassword(password string) (string, error) {
	switch s := strength(password); {
	case s == easy:
		return "", errors.New("That is too easy to guess. Take a few words together, like the names of four things you see.")
	case s < good:
		return "", errors.New("That is weak. Make it longer.")
	}
	if len(password) > 200 {
		return "", errors.New("That password is too long.")
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := pbkdf2.Key(sha256.New, password, salt, hashRepeats, 32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d$%s$%s", hashRepeats, hex.EncodeToString(salt), hex.EncodeToString(key)), nil
}

func rightPassword(password, hash string) bool {
	var repeats int
	parts := strings.Split(hash, "$")
	if len(parts) != 3 || len(password) > 200 {
		return false
	}
	if _, err := fmt.Sscan(parts[0], &repeats); err != nil {
		return false
	}
	salt, _ := hex.DecodeString(parts[1])
	want, _ := hex.DecodeString(parts[2])
	key, err := pbkdf2.Key(sha256.New, password, salt, repeats, 32)
	return err == nil && subtle.ConstantTimeCompare(key, want) == 1
}

func cookieHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// signIn gives this device a cookie. The caller holds the lock.
func (a *App) signIn(w http.ResponseWriter, r *http.Request) error {
	newCookie(w, r, &a.secrets)
	return a.keepSignIn()
}

// letIn is a sign-in on the page. The owner hears about a device that was never here before,
// because that could be somebody else with the password. The caller holds the lock.
func (a *App) letIn(w http.ResponseWriter, r *http.Request, known bool) error {
	err := a.signIn(w, r)
	if err == nil && !known {
		m := model.Message{Title: "A new device signed in", Lines: []string{
			deviceName(r.UserAgent()) + " signed in to Porchlight.",
			"If it was not you, sign it out in Settings, Password and backup, and change your password.",
		}}
		a.post(model.Letter{Title: m.Title, Lines: m.Lines, Loud: true}, time.Now())
	}
	return err
}

// keepSignIn saves who is signed in. With a full disk the owner must still get in, and then it
// is only in memory.
func (a *App) keepSignIn() error {
	err := a.files.SaveSecrets(a.secrets)
	if store.IsFull(err) {
		logs.Error("sign-in", "could not save the sign-in", err)
		return nil
	}
	return err
}

// signOutAll is for a new password. The caller holds the lock.
func (a *App) signOutAll() {
	a.secrets.Sessions, a.secrets.Devices = map[string]int64{}, map[string]model.Device{}
	clear(a.tickets)
}

func newCookie(w http.ResponseWriter, r *http.Request, secrets *model.Secrets) {
	now := time.Now()
	maps.DeleteFunc(secrets.Sessions, func(_ string, end int64) bool { return end < now.Unix() })
	maps.DeleteFunc(secrets.Known, func(_ string, end int64) bool { return end < now.Unix() })
	maps.DeleteFunc(secrets.Devices, func(hash string, _ model.Device) bool { return secrets.Sessions[hash] == 0 })
	give := func(name string, days int) string {
		value := model.NewID(32)
		http.SetCookie(w, &http.Cookie{
			Name: name, Value: value, Path: "/", MaxAge: days * 86400, HttpOnly: true, SameSite: http.SameSiteLaxMode,
			Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		})
		return cookieHash(value)
	}
	known := ""
	if c, err := r.Cookie(knownName); err == nil && secrets.Known[cookieHash(c.Value)] != 0 {
		known = cookieHash(c.Value)
	} else {
		if len(secrets.Known) >= mostKnown {
			oldest := slices.MinFunc(slices.Collect(maps.Keys(secrets.Known)), func(x, y string) int { return cmp.Compare(secrets.Known[x], secrets.Known[y]) })
			delete(secrets.Known, oldest)
		}
		known = give(knownName, knownDays)
		secrets.Known[known] = now.AddDate(0, 0, knownDays).Unix()
	}
	mine := give(cookieName, cookieDays)
	secrets.Sessions[mine] = now.AddDate(0, 0, cookieDays).Unix()
	secrets.Devices[mine] = model.Device{Name: deviceName(r.UserAgent()), Last: now.Unix(), Known: known}
}

// session is the hash of the cookie of this device, or empty when it is not signed in. The
// caller holds the lock.
func (a *App) session(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	if hash := cookieHash(c.Value); a.secrets.Sessions[hash] > time.Now().Unix() {
		return hash
	}
	return ""
}

func (a *App) signedIn(r *http.Request) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	hash := a.session(r)
	if hash == "" {
		return false
	}
	// Once a day is enough to say when it was here, and does not wear out the disk.
	if d, now := a.secrets.Devices[hash], time.Now(); now.Unix()-d.Last > 86400 {
		if d.Name == "" {
			d.Name = deviceName(r.UserAgent())
		}
		d.Last = now.Unix()
		a.secrets.Devices[hash] = d
		if err := a.keepSignIn(); err != nil {
			logs.Error("sign-in", "could not save when a device was here", err)
		}
	}
	return true
}

// knownDevice is the hash of the other cookie, for a device that signed in before.
func (a *App) knownDevice(r *http.Request) string {
	c, err := r.Cookie(knownName)
	if err != nil {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if hash := cookieHash(c.Value); a.secrets.Known[hash] > time.Now().Unix() {
		return hash
	}
	return ""
}

// hello is all that a page may know before somebody signed in.
func (a *App) hello(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	isNew, closed, theme := a.secrets.Password == "", a.doorClosed(), a.settings.Look.Theme
	a.mu.Unlock()
	return map[string]any{"new": isNew, "closed": closed, "signedIn": a.signedIn(r), "theme": theme}, nil
}

// tooMany says how long to wait. A stranger learns nothing else from it.
func (a *App) tooMany(r *http.Request, now time.Time) error {
	who, via := visitor(r), network(r.RemoteAddr)
	if known := a.knownDevice(r); known != "" {
		who = "known " + known
	}
	left := a.tries.wait(who, now)
	if who != via {
		left = max(left, a.crowd.wait(via, now))
	}
	return problemFor{429, "Too many tries. Wait " + model.Count(max(1, min(left, 60)), "second") + "."}
}

// checkPassword is the only way to ask for the password, so it always counts the tries.
func (a *App) checkPassword(r *http.Request, password string) error {
	if !a.mayTry(r, time.Now()) {
		return a.tooMany(r, time.Now())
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
		logs.Warn("sign-in", "wrong password from "+visitor(r), nil)
		return errWrong
	}
	a.tried(r)
	return nil
}

// newHash checks a new password and takes its time for it.
func newHash(password string) (string, error) {
	free, ok := hashSlot()
	if !ok {
		return "", errTries
	}
	defer free()
	hash, err := hashPassword(password)
	if err != nil {
		return "", bad(err.Error())
	}
	return hash, nil
}

// start takes the first password.
func (a *App) start(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Password, Zone string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	a.mu.Lock()
	taken := a.secrets.Password != "" || a.doorClosed() != ""
	a.mu.Unlock()
	if taken {
		return nil, errTaken
	}
	if !a.mayTry(r, time.Now()) {
		return nil, errTries
	}
	hash, err := newHash(in.Password)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.secrets.Password != "" {
		return nil, errTaken
	}
	a.secrets.Password = hash
	if _, err := time.LoadLocation(in.Zone); err == nil && in.Zone != "" {
		a.settings.Zone = in.Zone
	}
	// A new Porchlight looks around by itself, so its first page is full.
	a.settings.Docker = model.Docker{Watch: true, New: true, First: true}
	a.learnHost(r)
	nudge(a.order)
	nudge(a.around)
	// The file also shows later that this Porchlight belongs to someone.
	if err := a.files.SaveSettings(a.settings); err != nil {
		return nil, err
	}
	logs.In(a.settings.Location())
	return done, a.signIn(w, r)
}

func (a *App) login(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Password string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	a.mu.Lock()
	err := a.takeNewPassword()
	a.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if err := a.checkPassword(r, in.Password); err == errWrong {
		return nil, problemFor{401, errWrong.Error()}
	} else if err != nil {
		return nil, err
	}
	a.typedPassword(in.Password, false)
	known := a.knownDevice(r) != ""
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.secrets.Second != nil {
		return map[string]any{"ticket": a.newTicket(time.Now())}, nil
	}
	return done, a.letIn(w, r, known)
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) (any, error) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return done, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.secrets.Sessions, cookieHash(c.Value))
	delete(a.secrets.Devices, cookieHash(c.Value))
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1})
	return done, a.files.SaveSecrets(a.secrets)
}

func (a *App) changePassword(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Old, New string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := a.checkPassword(r, in.Old); err == errWrong {
		return nil, bad("The old password is not right.")
	} else if err != nil {
		return nil, err
	}
	hash, err := newHash(in.New)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.secrets.Password = hash
	a.signOutAll()
	a.secrets.BackupKey = nil // it belongs to the old one
	err = a.signIn(w, r)
	a.mu.Unlock()
	if err == nil {
		a.typedPassword(in.New, true)
	}
	return done, err
}
