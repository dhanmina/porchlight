package app

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

// Letters are the messages that are not about a problem, like "A new device signed in". They
// wait on the disk until every way has them, so none is lost while the internet is away.

const (
	letterLasts = 7 * 24 * time.Hour
	brokenFor   = time.Hour // then the other ways say it
	mostLoud    = 10        // sounds in one hour, for one way
	dayStarts   = 9
	dayEnds     = 21
)

// post puts a letter on the list. Nothing happens when there is nobody to tell. The caller
// holds the lock.
func (a *App) post(l model.Letter, now time.Time) {
	if l.To == nil {
		l.To = a.connected()
	}
	if len(l.To) == 0 || a.settings.Trying {
		return
	}
	l.ID, l.At = model.NewID(4), now.Unix()
	a.secrets.Letters = append(a.secrets.Letters, l)
	a.saveLetters()
	nudge(a.tell)
}

func (a *App) saveLetters() {
	if err := a.files.SaveSecrets(a.secrets); err != nil {
		logs.Error("messages", "could not save which messages wait", err)
	}
}

// byDay is when a message that can wait may come. The caller holds the lock.
func (a *App) byDay(now time.Time) bool {
	hour := now.In(a.settings.Location()).Hour()
	return hour >= dayStarts && hour < dayEnds && !a.settings.IsSilent("", now)
}

// sendLetters tries everything that waits, once for each way.
func (a *App) sendLetters(ctx context.Context, now time.Time) {
	a.posting.Lock()
	defer a.posting.Unlock()
	a.mu.Lock()
	waiting := slices.Clone(a.secrets.Letters)
	a.mu.Unlock()
	tried := map[string]bool{} // a way that does not work now is asked once
	for _, l := range waiting {
		for _, name := range slices.Clone(l.To) {
			a.mu.Lock()
			if !a.hasWay(name) || now.Unix()-l.At > int64(letterLasts/time.Second) {
				a.arrived(l.ID, name)
				a.mu.Unlock()
				continue
			}
			if tried[name] || now.Before(a.way(name).until) || l.ByDay && !a.byDay(now) || a.settings.Trying {
				a.mu.Unlock()
				continue
			}
			send := a.sender(name)
			a.mu.Unlock()
			_, err := send(ctx, model.Message{Title: l.Title, Lines: l.Lines}, "", "porchlight-"+l.ID, !l.Loud)
			a.mu.Lock()
			a.noteWay(name, err, now)
			if tried[name] = err != nil; err == nil {
				a.arrived(l.ID, name)
				a.secrets.Tally.Arrived++
			}
			a.mu.Unlock()
		}
	}
}

// arrived takes one way off a letter. The caller holds the lock.
func (a *App) arrived(id, name string) {
	for i := range a.secrets.Letters {
		if l := &a.secrets.Letters[i]; l.ID == id {
			l.To = slices.DeleteFunc(slices.Clone(l.To), func(to string) bool { return to == name })
		}
	}
	a.secrets.Letters = slices.DeleteFunc(slices.Clone(a.secrets.Letters), func(l model.Letter) bool { return len(l.To) == 0 })
	a.saveLetters()
}

// morning tells what broke in the quiet hours and is still wrong, because nothing made a
// sound then. The caller holds the lock.
func (a *App) morning(now time.Time) {
	q, zone := a.settings.Quiet, a.settings.Location()
	if !q.On || q.From == q.Until || len(a.connected()) == 0 || a.holds(now) || a.pausedBy("", now) != "" {
		return
	}
	here := now.In(zone)
	end := time.Date(here.Year(), here.Month(), here.Day(), q.Until, 0, 0, 0, zone)
	if end.After(now) {
		end = end.AddDate(0, 0, -1)
	}
	if a.secrets.Morning >= end.Unix() {
		return
	}
	first := a.secrets.Morning == 0
	a.secrets.Morning = end.Unix()
	defer a.saveLetters()
	if first || now.Sub(end) > 3*time.Hour {
		return
	}
	start := time.Date(end.Year(), end.Month(), end.Day(), q.From, 0, 0, 0, zone)
	if !start.Before(end) {
		start = start.AddDate(0, 0, -1)
	}
	var lines []string
	for _, p := range a.problems {
		if p.End != 0 || p.Batch != 0 || p.CanWait() || p.Handled(now) || a.pausedBy(p.Thing, now) != "" {
			continue
		}
		inTheNight := false
		for way, sent := range p.Messages {
			if sent.ID != "" && sent.At >= start.Unix() && sent.At < end.Unix() {
				inTheNight = true
				sent.Reminded = now.Unix()
				p.Messages[way] = sent
			}
		}
		if inTheNight {
			lines = append(lines, p.Title(a.settings.Look)+", since "+model.ClockWords(time.Unix(p.Start, 0).In(zone), a.settings.Look)+".")
			a.save(p)
		}
	}
	if len(lines) > 0 {
		a.post(model.Letter{Title: "Still wrong this morning", Lines: lines, Loud: true}, now)
	}
}

