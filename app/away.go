package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

// After a power cut everything starts again, and Porchlight was off too. It says so, and never
// that everything was fine in that time. It cannot know that it was a power cut.

const (
	longAway  = 10 * time.Minute // shorter ones are only a hole in the graphs
	calmStart = 30 * time.Minute // so long nothing is "slower than usual" after a start
	backFor   = 10 * time.Minute // then the message goes out, also when something is still down
	clockSets = 5 * time.Minute  // a small computer needs a moment to know what time it is
	sameNight = 12 * time.Hour   // more of them in this time are one message
	boxLasts  = 7 * 24 * time.Hour
	noteLasts = 24 * time.Hour
)

var uptime = check.Uptime // tests have their own server

// away is what Porchlight knows about the time before it started.
type away struct {
	ran     time.Duration         // since the start, and a wrong clock does not change it
	calm    time.Duration         // before this, nothing is slow
	last    time.Time             // the last round
	compare map[string]store.Seen // servers from before, until they answer again
	live    map[string]store.Seen // and how they are now
	gap     *store.Gap            // the last long one, while servers still come back
	until   time.Duration
}

// restarted compares two moments of a server. Its clock and ours are never the same second.
func restarted(old store.Seen, up int64, now time.Time) bool {
	if up <= 0 || old.Up <= 0 {
		return false
	}
	return up+60 < old.Up || now.Unix()-up > old.At-old.Up+300
}

// judgeAway notices that Porchlight was off, and who else was. It comes before everything
// else in a round. The caller holds the lock.
func (a *App) judgeAway(results map[string]check.Result, now time.Time) {
	w := &a.away
	if w.live == nil {
		w.live, w.calm = map[string]store.Seen{}, calmStart
	}
	if step := now.Sub(w.last); !w.last.IsZero() && step > 0 {
		w.ran += min(step, 2*time.Duration(a.settings.Often)*time.Second)
	}
	w.last = now
	gap, err := a.store.Tick(now)
	if err != nil {
		logs.Error("history", "could not look at the clock", err)
	}
	up := int64(uptime().Seconds())
	if gap != nil {
		for id, one := range w.live {
			if _, waits := w.compare[id]; !waits {
				w.compare[id] = one
			}
		}
		own, known := w.compare[model.BlindID]
		delete(w.compare, model.BlindID)
		off := restarted(own, up, now)
		if off {
			// The clock was wrong at the start, so what is still starting gets its time again.
			if wakes := wakingUntil(time.Duration(up)*time.Second, now); wakes.After(a.waking) {
				a.waking = wakes
			}
		}
		// Without a last time, like after the update to v1.20, nobody can tell.
		if gap.Long() >= longAway && known {
			gap.Why = store.OnlyOff
			if off {
				gap.Why, gap.Off = store.ServerOff, []string{model.BlindID}
			}
			w.gap, w.until = gap, w.ran+time.Hour
			a.saveAway(gap)
			a.noteAway(*gap, now)
		}
	}
	if w.ran > w.until {
		w.gap = nil
	}
	for _, t := range a.settings.Things {
		r := results[t.ID]
		if !t.IsServer() || !r.OK || r.Uptime <= 0 {
			continue
		}
		if old, waits := w.compare[t.ID]; waits && (w.gap != nil || w.ran >= clockSets) {
			delete(w.compare, t.ID)
			if restarted(old, r.Uptime, now) {
				a.cameBack(t, now.Add(-time.Duration(r.Uptime)*time.Second))
				a.state(t.ID).Uptime = r.Uptime // it is said already
			}
		}
		w.live[t.ID] = store.Seen{Up: r.Uptime, At: now.Unix()}
	}
	w.live[model.BlindID] = store.Seen{Up: up, At: now.Unix()}
	a.store.Saw(model.BlindID, w.live[model.BlindID])
}

// cameBack is for a server that started again while nobody looked.
func (a *App) cameBack(t model.Thing, started time.Time) {
	if g := a.away.gap; g != nil && started.Unix() <= g.End+int64(clockSets/time.Second) {
		g.Off = append(g.Off, t.ID)
		a.saveAway(g)
		return
	}
	a.store.AddNote(t.ID, "Restarted", started)
}

