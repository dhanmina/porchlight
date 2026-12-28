package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/backup"
	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

// chat is a pretend Telegram and Discord that keeps the files.
type chat struct {
	mu    sync.Mutex
	files map[string][][]byte
	words []string
	code  map[string]int // what each says instead of yes
	hold  chan struct{}  // Telegram waits for this
}

func startChat(t *testing.T) *chat {
	c := &chat{files: map[string][][]byte{}, code: map[string]int{}}
	server := httptest.NewServer(c)
	oldT, oldD := check.TelegramAPI, check.DiscordAPI
	check.TelegramAPI, check.DiscordAPI = server.URL, server.URL
	t.Cleanup(func() { server.Close(); check.TelegramAPI, check.DiscordAPI = oldT, oldD })
	return c
}

func (c *chat) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	way := model.Telegram
	if strings.Contains(r.URL.Path, "webhooks") {
		way = model.Discord
	}
	parts, err := r.MultipartReader()
	if err != nil {
		w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
		return
	}
	var file []byte
	words := ""
	for {
		part, err := parts.NextPart()
		if err != nil {
			break
		}
		data, _ := io.ReadAll(part)
		if part.FileName() != "" {
			file, words = data, words+part.FileName()+"\n"
		} else {
			words += string(data) + "\n"
		}
	}
	if way == model.Telegram && c.hold != nil {
		<-c.hold
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if code := c.code[way]; code != 0 {
		w.WriteHeader(code)
		w.Write([]byte(`{"ok":false,"description":"no"}`))
		return
	}
	c.files[way], c.words = append(c.files[way], file), append(c.words, words)
	fmt.Fprintf(w, `{"ok":true,"result":{"document":{"file_size":%d}},"attachments":[{"size":%d}]}`, len(file), len(file))
}

func (c *chat) count(way string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.files[way])
}

const strongWord = "blue mango tree 12 lamp"

// readyHouse has a password and two ways, and nothing is turned on yet.
func readyHouse(t *testing.T) (*house, *chat, *browser) {
	h := newHouse(t)
	c := startChat(t)
	h.app.secrets.Discord = "123/key"
	h.app.settings.Things = append(h.app.settings.Things, model.Thing{ID: "here", Name: "My Média box", Kind: model.KindHere})
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": strongWord, "zone": "Asia/Manila"}, 200)
	return h, c, b
}

func (b *browser) turnOn(ways ...string) {
	b.t.Helper()
	b.call("PUT", "/api/backup/auto", map[string]any{"password": strongWord, "to": ways, "every": "week", "day": 1, "hour": 3}, 200)
}

func opens(t *testing.T, file []byte, password string) error {
	t.Helper()
	open, err := backup.Open(bytes.NewReader(file), password)
	if err != nil {
		return err
	}
	_, err = backup.Unpack(open, t.TempDir())
	return err
}

