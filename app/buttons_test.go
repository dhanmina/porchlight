package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

// note is one message in the pretend chat, as a person sees it.
type note struct {
	Text  string
	Keys  []model.Key
	Loud  bool // it made a sound when it came
	Reply int
}

func (n *note) key(do string) string {
	for _, k := range n.Keys {
		if strings.HasSuffix(k.Data, ":"+do) {
			return k.Data
		}
	}
	return ""
}

func (n *note) words() (out []string) {
	for _, k := range n.Keys {
		out = append(out, k.Text)
	}
	return out
}

// chat is a pretend Telegram with buttons.
type talk struct {
	mu      sync.Mutex
	notes   []*note
	presses []map[string]any
	answers []string
	asks    int
	refuse  int // getUpdates says no with this code
	next    int
	changes int
}

func (c *talk) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var in struct {
		Text    string
		ID      int  `json:"message_id"`
		Silent  bool `json:"disable_notification"`
		Offset  int
		Allowed []string `json:"allowed_updates"`
		Reply   struct {
			ID int `json:"message_id"`
		} `json:"reply_parameters"`
		Markup struct {
			Rows [][]struct {
				Text string
				Data string `json:"callback_data"`
			} `json:"inline_keyboard"`
		} `json:"reply_markup"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	var keys []model.Key
	for _, row := range in.Markup.Rows {
		if len(row[0].Data) > 64 || len(row) != 1 {
			panic("Telegram does not take that button: " + row[0].Data)
		}
		keys = append(keys, model.Key{Text: row[0].Text, Data: row[0].Data})
	}
	var result any = true
	switch method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]; method {
	case "sendMessage":
		c.notes = append(c.notes, &note{Text: in.Text, Keys: keys, Loud: !in.Silent, Reply: in.Reply.ID})
		result = map[string]int{"message_id": len(c.notes)}
	case "editMessageText":
		c.notes[in.ID-1].Text, c.notes[in.ID-1].Keys = in.Text, keys
		c.changes++
	case "answerCallbackQuery":
		c.answers = append(c.answers, in.Text)
	case "getUpdates":
		c.asks++
		if in.Allowed == nil || len(in.Allowed) != 0 {
			panic("a short list takes something from the other programs of this bot")
		}
		if c.refuse != 0 {
			w.WriteHeader(c.refuse)
			json.NewEncoder(w).Encode(map[string]any{"ok": false, "description": "Conflict: terminated by other getUpdates request"})
			return
		}
		c.presses = slices.DeleteFunc(c.presses, func(p map[string]any) bool { return p["update_id"].(int) < in.Offset })
		result = c.presses
		if c.presses == nil {
			result = []any{}
		}
	}
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
}

func (c *talk) press(data string, from int64, who string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next++
	c.presses = append(c.presses, map[string]any{"update_id": 1000 + c.next, "callback_query": map[string]any{
		"id": strconv.Itoa(c.next), "data": data, "from": map[string]any{"first_name": who}, "message": map[string]any{"message_id": 1, "chat": map[string]any{"id": from}}}})
}

func (c *talk) last() *note { return c.notes[len(c.notes)-1] }

func newChat(t *testing.T) (*house, *talk) {
	h := newHouse(t)
	c := &talk{}
	server := httptest.NewServer(c)
	t.Cleanup(server.Close)
	check.TelegramAPI = server.URL
	return h, c
}

// tap presses a button of the newest message and lets Porchlight hear it.
func (h *house) tap(c *talk, do string) string {
	h.t.Helper()
	data := c.last().key(do)
	if data == "" {
		h.t.Fatalf("no button %q in %q %v", do, c.last().Text, c.last().words())
	}
	c.press(data, 7, "Dhan")
	return h.listenOnce(c)
}

func (h *house) listenOnce(c *talk) string {
	was := len(c.answers)
	p, next, err := check.Presses(context.Background(), "1:x", h.app.ears.from, 0)
	if err != nil {
		h.t.Fatal(err)
	}
	h.app.ears.from = next
	for _, one := range p {
		if answer, ok := h.app.pressed(one, h.now); ok {
			c.answers = append(c.answers, answer)
		}
	}
	h.app.sendAll(context.Background(), h.now)
	return strings.Join(c.answers[was:], "|")
}

func same(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
}

func TestKnowAndUndo(t *testing.T) {
	h, c := newChat(t)
	h.fail["media"] = true
	h.pass(5 * time.Minute)
	first := c.last()
	same(t, strings.Join(first.words(), ","), "I know,Remind me in 1 hour,Remind me tomorrow")
	same(t, h.tap(c, "know"), "Okay, no more messages about it.")
	if !strings.HasSuffix(first.Text, "\n\nYou know about it.") || strings.Join(first.words(), "") != "Undo" {
		t.Fatal(first)
	}
	h.pass(30 * time.Hour)
	if len(c.notes) != 1 {
		t.Fatal("it wrote again:", c.last().Text)
	}
	same(t, h.tap(c, "undo"), "Okay, like before.")
	if strings.Contains(first.Text, "know") || len(first.Keys) != 3 {
		t.Fatal(first)
	}
	h.tap(c, "know")
	h.fail["media"] = false
	h.pass(10 * time.Minute)
	if len(c.notes) != 1 || !strings.HasPrefix(first.Text, "<b>media is working again</b>\nIt was down for") || len(first.Keys) != 0 || strings.Contains(first.Text, "know") {
		t.Fatal(first)
	}
	if !strings.Contains(first.Text, "from Sunday 12:00 PM to Monday 6:") {
		t.Fatal("which day?", first.Text)
	}
}

func TestReminderIn1Hour(t *testing.T) {
	h, c := newChat(t)
	h.fail["media"] = true
	h.pass(5 * time.Minute) // 12:05 PM
	same(t, h.tap(c, "hour"), "Okay, I will remind you at 1:05 PM.")
	first := c.last()
	if !strings.HasSuffix(first.Text, "\n\nNext reminder at 1:05 PM.") || strings.Join(first.words(), "") != "Undo" {
		t.Fatal(first)
	}
	h.pass(58 * time.Minute)
	if len(c.notes) != 1 {
		t.Fatal("too early, or the normal reminder came too")
	}
	h.pass(3 * time.Minute)
	if len(c.notes) != 2 || !c.last().Loud || c.last().Reply != 1 || !strings.HasPrefix(c.last().Text, "<b>media is still down</b>\nFor 1 hour") || len(c.last().Keys) != 3 {
		t.Fatalf("%+v", c.last())
	}
	if len(first.Keys) != 0 || strings.Contains(first.Text, "Next") {
		t.Fatal("only the newest message has buttons:", first)
	}
	h.pass(12 * time.Hour)
	if len(c.notes) != 2 {
		t.Fatal("nobody pressed, so it is quiet")
	}
	h.tap(c, "day") // it is after midnight now
	if !strings.HasSuffix(c.last().Text, "Next reminder at 9 AM.") || strings.Contains(first.Text, "Next") {
		t.Fatal(c.last().Text)
	}
	h.pass(10 * time.Hour)
	if len(c.notes) != 3 || len(c.notes[1].Keys) != 0 || strings.Contains(c.notes[1].Text, "Next") || len(c.last().Keys) != 3 {
		t.Fatalf("%d %+v", len(c.notes), c.notes[1])
	}
	h.fail["media"] = false
	h.pass(5 * time.Minute)
	if len(c.notes) != 3 || !strings.Contains(first.Text, "working again") || c.last().Text != "<b>media is working again</b>" || len(c.last().Keys) != 0 {
		t.Fatalf("%+v %+v", first, c.last())
	}
	if len(h.app.problems) != 0 {
		t.Fatal("not finished")
	}
}

func TestOverBeforeTheReminder(t *testing.T) {
	h, c := newChat(t)
	h.fail["media"] = true
	h.pass(5 * time.Minute)
	old := c.last().key("know")
	h.tap(c, "hour")
	h.fail["media"] = false
	h.pass(3 * time.Hour)
	if len(c.notes) != 1 || len(c.notes[0].Keys) != 0 {
		t.Fatal(c.last())
	}
	c.press(old, 7, "Dhan")
	same(t, h.listenOnce(c), "This is over already.")
	// Down once more is a new problem. The old button does nothing to it.
	h.fail["media"] = true
	h.pass(5 * time.Minute)
	c.press(old, 7, "Dhan")
	same(t, h.listenOnce(c), "This is over already.")
	if len(c.notes) != 2 || len(c.last().Keys) != 3 {
		t.Fatal(c.last())
	}
}

func TestRemindersAreNeverAtNight(t *testing.T) {
	h, c := newChat(t)
	h.app.settings.Quiet = model.QuietHours{On: true, From: 22, Until: 10}
	h.now = h.now.Add(9*time.Hour + 30*time.Minute) // 9:30 PM
	h.fail["media"] = true
	h.pass(5 * time.Minute)
	same(t, h.tap(c, "hour"), "Okay, I will remind you on Monday at 10 AM.")
	h.tap(c, "undo")
	same(t, h.tap(c, "day"), "Okay, I will remind you on Monday at 10 AM.")
	h.pass(12*time.Hour + 20*time.Minute)
	if len(c.notes) != 1 {
		t.Fatal("it is still quiet")
	}
	h.pass(10 * time.Minute)
	if len(c.notes) != 2 || !c.last().Loud {
		t.Fatal(len(c.notes))
	}
	// A quiet hour that somebody sets later counts too.
	h.tap(c, "hour")
	h.app.settings.Quiet.Until = 14
	h.pass(2 * time.Hour)
	if len(c.notes) != 2 {
		t.Fatal("it did not wait")
	}
}

func TestStrangersAndGroups(t *testing.T) {
	h, c := newChat(t)
	h.fail["media"] = true
	h.pass(5 * time.Minute)
	good := c.last().key("know")
	c.press(good, 8, "Stranger")
	for _, data := range []string{"", "p", "p:1", "x" + good, good + ":x", strings.Replace(good, ":know", ":drop", 1), "p:1::know", "p:1:00000000:know", strings.Repeat("p:", 5000)} {
		c.press(data, 7, "Dhan")
	}
	h.listenOnce(c)
	if h.app.problems[0].Handled(h.now) || len(c.last().Keys) != 3 {
		t.Fatal("a stranger changed something")
	}
	h.app.settings.Telegram.Chat = -100
	c.press(good, -100, "<b>Pia</b>"+strings.Repeat("x", 100))
	h.listenOnce(c)
	if !strings.Contains(c.last().Text, "&lt;b&gt;Pia&lt;/b&gt;xxx") || !strings.Contains(c.last().Text, "x… knows about it.") {
		t.Fatal(c.last().Text)
	}
}

func TestTookItOut(t *testing.T) {
	h, c := newChat(t)
	h.app.store.SaveDrive("media", model.Drive{ID: "d1", Name: "WD Red"})
	h.app.states["media"] = &State{}
	see := func(n int) {
		for range n {
			h.app.mu.Lock()
			st := h.app.state("media")
			st.Known, st.Drives = true, h.app.rememberDrives("media", nil)
			thing, _ := h.app.settings.Thing("media")
			h.app.judgeDrives(thing, st, h.now)
			h.app.mu.Unlock()
			h.now = h.now.Add(time.Minute)
		}
		h.app.sendAll(context.Background(), h.now)
	}
	see(5)
	same(t, strings.Join(c.last().words(), ","), "I know,I took it out,Remind me tomorrow")
	same(t, h.tap(c, "out"), "Okay, it is off the list. It comes back by itself when you plug it in.")
	see(5)
	if len(c.notes) != 1 || !strings.HasPrefix(c.last().Text, "<b>media: WD Red is not watched any more</b>") || len(c.last().Keys) != 0 {
		t.Fatal(len(c.notes), c.last())
	}
}

func TestAnotherProgramUsesTheBot(t *testing.T) {
	h, c := newChat(t)
	h.pass(time.Minute)
	h.app.hear(context.Background(), 0)
	if c.asks != 0 {
		t.Fatal("nothing is wrong, so there is nothing to ask")
	}
	h.fail["media"] = true
	h.pass(5 * time.Minute)
	c.refuse = 409
	if wait := h.app.hear(context.Background(), 0); wait != 5*time.Second || !h.app.buttonsOn() {
		t.Fatal("the first one can be from before a restart")
	}
	h.app.hear(context.Background(), 0)
	h.pass(time.Minute)
	if len(c.last().Keys) != 0 || !strings.Contains(c.last().Text, "media is down") || h.app.wayViews()["telegram"].(map[string]any)["shared"] != true {
		t.Fatal(c.last())
	}
	n := c.asks
	h.app.hear(context.Background(), 0)
	if c.asks != n {
		t.Fatal("it still takes messages from the other program")
	}
	h.fail["media"] = false
	h.pass(5 * time.Minute)
	if !strings.Contains(c.last().Text, "working again") {
		t.Fatal("messages must always arrive")
	}
}

func TestPressIsNotLostInARestart(t *testing.T) {
	h, c := newChat(t)
	h.fail["media"] = true
	h.pass(5 * time.Minute)
	c.press(c.last().key("know"), 7, "Dhan")
	h.start()
	h.app.hear(context.Background(), 0)
	h.app.sendAll(context.Background(), h.now)
	if !strings.Contains(c.last().Text, "You know about it.") || len(c.answers) != 1 {
		t.Fatal(c.last().Text, c.answers)
	}
	h.start() // and it stays
	if !h.app.problems[0].Known {
		t.Fatal("forgotten")
	}
}

func TestDomainAfterIKnow(t *testing.T) {
	h, c := newChat(t)
	h.app.settings.Things = h.app.settings.Things[3:]
	h.app.settings.Things[0].RunsOn = ""
	end := h.now.Add(25 * 24 * time.Hour)
	h.app.domains = map[string]check.Domain{"example.com": {Name: "example.com", End: end.Unix()}}
	for day := 25; day >= 0; day-- {
		h.now = end.Add(-time.Duration(day)*24*time.Hour + time.Hour)
		h.app.judgeDomains(h.now)
		h.app.sendAll(context.Background(), h.now)
		if day == 20 {
			same(t, h.tap(c, "know"), "Okay. I will only write again the day before it ends.")
		}
	}
	if len(c.notes) != 2 || !c.last().Loud || !strings.Contains(c.last().Text, "ends ") || len(c.notes[0].Keys) != 0 || strings.Contains(c.notes[0].Text, "know") {
		for _, n := range c.notes {
			t.Logf("%+v", n)
		}
		t.Fatal("one at the start and one at the end")
	}
}

func TestManyRemindersMakeOneSound(t *testing.T) {
	h, c := newChat(t)
	h.fail["pve"], h.fail["media"], h.fail["jelly"] = false, true, true
	h.fail["site"] = true
	h.pass(10 * time.Minute)
	if len(c.notes) != 2 {
		t.Fatal(len(c.notes))
	}
	for _, p := range h.app.problems {
		h.app.decide(p, "day", "", h.now)
	}
	h.pass(24 * time.Hour)
	loud := 0
	for _, n := range c.notes[2:] {
		if n.Loud {
			loud++
		}
	}
	if len(c.notes) != 4 || loud != 1 {
		t.Fatal(len(c.notes), loud)
	}
}

// Every kind of problem, with everything a person can press and everything that can happen
// after it. No line may have more messages than the rule allows.
func TestEveryMessageWithEveryButton(t *testing.T) {
	kinds := []model.Problem{
		{Name: "media", Kind: model.IsDown},
		{Name: "immich", Kind: model.IsDown, Side: model.Stopped},
		{Name: "immich", Kind: model.IsDown, Side: model.Loops},
		{Name: "immich", Kind: model.IsDown, Side: model.Sick},
		{Name: "media", Kind: model.IsHeat, Value: 84},
		{Name: "media: WD Red", Kind: model.IsHeat, Value: 58, Graph: model.AllDrives, Drives: []string{"a"}},
		{Name: "2 drives in media", Kind: model.IsHeat, Value: 58, Graph: model.AllDrives, Drives: []string{"a", "b"}, Details: []string{"WD Red: 58 °C", "Toshiba: 57 °C"}},
		{Name: "media", Kind: model.IsMemory, Value: 93},
		{Name: "media", Kind: model.IsCPU, Value: 95},
		{Name: "Website", Kind: model.IsSlow, Value: 1800, Limit: 200},
		{Name: "media", Kind: model.IsGraph, Why: "cpu", Side: "above", Limit: 80},
		{Name: "Porchlight", Kind: model.IsBlind},
		{Name: "media", Kind: model.IsDisk, Value: 92},
		{Name: "media: WD Red", Kind: model.IsDisk, Value: 92, Graph: model.AllDrives, Drives: []string{"a"}},
		{Name: "Porchlight", Kind: model.IsSpace, Value: 96},
		{Name: "Backups", Kind: model.IsBackup, Members: []string{"media"}, Details: []string{"The last one of media is from Dec 10, 3:00 AM."}},
		{Name: "Website", Kind: model.IsCert, Value: 13},
		{Name: "Website", Kind: model.IsCert, Value: 5},
		{Name: "Website", Kind: model.IsCert, Value: 1},
		{Name: "example.com", Kind: model.IsDomain, Value: 20, Limit: 21},
		{Name: "media: WD Red", Kind: model.IsGone, Graph: model.AllDrives, Drives: []string{"a"}},
		{Name: "media: WD Red", Kind: model.IsHealth, Side: model.Bad, Graph: "a", Drives: []string{"a"}, Details: []string{"It has 24 places that it cannot read.", "Copy your files from it, then replace it."}},
		{Name: "media: WD Red", Kind: model.IsHealth, Side: model.Failing, Graph: "a", Drives: []string{"a"}, Details: []string{"Copy your files from it today, then replace it."}},
		{Name: "media: Samsung 980", Kind: model.IsHealth, Side: model.Worn, Graph: "a", Drives: []string{"a"}, Details: []string{"It used 90% of its life. Plan a new one."}},
		{Name: "media: Samsung 980", Kind: model.IsHealth, Side: model.Used, Graph: "a", Drives: []string{"a"}, Details: []string{"It can go on working, but nobody knows how long. Keep a backup."}},
		{Name: "2 drives in media", Kind: model.IsGone, Graph: model.AllDrives, Drives: []string{"a", "b"}, Details: []string{"WD Red", "Toshiba"}},
	}
	var book strings.Builder
	lines := 0
	for _, quiet := range []bool{false, true} {
		for _, kind := range kinds {
			for _, do := range []string{"", "know", "hour", "day", "week", "undo"} {
				h, c := newChat(t)
				o, url := startOutside(t)
				h.app.secrets.Discord = "123/abcdefghijklmnopqrstuvwxyz"
				h.app.secrets.Ntfy = model.NtfyLink{Server: url, Topic: "porchlight-abc"}
				h.app.settings.Quiet = model.QuietHours{On: quiet, From: 22, Until: 7}
				p := kind
				p.Thing, p.Start = "media", h.now.Unix()
				h.app.openProblem(&p)
				run := func(long time.Duration) {
					for end := h.now.Add(long); h.now.Before(end); h.now = h.now.Add(15 * time.Minute) {
						h.app.sendAll(context.Background(), h.now)
					}
				}
				h.app.sendAll(context.Background(), h.now)
				first := c.last()
				show := func(what string, n *note) {
					if !quiet {
						fmt.Fprintf(&book, "%s\n%s\n", what, n.Text)
						for _, w := range n.words() {
							fmt.Fprintf(&book, "[ %s ]\n", w)
						}
						book.WriteString("\n")
					}
				}
				if do == "" {
					if !quiet {
						fmt.Fprintf(&book, "==================== %s %s\n", p.Kind, p.Side)
					}
					show("1. New", first)
				} else if do == "undo" {
					h.tap(c, "know")
					h.tap(c, "undo")
				} else if first.key(do) == "" {
					continue // this kind does not have that button
				} else {
					answer := h.tap(c, do)
					show("2. Pressed: "+do+" (\""+answer+"\")", first)
				}
				run(9 * 24 * time.Hour)
				lines++
				want := 0
				slow := !slices.Contains([]string{model.IsDown, model.IsCert, model.IsDomain, model.IsHeat, model.IsMemory, model.IsCPU, model.IsSlow, model.IsGraph, model.IsBlind}, p.Kind)
				switch {
				case do == "day" && slow:
					want = 2 // and a week after that
				case do == "hour" || do == "day" || do == "week":
					want = 1
				case do != "know" && p.Kind == model.IsDown:
					want = 1 // the reminder from Settings
				case do != "know" && slow:
					want = 2 // after a day, then after a week
				}
				if got := len(c.notes) - 1; got != want {
					t.Fatalf("%s %s pressed %q: %d reminders, want %d", p.Kind, p.Side, do, got, want)
				}
				if want == 1 {
					show("3. Reminder", c.last())
					if len(first.Keys) != 0 || len(c.last().Keys) != 3 && p.Kind != model.IsCert && p.Kind != model.IsDomain && p.Side != model.Failing {
						t.Fatal("the buttons are in the wrong place", p.Kind)
					}
				}
				new := 0
				for _, one := range o.sent() {
					if strings.HasPrefix(one, "POST /api") {
						new++
					}
				}
				if new != want+1 {
					t.Fatalf("Discord got %d messages for %s %q", new, p.Kind, do)
				}
				n := len(c.notes)
				h.app.mu.Lock()
				h.app.endProblem(&p, h.now)
				h.app.mu.Unlock()
				run(10 * time.Minute)
				if len(c.notes) != n || !p.Told {
					t.Fatal("the end must only change what is there", p.Kind, do, len(c.notes), n)
				}
				if do == "" {
					show("4. Over", first)
				}
				for _, one := range c.notes {
					if len(one.Keys) != 0 || strings.Contains(one.Text, "Next reminder") || strings.Contains(one.Text, "You know") || want < 2 && strings.Contains(one.Text, "still") {
						t.Fatalf("left behind after %s %q: %+v", p.Kind, do, one)
					}
				}
			}
		}
	}
	t.Log(lines, "combinations")
	if file := os.Getenv("MESSAGES"); file != "" {
		os.WriteFile(file, []byte(book.String()), 0o644)
	}
}