func (a *App) saveAway(g *store.Gap) {
	if err := a.store.SetAway(*g); err != nil {
		logs.Error("history", "could not save the history", err)
	}
}

// wasOff tells if a thing was off in a gap, with what it runs on.
func (a *App) wasOff(t model.Thing, g store.Gap) bool {
	list := append(a.settings.Parents(t.ID), t.ID)
	if t.Kind == model.KindContainer || t.Kind == model.KindHere {
		list = append(list, model.BlindID)
	}
	return g.WasOff(list...)
}

// awayOf counts for one thing how often it was off, and how long nobody looked.
func (a *App) awayOf(t model.Thing, gaps []store.Gap, from int64) (offs int, off, unseen, last int64) {
	for _, g := range gaps {
		if g.Why == "" || g.End <= max(from, t.Since()) {
			continue
		}
		long := g.End - max(g.Start, from, t.Since())
		if a.wasOff(t, g) {
			offs, off, last = offs+1, off+long, max(last, g.End)
		} else {
			unseen += long
		}
	}
	return offs, off, unseen, last
}

// gapView is a time when nobody checked, for one thing.
type gapView struct {
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	Word  string `json:"word,omitempty"` // nothing when it was short
}

func (a *App) gapsOf(t model.Thing, gaps []store.Gap) []gapView {
	out := []gapView{}
	for _, g := range gaps {
		if g.End <= t.Since() {
			continue
		}
		v := gapView{Start: max(g.Start, t.Since()), End: g.End}
		if g.Why != "" {
			if v.Word = "Not checked"; a.wasOff(t, g) {
				v.Word = "Off"
			}
		} else if g.Long() >= longAway {
			v.Word = "Not checked" // from before v1.20, so nobody knows who was off
		}
		out = append(out, v)
	}
	return out
}

// together makes one out of many that belong together.
type together struct {
	Times int      `json:"times"`
	Long  int64    `json:"long"` // seconds, without the time between them
	Start int64    `json:"start"`
	End   int64    `json:"end"`
	Why   string   `json:"why"`
	Off   []string `json:"-"`
}

func (g *together) add(one store.Gap) {
	if g.Times == 0 {
		g.Start, g.End, g.Why = one.Start, one.End, one.Why
	}
	if one.Why != g.Why {
		g.Why = store.OnlyOff // both is true for Porchlight
	}
	g.Times, g.Long = g.Times+1, g.Long+one.End-one.Start
	g.Start, g.End = min(g.Start, one.Start), max(g.End, one.End)
	for _, id := range one.Off {
		if !slices.Contains(g.Off, id) {
			g.Off = append(g.Off, id)
		}
	}
}

func (g together) words() model.Away {
	return model.Away{Server: g.Why == store.ServerOff, Times: g.Times, Long: time.Duration(g.Long) * time.Second, Start: g.Start, End: g.End}
}

// awayBox is the box on the Overview, until the owner says "Okay".
func awayBox(gaps []store.Gap, now time.Time) *together {
	var box together
	for _, g := range gaps {
		if g.Why != "" && !g.Okay && now.Unix()-g.End < int64(boxLasts/time.Second) {
			box.add(g)
		}
	}
	if box.Times == 0 {
		return nil
	}
	return &box
}