func TestWeeklyBackup(t *testing.T) {
	h, c, b := readyHouse(t)
	a, ctx := h.app, context.Background()
	b.call("PUT", "/api/backup/auto", map[string]any{"password": "wrong", "to": []string{"telegram"}, "every": "week", "day": 1, "hour": 3}, 400)
	b.call("PUT", "/api/backup/auto", map[string]any{"password": strongWord, "to": []string{"ntfy"}, "every": "week", "day": 1, "hour": 3}, 400)
	b.call("PUT", "/api/backup/auto", map[string]any{"password": strongWord, "to": []string{"email"}, "every": "week", "day": 1, "hour": 3}, 400)
	b.call("PUT", "/api/backup/auto", map[string]any{"password": strongWord, "to": []string{"telegram"}, "every": "day"}, 400)
	if a.settings.AutoBackup != nil || a.secrets.BackupKey != nil {
		t.Fatal("a mistake turned it on")
	}
	b.turnOn("telegram", "discord")
	now := time.Now()
	a.backupRound(ctx, now)
	if c.count("telegram") != 1 || c.count("discord") != 1 {
		t.Fatal(c.words, a.settings.AutoBackup)
	}
	if !strings.Contains(c.words[0], "porchlight-my-m-dia-box-") || !strings.Contains(c.words[0], "Weekly backup of My Média box") {
		t.Fatal(c.words[0])
	}
	if err := opens(t, c.files["telegram"][0], strongWord); err != nil {
		t.Fatal(err)
	}
	if err := opens(t, c.files["telegram"][0], "blue mango tree 13 lamp"); err == nil {
		t.Fatal("any password opens it")
	}
	if a.settings.SavedAt != now.Unix() {
		t.Fatal("it does not count as a backup")
	}
	// Not again before a week is over, and then once, at night.
	a.backupRound(ctx, now.Add(20*time.Hour))
	if c.count("telegram") != 1 {
		t.Fatal("too early")
	}
	for at := now; at.Before(now.AddDate(0, 0, 15)); at = at.Add(20 * time.Minute) {
		a.backupRound(ctx, at)
	}
	if n := c.count("telegram"); n != 3 {
		t.Fatal(n)
	}
	if sent := time.Unix(a.settings.AutoBackup.Sent["telegram"].At, 0).In(a.settings.Location()); sent.Hour() < 2 || sent.Hour() > 4 {
		t.Fatal(sent)
	}
	if left, _ := filepath.Glob(filepath.Join(h.dir, backup.Unfinished+"*")); len(left) != 0 {
		t.Fatal(left)
	}
	// The page and the file never have the key.
	if page := b.call("GET", "/api/state", nil, 200); strings.Contains(strings.ToLower(page), "backupkey") {
		t.Fatal("the page has the key")
	}
	open, _ := backup.Open(bytes.NewReader(c.files["discord"][0]), strongWord)
	dir := t.TempDir()
	backup.Unpack(open, dir)
	if text, _ := os.ReadFile(filepath.Join(dir, "secrets.json")); strings.Contains(string(text), "backupKey") || !strings.Contains(string(text), "123/key") {
		t.Fatal(string(text))
	}
	b.call("DELETE", "/api/backup/auto", nil, 200)
	for _, name := range []string{"secrets.json", "secrets.json.spare"} {
		if text, _ := os.ReadFile(filepath.Join(h.dir, name)); strings.Contains(string(text), "backupKey") {
			t.Fatal("the key stays in", name)
		}
	}
	b.call("POST", "/api/backup/auto/now", nil, 404)
}

func TestWeeklyBackupFails(t *testing.T) {
	h, c, b := readyHouse(t)
	a, ctx := h.app, context.Background()
	c.code["discord"] = 403
	b.turnOn("telegram", "discord")
	now := time.Now()
	a.backupRound(ctx, now)
	a.backupRound(ctx, now.Add(2*time.Hour))
	view := a.backupView(now)
	if c.count("telegram") != 1 || len(view.Fails) != 1 || view.Fails[0] != "discord" {
		t.Fatal(c.count("telegram"), view)
	}
	c.code["discord"] = 0
	a.backupRound(ctx, now.Add(25*time.Hour))
	if c.count("discord") != 1 || c.count("telegram") != 1 || len(a.backupView(now).Fails) != 0 {
		t.Fatal(c.files, a.settings.AutoBackup.Sent["discord"])
	}
	// No internet: every hour, and the Overview is calm for three days.
	check.TelegramAPI = "http://127.0.0.1:1"
	b.call("POST", "/api/backup/auto/now", nil, 200)
	a.backupRound(ctx, now)
	if sent := a.settings.AutoBackup.Sent["telegram"]; sent.Error == "" || sent.Refuse || sent.At == 0 || sent.Retry != now.Add(time.Hour).Unix() {
		t.Fatal(sent)
	}
	if fails := a.backupView(now.Add(70 * time.Hour)).Fails; len(fails) != 0 {
		t.Fatal(fails)
	}
	if fails := a.backupView(now.Add(80 * time.Hour)).Fails; len(fails) != 1 {
		t.Fatal(fails)
	}
	// A way that goes away takes its errors with it.
	b.call("DELETE", "/api/ways/telegram", nil, 200)
	b.call("DELETE", "/api/ways/discord", nil, 200)
	if auto := a.settings.AutoBackup; len(auto.To) != 0 || len(auto.Sent) != 0 || a.backupView(now).Stops != "where" {
		t.Fatal(auto)
	}
	a.backupRound(ctx, now)
}

