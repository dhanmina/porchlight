package app

import (
	"cmp"
	"crypto/subtle"
	"html"
	"io/fs"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
	"github.com/dhanmina/porchlight/web"
)

// SharedView is everything that somebody without the password can see. Nothing else reaches
// the page, so a new field here is something that the whole world may know. A test counts them.
type SharedView struct {
	Title string
	Big   string // how it is, in one line
	Mood  string // good, bad or wait
	Note  string
	Rows  []SharedRow
	Ago   string // when Porchlight last looked
}

// SharedRow is one thing on the page.
type SharedRow struct {
	Name   string
	Word   string
	Tone   string // good, bad or soft
	Lately string
}

// sharedCopy is the finished page. A thousand visitors cost as much as one.
type sharedCopy struct {
	page []byte
	at   time.Time
}

const sharedLasts = 10 * time.Second

// html writes the page. Every word goes through EscapeString, and each one stands between two
// tags, so nothing that somebody typed can become a part of the page. (Go's html/template does
// the same, but it makes the program 3 MB bigger.)
func (v SharedView) html() []byte {
	safe := html.EscapeString
	light := `<circle cx="51" cy="36" r="36" fill="var(--light)" />`
	if v.Mood != "good" {
		light = `<circle cx="51" cy="36" r="29.5" fill="none" stroke="var(--` + safe(v.Mood) + `)" stroke-width="13" />`
	}
	note, rows := "", ""
	if v.Note != "" {
		note = `<p class="note">` + safe(v.Note) + `</p>`
	}
	for _, r := range v.Rows {
		rows += `<li><b>` + safe(r.Name) + `</b><span class="` + safe(r.Tone) + `">` + safe(r.Word) + `</span><small>` + safe(r.Lately) + `</small></li>`
	}
	if rows != "" {
		rows = `<ul>` + rows + `</ul>`
	}
	// It goes over the page once, so a note with "%ROWS%" in it stays a note.
	fill := strings.NewReplacer("%TITLE%", safe(v.Title), "%BIG%", safe(v.Big), "%LIGHT%", light, "%NOTE%", note, "%ROWS%", rows, "%AGO%", safe(v.Ago))
	return []byte(fill.Replace(web.SharePage))
}

// sharedView builds the page from nothing, and never from the data of the owner's page. It has
// no clock times, because they tell where the owner lives. The caller holds the lock.
func (a *App) sharedView(now time.Time) (SharedView, error) {
	s := a.settings.Share
	v := SharedView{Title: s.Title, Note: s.Note}
	if s.Until > 0 && now.Unix() >= s.Until {
		v.Note = ""
	}
	outages, err := a.store.AllOutages(now.Add(-recently))
	if err != nil {
		return v, err
	}
	// Without its own internet, or without checks, Porchlight must not say that something is down.
	lost := a.problem(model.BlindID, model.IsBlind, "") != nil || a.stopped(now) || a.checked.IsZero()
	var down []string
	works, known := 0, 0
	for _, x := range s.Things {
		t, ok := a.settings.Thing(x.ID)
		if !ok {
			continue
		}
		row := SharedRow{Name: cmp.Or(x.Name, t.Name), Word: "Not known right now", Tone: "soft"}
		if !lost {
			a.sharedStatus(&row, t, outages[t.ID], now)
		}
		switch row.Tone {
		case "bad":
			down = append(down, row.Name)
		case "good":
			works++
		}
		if row.Word != "Not known right now" {
			known++
		}
		row.Lately = sharedLately(t, outages[t.ID], now)
		v.Rows = append(v.Rows, row)
	}
	switch {
	case len(v.Rows) == 0:
		v.Big, v.Mood = "Nothing to show yet", "wait"
	case known == 0:
		v.Big, v.Mood = "Porchlight cannot tell right now", "wait"
	case len(down) == 1:
		v.Big, v.Mood = down[0]+" is down", "bad"
	case len(down) > 1 && len(down) == len(v.Rows):
		v.Big, v.Mood = "Everything is down", "bad"
	case len(down) > 1:
		v.Big, v.Mood = model.Big(int64(len(down)))+" of "+model.Big(int64(len(v.Rows)))+" are down", "bad"
	case works == len(v.Rows):
		v.Big, v.Mood = "Everything works", "good"
	default:
		v.Big, v.Mood = "Nothing is down", "good"
	}
	if ago := now.Sub(a.checked); a.checked.IsZero() {
		v.Ago = "Not checked yet"
	} else if ago < time.Minute {
		v.Ago = "Checked less than a minute ago"
	} else {
		v.Ago = "Checked " + model.SpanWords(ago) + " ago"
	}
	return v, nil
}