// nights puts gaps that are close to each other together, newest first.
func nights(gaps []store.Gap) []together {
	var out []together
	for _, g := range gaps {
		if g.Why == "" {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Start-g.End < int64(sameNight/time.Second) {
			out[n-1].add(g)
			continue
		}
		var one together
		one.add(g)
		out = append(out, one)
	}
	return out
}

func (a *App) okayAway(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return done, a.store.OkayAway()
}

// noteAway starts the message, or goes on with the one from a few hours ago.
func (a *App) noteAway(g store.Gap, now time.Time) {
	note := a.secrets.Away
	if note == nil || g.Start-note.At > int64(sameNight/time.Second) {
		note = &model.AwayNote{}
		for id, st := range a.states {
			if st.Down {
				note.Before = append(note.Before, id)
			}
		}
		slices.Sort(note.Before)
	}
	note.Gaps, note.At, note.Done = append(note.Gaps, g.Start), now.Unix(), nil
	a.secrets.Away = note
	a.saveLetters()
}

// backAgain tells if everything answers that did before, and what does not.
func (a *App) backAgain(note *model.AwayNote, now time.Time) (down, unknown []string, before bool) {
	for _, t := range a.settings.Things {
		if t.OkayOff || a.pausedBy(t.ID, now) != "" {
			continue
		}
		st := a.state(t.ID)
		_, under := a.failingParent(t.ID)
		switch {
		case !st.FirstFail.IsZero() && slices.Contains(note.Before, t.ID):
			before = true
		case under: // the one that it runs on is on the list
		case !st.FirstFail.IsZero():
			down = append(down, t.Name)
		case !st.Known || st.Unknown:
			unknown = append(unknown, t.Name)
		}
	}
	return down, unknown, before
}

// awayWords is the message. The caller holds the lock.
func (a *App) awayWords(note *model.AwayNote, down, unknown []string, before bool, now time.Time) (model.Message, bool) {
	gaps, err := a.store.Gaps(now.Add(-boxLasts))
	if err != nil {
		return model.Message{}, false
	}
	var all together
	for _, g := range gaps {
		if g.Why != "" && slices.Contains(note.Gaps, g.Start) {
			all.add(g)
		}
	}
	if all.Times == 0 {
		return model.Message{}, false // the clock was wrong, or somebody cleared it
	}
	words := all.words()
	for _, t := range a.settings.Things {
		up := slices.ContainsFunc(a.settings.Parents(t.ID), func(id string) bool { return slices.Contains(all.Off, id) })
		if slices.Contains(all.Off, t.ID) && !up && t.Kind != model.KindHere {
			words.Others = append(words.Others, t.Name)
		}
	}
	words.Down, words.Unknown, words.Before = down, unknown, before
	return words.Message(a.settings), true
}

// tellAway sends it when everything is back, or after ten minutes. It never makes a sound.
func (a *App) tellAway(ctx context.Context, now time.Time) {
	a.mu.Lock()
	note := a.secrets.Away
	if note == nil {
		a.mu.Unlock()
		return
	}
	since := now.Sub(time.Unix(note.At, 0))
	if since > noteLasts {
		a.secrets.Away = nil
		a.saveLetters()
		a.mu.Unlock()
		return
	}
	down, unknown, before := a.backAgain(note, now)
	if a.holds(now) || a.pausedBy("", now) != "" || a.checked.Unix() < note.At || len(down)+len(unknown) > 0 && since < backFor {
		a.mu.Unlock()
		return
	}
	m, ok := a.awayWords(note, down, unknown, before, now)
	if !ok {
		a.secrets.Away = nil
		a.saveLetters()
		a.mu.Unlock()
		return
	}
	ways := slices.DeleteFunc(a.connected(), func(way string) bool { return note.Done[way] || now.Before(a.way(way).until) })
	senders := map[string]sendFunc{}
	for _, way := range ways {
		senders[way] = a.sender(way)
	}
	sent, at := model.CopyOf(note.Sent), note.At
	a.mu.Unlock()
	for _, way := range ways {
		old := sent[way]
		id := old
		var err error
		if old == "" || way != model.Email { // an email cannot change
			id, err = sendOrChange(ctx, senders[way], m, old, "porchlight-away")
		}
		a.mu.Lock()
		a.noteWay(way, err, now)
		if note := a.secrets.Away; err == nil && note != nil && note.At == at {
			if note.Sent == nil {
				note.Sent = map[string]string{}
			}
			if note.Done == nil {
				note.Done = map[string]bool{}
			}
			note.Sent[way], note.Done[way] = id, true
			a.secrets.Tally.Arrived++
			a.saveLetters()
		}
		a.mu.Unlock()
	}
}

// sendOrChange changes a message, and only when somebody deleted it there is a new one.
func sendOrChange(ctx context.Context, send sendFunc, m model.Message, old, key string) (string, error) {
	id, err := send(ctx, m, old, key, true)
	var refused *check.Refused
	if old != "" && errors.As(err, &refused) && refused.Code != 429 {
		id, err = send(ctx, m, "", key, true)
	}
	if id == "" {
		id = old
	}
	return id, err
}