func TestBackupAndPasswords(t *testing.T) {
	h, c, b := readyHouse(t)
	a, ctx := h.app, context.Background()
	b.turnOn("telegram")
	a.backupRound(ctx, time.Now())
	// A new password sends a fresh file.
	next := "seven green ladders at noon"
	b.call("POST", "/api/password", map[string]string{"old": strongWord, "new": next}, 200)
	a.backupRound(ctx, time.Now())
	if files := c.files["telegram"]; len(files) != 2 || opens(t, files[1], next) != nil || opens(t, files[1], strongWord) == nil {
		t.Fatal(len(files))
	}
	// Changed while a file is on its way: the newest one still opens with the password of now.
	c.hold = make(chan struct{})
	b.call("POST", "/api/backup/auto/now", nil, 200)
	ended := make(chan struct{})
	go func() { a.backupRound(ctx, time.Now()); close(ended) }()
	time.Sleep(time.Second)
	b.call("POST", "/api/password", map[string]string{"old": next, "new": strongWord}, 200)
	close(c.hold)
	<-ended
	a.backupRound(ctx, time.Now())
	if files := c.files["telegram"]; len(files) != 4 || opens(t, files[3], strongWord) != nil {
		t.Fatal(len(files))
	}
	// One that is only good goes on. To turn it on, the owner has to say yes to that.
	b.call("POST", "/api/password", map[string]string{"old": strongWord, "new": "lampshade77"}, 200)
	if a.secrets.BackupKey == nil || a.backupView(time.Now()).Stops != "" {
		t.Fatal("it stops with a good password")
	}
	b.call("DELETE", "/api/backup/auto", nil, 200)
	in := map[string]any{"password": "lampshade77", "to": []string{"telegram"}, "every": "week", "day": 1, "hour": 3}
	if text := b.call("PUT", "/api/backup/auto", in, 200); !strings.Contains(text, "good") || a.settings.AutoBackup != nil {
		t.Fatal(text)
	}
	in["anyway"] = true
	if b.call("PUT", "/api/backup/auto", in, 200); a.secrets.BackupKey == nil {
		t.Fatal("yes is yes")
	}
	// An old and weak one never works, also not with yes.
	a.typedPassword("password1", true)
	if a.secrets.BackupKey != nil && !a.settings.AutoBackup.Weak || a.backupView(time.Now()).Stops != "weak" {
		t.Fatal("it goes on with a password that is easy to guess")
	}
	// From the Terminal nobody tells us the password, so it waits for the next sign in.
	hash, _ := hashPassword(next)
	os.WriteFile(a.files.NewPasswordFile(), []byte(hash), 0o600)
	b.call("POST", "/api/login", map[string]string{"password": next}, 200)
	if a.secrets.BackupKey == nil || a.backupView(time.Now()).Stops != "" {
		t.Fatal("it does not go on")
	}
	a.backupRound(ctx, time.Now())
	if files := c.files["telegram"]; len(files) != 5 || opens(t, files[4], next) != nil {
		t.Fatal(len(files))
	}
}

// The message explains only what is new, and the page tells before a file gets too big.
func TestBackupWordsAndRoom(t *testing.T) {
	h, c, b := readyHouse(t)
	a, ctx := h.app, context.Background()
	if text := b.call("GET", "/api/backup/size", nil, 200); a.whole < 500 || !strings.Contains(text, fmt.Sprint(a.whole)) {
		t.Fatal(text)
	}
	send := func() string {
		b.call("POST", "/api/backup/auto/now", nil, 200)
		a.backupRound(ctx, time.Now())
		return c.words[len(c.words)-1]
	}
	b.turnOn("discord")
	a.backupRound(ctx, time.Now())
	if words := c.words[0]; !strings.Contains(words, "Open a backup") || !strings.Contains(words, ".porch") {
		t.Fatal(words)
	}
	if words := send(); strings.Contains(words, "Open a backup") || !strings.Contains(words, "Weekly backup") {
		t.Fatal("it says the same every week:", words)
	}
	b.call("POST", "/api/password", map[string]string{"old": strongWord, "new": "seven green ladders at noon"}, 200)
	a.backupRound(ctx, time.Now())
	if words := c.words[len(c.words)-1]; !strings.Contains(words, "your new password") {
		t.Fatal(words)
	}
	if words := send(); strings.Contains(words, "new password") {
		t.Fatal(words)
	}
	auto := a.settings.AutoBackup
	if v := a.backupView(time.Now()); v.Size != auto.Whole || auto.Whole == 0 || len(v.Tight) != 0 {
		t.Fatal(v)
	}
	auto.Whole = auto.Sent["discord"].Most * 95 / 100
	if v := a.backupView(time.Now()); len(v.Tight) != 1 {
		t.Fatal(v)
	}
	b.call("POST", "/api/backup/auto/okay", nil, 200)
	if v := a.backupView(time.Now()); len(v.Tight) != 0 {
		t.Fatal(v)
	}
	if send(); a.settings.AutoBackup.Sent["discord"].Told {
		t.Fatal("it fits again, so next time it has to say it again")
	}
	a.settings.AutoBackup.Every, a.settings.AutoBackup.Sent["discord"].Less = model.EveryMonth, store.OnlyHour
	first, second := a.backupWords("discord", store.NoGraphs), a.backupWords("discord", store.OnlyHour)
	if !strings.HasSuffix(first.Title, ", without the graphs") || !strings.HasPrefix(first.Title, "Monthly") || len(first.Lines) != 1 || len(second.Lines) != 0 {
		t.Fatal(first, second)
	}
}

