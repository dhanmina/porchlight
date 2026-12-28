package app

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

// ticket is for somebody who typed the right password and still has to type the code. It opens
// nothing else.
type ticket struct {
	until time.Time
	wrong int
}

const (
	ticketLasts = 5 * time.Minute
	ticketTries = 5
	mostTickets = 100
	tryLasts    = 30 * time.Minute // to turn it on
	wrongPerDay = 20               // for all strangers together, or a robot with the password gets in after some weeks
	wrongToTell = 3
)

var (
	errCode     = problemFor{400, "That code is not right. Wait for the next one and try again."}
	errUsed     = problemFor{400, "That code was used already. Wait for the next one."}
	errSpare    = problemFor{400, "That spare code is not right, or it was used already."}
	errTicket   = problemFor{410, "That took too long. Type your password again."}
	errManyBad  = problemFor{429, "Too many wrong codes today. Use a spare code, or a device that signed in before."}
	errNotSetUp = problemFor{410, "That took too long. Start again."}
)

// newTicket gives a ticket. The caller holds the lock.
func (a *App) newTicket(now time.Time) string {
	for id, t := range a.tickets {
		if now.After(t.until) || len(a.tickets) >= mostTickets {
			delete(a.tickets, id)
		}
	}
	id := model.NewID(32)
	a.tickets[cookieHash(id)] = &ticket{until: now.Add(ticketLasts)}
	return id
}

// loginCode is the second step at sign-in: the code, or a spare one.
func (a *App) loginCode(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Ticket, Code string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	now := time.Now()
	if !a.mayTry(r, now) {
		return nil, errTries
	}
	known := a.knownDevice(r) != ""
	a.mu.Lock()
	defer a.mu.Unlock()
	id := cookieHash(in.Ticket)
	t := a.tickets[id]
	if t == nil || now.After(t.until) || t.wrong >= ticketTries {
		delete(a.tickets, id)
		return nil, errTicket
	}
	if a.secrets.Second != nil { // else somebody turned it off in the meantime
		if err := a.checkCode(in.Code, known, now); err != nil {
			t.wrong++
			logs.Warn("sign-in", "right password, but a wrong code from "+visitor(r), nil)
			return nil, err
		}
	}
	delete(a.tickets, id)
	return done, a.letIn(w, r, known)
}

// checkCode takes a code from the app or a spare one, and counts the wrong ones. The caller
// holds the lock.
func (a *App) checkCode(code string, known bool, now time.Time) error {
	s := a.secrets.Second
	if today := now.Unix() / 86400; s.Day != today {
		s.Day, s.Wrong = today, 0
	}
	if model.IsSpare(code) {
		if s.UseSpare(code) {
			logs.Info("sign-in", fmt.Sprintf("a spare code was used, %d left", len(s.Spare)))
			return a.keepSignIn()
		}
		return a.wrongCode(errSpare, known, now)
	}
	if !known && s.Wrong >= wrongPerDay {
		return errManyBad
	}
	switch s.Try(code, now) {
	case model.CodeRight:
		return a.keepSignIn()
	case model.CodeUsed:
		return errUsed
	}
	return a.wrongCode(errCode, known, now)
}

// wrongCode counts, and tells the owner when somebody has the password. The caller holds the lock.
func (a *App) wrongCode(err error, known bool, now time.Time) error {
	if known {
		return err
	}
	s := a.secrets.Second
	s.Wrong++
	if s.Wrong >= wrongToTell && now.Unix()-s.Told > 86400 {
		s.Told = now.Unix()
		m := model.Message{Title: "Somebody has your password", Lines: []string{
			"Somebody typed the right password for Porchlight " + model.Count(wrongToTell, "time") + ", but not the right code.",
			"If it was not you, change your password in Settings, Password and backup.",
		}}
		a.side.Go(func() { a.tellWith(context.Background(), m, nil, "porchlight-password", false) })
	}
	if saveErr := a.keepSignIn(); saveErr != nil {
		return saveErr
	}
	return err
}

// secondView is what the settings show. The caller holds the lock.
func (a *App) secondView() map[string]any {
	s := a.secrets.Second
	if s == nil {
		return map[string]any{"on": false}
	}
	return map[string]any{"on": true, "left": len(s.Spare)}
}

// startSecond makes a key for the password app. Nothing is on yet.
func (a *App) startSecond(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Password string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := a.checkPassword(r, in.Password); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.secrets.Second != nil {
		return nil, bad("The code at sign-in is on already.")
	}
	a.trySecond, a.tryUntil = &model.Second{Key: model.NewKey()}, time.Now().Add(tryLasts)
	logs.Hide(a.trySecond.Key)
	return map[string]any{"key": a.trySecond.Key, "link": "otpauth://totp/Porchlight?secret=" + a.trySecond.Key}, nil
}

// proveSecond shows that the password app works, and gives the spare codes. It is still off,
// so nobody locks himself out with half a setup.
func (a *App) proveSecond(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Code string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.trySecond
	if s == nil || now.After(a.tryUntil) {
		return nil, errNotSetUp
	}
	if gap := s.ClockGap(in.Code, now); gap > 0 {
		return nil, bad("The clocks of your phone and your server are " + model.SpanWords(gap) + " apart, so codes cannot work. Set the wrong one right first.")
	}
	switch s.Try(in.Code, now) {
	case model.CodeUsed:
		return nil, errUsed
	case model.CodeWrong:
		return nil, errCode
	}
	return map[string]any{"spare": s.NewSpare()}, nil
}

// turnOnSecond is the last step, when the spare codes are saved.
func (a *App) turnOnSecond(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.trySecond == nil || len(a.trySecond.Spare) == 0 || time.Now().After(a.tryUntil) {
		return nil, errNotSetUp
	}
	a.secrets.Second, a.trySecond = a.trySecond, nil
	a.keepOnly(r)
	if a.settings.HadCode {
		if err := a.change(func(s *model.Settings) error { s.HadCode = false; return nil }); err != nil {
			return nil, err
		}
	}
	return done, a.files.SaveSecrets(a.secrets)
}

// keepOnly signs out all devices except this one. The caller holds the lock.
func (a *App) keepOnly(r *http.Request) {
	mine := a.session(r)
	end, about := a.secrets.Sessions[mine], a.secrets.Devices[mine]
	a.signOutAll()
	a.secrets.Sessions[mine], a.secrets.Devices[mine] = end, about
}

// withSecond asks for the password and a code before something about the codes changes.
func (a *App) withSecond(r *http.Request, then func(*model.Second) any) (any, error) {
	var in struct{ Password, Code string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := a.checkPassword(r, in.Password); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.secrets.Second == nil {
		return nil, bad("The code at sign-in is off already.")
	}
	if err := a.checkCode(in.Code, true, time.Now()); err != nil {
		return nil, err
	}
	a.keepOnly(r)
	out := then(a.secrets.Second)
	return out, a.files.SaveSecrets(a.secrets)
}

func (a *App) turnOffSecond(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.withSecond(r, func(*model.Second) any {
		a.secrets.Second = nil
		return done
	})
}

func (a *App) newSpare(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.withSecond(r, func(s *model.Second) any { return map[string]any{"spare": s.NewSpare()} })
}