// sharedStatus gives the word for one thing. It never says why.
func (a *App) sharedStatus(row *SharedRow, t model.Thing, outages []store.Outage, now time.Time) {
	// A pause of all messages changes nothing here. A pause of the thing means work.
	for _, id := range append([]string{t.ID}, a.settings.Parents(t.ID)...) {
		if now.Unix() < a.settings.Paused[id] {
			row.Word = "Being worked on"
			return
		}
	}
	switch a.statusOf(t, now) {
	case "working", "trying": // not sure yet, so it does not blink
		row.Word, row.Tone = "Works", "good"
	case "off":
		row.Word = "Off"
	case "down":
		row.Word, row.Tone = "Down", "bad"
		if len(outages) > 0 && outages[0].End == nil {
			// The page is made new every minute, so seconds mean nothing.
			if long := now.Sub(time.Unix(outages[0].Start, 0)); long < time.Minute {
				row.Word = "Down just now"
			} else {
				row.Word = "Down for " + model.SpanWords(long)
			}
		}
	case "unknown", "away":
		// The server that it runs on is down, and then this is down too.
		if slices.ContainsFunc(a.settings.Parents(t.ID), func(id string) bool {
			return id != model.InternetID && a.state(id).Down
		}) {
			row.Word, row.Tone = "Down", "bad"
		}
	}
}

// sharedLately says how it was, and not for more days than Porchlight knows the thing.
func sharedLately(t model.Thing, outages []store.Outage, now time.Time) string {
	from := max(now.Add(-recently).Unix(), t.Since())
	days := int((now.Unix() - from) / 86400)
	long := "in " + model.Count(days, "day")
	if days < 1 {
		long = "today"
	}
	count, whole := 0, int64(0)
	for _, o := range outages {
		end := now.Unix()
		if o.End != nil {
			end = *o.End
		}
		count++
		whole += end - max(o.Start, from)
	}
	times := model.Count(count, "time")
	switch count {
	case 0:
		return "No problems " + long
	case 1:
		times = "once"
	}
	return "Down " + times + " " + long + ", for " + model.SpanWords(time.Duration(whole)*time.Second)
}

// sharedPage is open to everybody who has the link, and only while it is on. The owner can
// look at it before.
func (a *App) sharedPage(w http.ResponseWriter, r *http.Request) {
	owner := a.signedIn(r)
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.settings.Share
	right := s != nil && subtle.ConstantTimeCompare([]byte(r.PathValue("link")), []byte(s.Link)) == 1
	if !right || !owner && (!s.On || a.settings.Trying) {
		http.NotFound(w, r)
		return
	}
	if age := now.Sub(a.shared.at); a.shared.page == nil || age < 0 || age > sharedLasts {
		v, err := a.sharedView(now)
		if err != nil {
			logs.Error("page", "could not make the page for others", err)
			http.Error(w, "This page does not work right now.", 500)
			return
		}
		a.shared = sharedCopy{v.html(), now}
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-store")
	w.Write(a.shared.page)
}

// sharedFont is under the same address, so a proxy can let through only /status/.
func sharedFont(w http.ResponseWriter, r *http.Request) {
	font, _ := fs.ReadFile(web.Files, "figtree.woff2")
	w.Header().Set("Content-Type", "font/woff2")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write(font)
}

// startShare makes the page with everything filled in. It is still off.
func (a *App) startShare(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settings.Share != nil {
		return done, nil
	}
	return done, a.change(func(s *model.Settings) error {
		s.Share = model.NewShare(s.Things)
		return nil
	})
}

func (a *App) changeShare(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		On      *bool
		Title   *string
		Things  *[]model.Shared
		Note    *string
		Until   int64
		NewLink bool
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settings.Share == nil {
		return nil, errGone
	}
	err := a.change(func(s *model.Settings) error {
		p := s.Share
		if in.Title != nil {
			p.Title = *in.Title
		}
		if in.Things != nil {
			p.Things = *in.Things
		}
		if in.Note != nil {
			p.Note, p.Until, p.Seen = *in.Note, in.Until, false
		}
		if in.NewLink {
			p.Link = model.NewLink()
		}
		if in.On != nil {
			p.On = *in.On
		}
		if p.On && len(p.Things) == 0 && (in.On != nil || in.Things != nil) {
			return bad("Pick at least one.")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.shared = sharedCopy{}
	a.tidyNote(time.Now())
	return done, nil
}

// tidyNote takes the note away when its time is over. The caller holds the lock.
func (a *App) tidyNote(now time.Time) {
	s := a.settings.Share
	if s == nil || s.Note == "" || s.Until == 0 {
		return
	}
	wrong := slices.ContainsFunc(s.Things, func(x model.Shared) bool {
		t, ok := a.settings.Thing(x.ID)
		row := SharedRow{Tone: "good"}
		if ok {
			a.sharedStatus(&row, t, nil, now)
		}
		return row.Tone == "bad" || row.Word == "Being worked on"
	})
	over := s.Until > 0 && now.Unix() >= s.Until || s.Until == model.NoteWorks && s.Seen && !wrong
	first := s.Until == model.NoteWorks && wrong && !s.Seen
	if !over && !first {
		return
	}
	err := a.change(func(s *model.Settings) error {
		if s.Share.Seen = true; over {
			s.Share.Note = ""
		}
		return nil
	})
	if err != nil {
		logs.Warn("page", "could not change the note on the page for others", err)
	}
	a.shared = sharedCopy{}
}