func TestSmallerFiles(t *testing.T) {
	h, c, b := readyHouse(t)
	a := h.app
	h.pass(3 * time.Hour)
	if err := a.store.Squeeze(h.now, 365); err != nil {
		t.Fatal(err)
	}
	count := func(less int) (rows map[string]int) {
		dir := t.TempDir()
		if err := a.store.CopyTo(filepath.Join(dir, "history.db"), less); err != nil {
			t.Fatal(err)
		}
		if err := store.IsWhole(filepath.Join(dir, "history.db")); err != nil {
			t.Fatal(err)
		}
		s, repaired, err := store.Open(dir)
		if err != nil || repaired != "" {
			t.Fatal(repaired, err)
		}
		defer s.Close()
		rows = map[string]int{}
		for name, query := range map[string]string{"small": "SELECT count(*) FROM history WHERE step < 3600", "hours": "SELECT count(*) FROM history WHERE step = 3600", "outages": "SELECT count(*) FROM outage"} {
			var n int
			if err := s.DB.QueryRow(query).Scan(&n); err != nil {
				t.Fatal(err)
			}
			rows[name] = n
		}
		return rows
	}
	a.store.StartOutage("media", h.now)
	whole, hours, none := count(store.Whole), count(store.OnlyHour), count(store.NoGraphs)
	if whole["small"] == 0 || whole["hours"] == 0 || hours["small"] != 0 || hours["hours"] != whole["hours"] || none["hours"] != 0 || none["outages"] != 1 {
		t.Fatal(whole, hours, none)
	}
	// Discord takes nothing, whatever the size. Telegram gets the whole file only once.
	c.code["discord"] = 413
	b.turnOn("telegram", "discord")
	a.backupRound(context.Background(), time.Now())
	sent := a.settings.AutoBackup.Sent
	if c.count("telegram") != 1 || sent["telegram"].Less != store.Whole || !sent["discord"].Refuse || sent["discord"].Error == "" {
		t.Fatal(c.count("telegram"), sent["telegram"], sent["discord"])
	}
}

func TestNextBackup(t *testing.T) {
	zone, _ := time.LoadLocation("Europe/Amsterdam")
	at := func(text string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", text, zone)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, one := range []struct {
		every           string
		day             int
		last, now, want string
	}{
		{"week", 1, "2026-12-28 12:06", "2026-12-28 12:07", "2027-01-04 03:15"},
		{"week", 7, "2026-12-28 12:06", "2026-12-28 12:07", "2027-01-03 03:15"},
		{"week", 2, "2026-12-28 22:00", "2026-12-28 22:07", "2027-01-05 03:15"}, // tomorrow is too soon
		{"week", 1, "2027-01-02 12:00", "2027-01-02 12:01", "2027-01-04 03:15"}, // sent by hand, the day stays
		{"week", 7, "2027-03-21 03:15", "2027-03-22 02:45", "2027-03-28 03:15"}, // summer time begins that night
		{"month", 28, "2027-01-28 03:15", "2027-02-01 00:00", "2027-02-28 03:15"},
		{"month", 1, "2026-12-28 02:45", "2027-01-01 00:00", "2027-01-01 03:15"},
		{"week", 1, "2027-05-01 02:45", "2026-12-28 22:11", "2026-12-28 22:11"}, // the clock was wrong
	} {
		b := model.AutoBackup{Every: one.every, Day: one.day, Hour: 3, Sent: map[string]*model.SentBackup{"telegram": {At: at(one.last).Unix()}}}
		if got := b.Next("telegram", 15, at(one.now)); !got.Equal(at(one.want)) {
			t.Errorf("%+v: got %v", one, got)
		}
	}
}

