package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

// What helps to find a mistake in Porchlight itself: does it use more and more, why did it
// stop, and one text that somebody can send without private things in it.

// body is how much Porchlight uses at one moment.
type body struct {
	memory float64 // megabytes that are really in use
	files  int
	parts  int // things that it does at the same time
}

func feel() body {
	one := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(one)
	files, _ := os.ReadDir("/proc/self/fd")
	return body{float64(one[0].Value.Uint64()) / (1 << 20), len(files), runtime.NumGoroutine()}
}

func (b body) String() string {
	return fmt.Sprintf("%.0f MB of memory, %d open files, %d parts at work", b.memory, b.files, b.parts)
}

const leakHours = 24

// leaks tells what only went up for a whole day and is at least twice as much now.
func leaks(day []body) string {
	if len(day) < leakHours {
		return ""
	}
	first, last := day[0], day[len(day)-1]
	for _, one := range []struct {
		name  string
		of    func(b body) float64
		least float64
	}{
		{"memory", func(b body) float64 { return b.memory }, 30},
		{"open files", func(b body) float64 { return float64(b.files) }, 50},
		{"parts at work", func(b body) float64 { return float64(b.parts) }, 50},
	} {
		up := slices.IsSortedFunc(day, func(x, y body) int { // a bit less now and then is still up
			switch d := one.of(x) - one.of(y); {
			case d > one.of(x)*0.05:
				return 1
			case d < 0:
				return -1
			}
			return 0
		})
		if up && one.of(last) > 2*one.of(first) && one.of(last)-one.of(first) > one.least {
			return one.name
		}
	}
	return ""
}

func lookForLeaks(ctx context.Context) {
	day := []body{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
		day = append(day, feel())
		if what := leaks(day); what != "" {
			logs.Warn("leak", fmt.Sprintf("%s only went up for a day, from %v to %v", what, day[0], day[len(day)-1]), nil)
			day = day[:0]
		} else if len(day) >= leakHours {
			logs.Info("daily", day[len(day)-1].String())
			day = slices.Delete(day, 0, len(day)-leakHours+1)
		}
	}
}

// anyAddress is an IPv4 address, an IPv6 address or an email address.
var anyAddress = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}\b|(?i:\b(?:[0-9a-f]{1,4}:){3,7}[0-9a-f:]*)|[\w.+-]+@[\w-]+\.[\w.]+`)

const crashFile = "crash.txt"

// keepCrash writes the reason of a crash to a file, because after the restart nobody sees it.
func keepCrash(dir string) (crashed bool) {
	path := filepath.Join(dir, crashFile)
	if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
		crashed = true
		logs.Error("start", "Porchlight crashed the last time. "+firstLine(string(data)), nil)
		if err := os.Rename(path, path+".last"); err != nil {
			logs.Warn("start", "could not keep the reason of the crash", err)
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err == nil {
		err = errors.Join(debug.SetCrashOutput(file, debug.CrashOptions{}), file.Close())
	}
	if err != nil {
		logs.Warn("start", "a crash would not be remembered", err)
	}
	return crashed
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

// details is what somebody needs to find a mistake. Names and addresses stay here.
func (a *App) details(w http.ResponseWriter, r *http.Request) (any, error) {
	lines := logs.Last(60)
	crash := ""
	if data, err := os.ReadFile(filepath.Join(a.files.Dir, crashFile+".last")); err == nil {
		crash = string(data[:min(len(data), 4000)])
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	kinds := map[string]int{}
	for _, t := range a.settings.Things {
		kinds[t.Kind]++
	}
	var b strings.Builder
	say := func(name string, value any) { fmt.Fprintf(&b, "%s: %v\n", name, value) }
	say("Porchlight", Version)
	say("This version", a.countWords(time.Now()))
	say("System", runtime.GOOS+" "+runtime.GOARCH)
	say("Runs since", started.UTC().Format("2006-01-02 15:04")+" UTC")
	say("Uses", feel())
	say("History", fmt.Sprintf("%d MB with its copies, %d days", a.store.WholeSize()>>20, a.settings.Keep))
	say("Checks every", fmt.Sprintf("%d s, last one %d s ago", a.settings.Often, int(time.Since(a.checked).Seconds())))
	for _, kind := range slices.Sorted(maps.Keys(kinds)) {
		say("Things, "+kind, kinds[kind])
	}
	say("Messages", strings.Join(a.connected(), ", "))
	say("Problems now", len(a.problems))
	say("Helper for updates", a.secrets.Helper != 0)
	b.WriteString("\nLast lines of the log\n" + a.withoutNames(strings.Join(lines, "\n")) + "\n")
	if crash != "" {
		b.WriteString("\nThe last crash\n" + a.withoutNames(crash) + "\n")
	}
	return map[string]string{"text": b.String()}, nil
}

// withoutNames writes "thing 3" in place of what the owner calls it, and hides addresses.
func (a *App) withoutNames(text string) string {
	type pair struct{ old, new string }
	var pairs []pair
	add := func(old, new string) {
		if len(old) > 2 {
			pairs = append(pairs, pair{old, new})
		}
	}
	for i, t := range a.settings.Things {
		if t.ID == model.InternetID {
			continue
		}
		name := fmt.Sprintf("thing %d", i+1)
		add(t.Address, "address of "+name)
		add(check.HostOf(t), "address of "+name)
		add(t.Name, name)
		for _, d := range a.state(t.ID).Drives {
			add(d.Name, "a drive")
		}
	}
	add(a.settings.Proxmox.Address, "address of Proxmox")
	add(a.settings.Telegram.Bot, "the bot")
	add(a.secrets.Email.From, "the email address")
	add(a.secrets.Email.To, "the email address")
	add(a.secrets.Email.User, "the email name")
	slices.SortFunc(pairs, func(x, y pair) int { return len(y.old) - len(x.old) }) // the longest first
	words := make([]string, 0, 2*len(pairs))
	for _, p := range pairs {
		words = append(words, p.old, p.new)
	}
	text = strings.NewReplacer(words...).Replace(text)
	return anyAddress.ReplaceAllString(text, "(address)")
}