// brokenWays tells the other ways when one does not work any more. The caller holds the lock.
func (a *App) brokenWays(now time.Time) {
	ways := a.connected()
	for _, name := range ways {
		w := a.way(name)
		if w.Error == "" {
			if _, said := a.secrets.Broken[name]; said && w.Last != 0 {
				delete(a.secrets.Broken, name)
				a.saveLetters()
			}
			continue
		}
		if !a.state(model.InternetID).FirstFail.IsZero() {
			w.since = time.Time{} // without internet, nobody knows if the way itself works
			continue
		}
		if w.since.IsZero() {
			w.since = now
		}
		if _, said := a.secrets.Broken[name]; said || now.Sub(w.since) < brokenFor {
			continue
		}
		others := slices.DeleteFunc(slices.Clone(ways), func(o string) bool { return a.way(o).Error != "" })
		if len(others) == 0 {
			continue // the internet is away, or nobody is left
		}
		if a.secrets.Broken == nil {
			a.secrets.Broken = map[string]int64{}
		}
		a.secrets.Broken[name] = now.Unix()
		a.post(model.Letter{Title: nameOfWay[name] + " does not work", Lines: []string{w.Error, "Your messages come here until it is fixed."}, Loud: true, ByDay: true, To: others}, now)
	}
}

var nameOfWay = map[string]string{model.Telegram: "Telegram", model.Discord: "Discord", model.Ntfy: "ntfy", model.Email: "Your email"}

// stillPaused reminds once a week that everything is paused without an end. The caller
// holds the lock.
func (a *App) stillPaused(now time.Time) {
	paused := a.settings.Paused[""] >= forever
	switch {
	case !paused && a.secrets.PauseSaid != 0:
		a.secrets.PauseSaid = 0
	case paused && a.secrets.PauseSaid == 0:
		a.secrets.PauseSaid = now.Unix()
	case paused && now.Unix()-a.secrets.PauseSaid >= 7*24*3600:
		a.secrets.PauseSaid = now.Unix()
		a.post(model.Letter{Title: "Everything is still paused", Lines: []string{"Porchlight tells you nothing until you turn it on again."}, ByDay: true}, now)
	default:
		return
	}
	a.saveLetters()
}

// hush tells if this way made too many sounds in the last hour. Then the next ones come
// without, and one line says why. The caller holds the lock.
func (a *App) hush(name string, now time.Time) bool {
	w := a.way(name)
	w.loud = slices.DeleteFunc(w.loud, func(t time.Time) bool { return now.Sub(t) >= time.Hour })
	if len(w.loud) < mostLoud {
		return false
	}
	if now.Sub(w.hushed) >= time.Hour {
		w.hushed = now
		a.post(model.Letter{Title: "Many things are changing", Lines: []string{"Messages come without a sound for a while. Open Porchlight to see everything."}, To: []string{name}}, now)
	}
	return true
}

// countUp keeps how well this version does, for the report. The caller holds the lock.
func (a *App) countUp(now time.Time, start, crashed bool) {
	c := &a.secrets.Tally
	if c.Version != Version || c.Since == 0 {
		*c = model.Tally{Version: Version, Since: now.Unix()}
	}
	if start {
		c.Starts++
	}
	if crashed {
		c.Crashes++
	}
	c.Errors += logs.Errors()
}

// countWords is one line for the report.
func (a *App) countWords(now time.Time) string {
	a.countUp(now, false, false)
	c := a.secrets.Tally
	return fmt.Sprintf("%s. %s, %s, %s, %s, %s, %d waiting", model.SpanWords(now.Sub(time.Unix(c.Since, 0))), model.Count(c.Starts, "start"), crashWords(c.Crashes), model.Count(c.Errors, "error"),
		model.Count(c.Late, "late check"), model.Count(c.Arrived, "message")+" arrived", a.unsent())
}

func crashWords(n int) string {
	if n == 1 {
		return "1 crash"
	}
	return fmt.Sprintf("%d crashes", n)
}

// unsent is how many messages did not arrive yet.
func (a *App) unsent() int {
	n := len(a.secrets.Letters)
	for _, name := range a.connected() {
		for _, p := range a.problems {
			if p.End == 0 && p.Batch == 0 && p.Messages[name].ID == "" && a.way(name).Error != "" {
				n++
			}
		}
	}
	return n
}