func TestTryingAndMoving(t *testing.T) {
	h, c, b := readyHouse(t)
	a, ctx := h.app, context.Background()
	b.turnOn("telegram")
	a.settings.Things = append(a.settings.Things, model.Thing{ID: "nas", Name: "nas", Kind: model.KindScript}, model.Thing{ID: "old", Name: "old", Kind: model.KindScript})
	a.secrets.Reports["nas"], a.secrets.Reports["old"] = "nas-key", "old-key"
	a.reports["nas"] = Report{At: time.Now()}
	a.secrets.WatchKey = "watch-key"
	a.secrets.Watchers = map[string]int64{"router": time.Now().Unix(), "gone": 5}
	a.backupRound(ctx, time.Now())
	file := c.files["telegram"][0]

	dir := t.TempDir()
	start := func() (*App, *browser) {
		app, err := newApp(dir)
		if err != nil {
			t.Fatal(err)
		}
		return app, openBrowser(t, app)
	}
	n, p := start()
	var found struct{ ID string }
	json.Unmarshal([]byte(p.restore(strongWord, file, 200)), &found)
	p.call("POST", "/api/restore/use", map[string]string{"id": found.ID}, 200)
	n.store.Close()
	if ok, err := backup.Take(dir); !ok || err != nil {
		t.Fatal(ok, err)
	}
	n, p = start()
	defer func() { n.store.Close() }()
	p.call("POST", "/api/login", map[string]string{"password": strongWord}, 200)
	if m := n.settings.Move; !n.settings.Restored.New || m == nil || fmt.Sprint(m.Scripts, m.Watchers) != "[nas] [router]" {
		t.Fatal(n.settings.Restored, m)
	}
	now := time.Now()
	if n.secrets.BackupKey == nil || n.backupStops(now) != "wait" || n.backupStops(now.Add(2*time.Hour)) != "" {
		t.Fatal("it has to go on by itself after an hour")
	}
	// Only trying: silent for ever, and the servers stay with the real one.
	p.call("POST", "/api/move", map[string]string{"answer": "trying"}, 200)
	later := now.AddDate(0, 1, 0)
	if !n.holds(later) || n.backupStops(later) != "trying" || len(n.tellAll(ctx, firstTest, nil)) != 0 || n.backupView(later).Old {
		t.Fatal("it is not silent")
	}
	p.call("POST", "/api/things/nas/script", nil, 400)
	p.call("POST", "/api/backup/auto/now", nil, 400)
	p.call("POST", "/api/move", map[string]string{"answer": "messages"}, 404)
	p.call("PATCH", "/api/settings", map[string]any{"trying": false, "autoBackup": nil, "move": nil}, 200)
	if !n.settings.Trying || n.settings.AutoBackup == nil || n.settings.Move == nil {
		t.Fatal("the page changed what it must not")
	}
	// A backup of it is a normal one.
	paths, forget, err := n.packBackup(now, store.Whole)
	if err != nil {
		t.Fatal(err)
	}
	copied, _, _, err := model.Files{Dir: filepath.Dir(paths["settings.json"])}.Load()
	forget()
	if err != nil || copied.Trying {
		t.Fatal(err, copied.Trying)
	}
	p.call("POST", "/api/move", map[string]string{"answer": "real"}, 200)
	if !n.holds(now.Add(30*time.Minute)) || n.holds(now.Add(2*time.Hour)) {
		t.Fatal("messages wait one hour")
	}
	// Whoever finds the new one leaves the list.
	report, _ := http.NewRequest("POST", p.base+"/api/report", strings.NewReader(`{"script":5,"cpu":5}`))
	report.Header.Set("Authorization", "Bearer nas-key")
	if res, err := http.DefaultClient.Do(report); err != nil || res.StatusCode != 200 {
		t.Fatal(res, err)
	}
	p.call("GET", "/healthz?watch=router&key=watch-key", nil, 200)
	if m := n.settings.Move; len(m.Scripts)+len(m.Watchers) != 0 {
		t.Fatal(m)
	}
	p.call("POST", "/api/move", map[string]string{"answer": "messages"}, 200)
	p.call("POST", "/api/move", map[string]string{"answer": "off"}, 200)
	p.call("POST", "/api/move", map[string]string{"answer": "done"}, 200)
	p.call("POST", "/api/move", map[string]string{"answer": "done"}, 404)
	if n.settings.Move != nil || n.holds(time.Now()) {
		t.Fatal("it is not over")
	}
}

func TestOldBackupIsSaid(t *testing.T) {
	h, _, b := readyHouse(t)
	a, now := h.app, time.Now()
	if a.backupView(now).Old || !a.backupView(now.AddDate(0, 0, 40)).Old {
		t.Fatal("30 days after the install")
	}
	a.settings.SavedAt = now.AddDate(0, 0, 20).Unix()
	if a.backupView(now.AddDate(0, 0, 40)).Old {
		t.Fatal("there is a new one")
	}
	a.settings.SavedAt = 0
	b.call("PATCH", "/api/settings", map[string]any{"noAskSave": true}, 200)
	if a.backupView(now.AddDate(0, 0, 40)).Old {
		t.Fatal("it asks again")
	}
}
