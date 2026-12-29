// Package app decides what is wrong and tells the owner. It also answers the page.
package app

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/dhanmina/porchlight/backup"
	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

// App holds everything that is alive while Porchlight works.
type App struct {
	mu       sync.Mutex
	files    model.Files
	settings model.Settings
	secrets  model.Secrets
	store    *store.Store
	known    bool // it was used before, so a missing password is not a new start
	pairing  pairing

	states   map[string]*State
	problems []*model.Problem // open, or ended but not told yet
	over     map[string]time.Time
	reports  map[string]Report
	checked  time.Time
	copied   string // day of the last nightly copy
	ways     map[string]*WayState
	update   Update
	looking  sync.Mutex    // one look for a new version at a time
	guests   []check.Guest // what Proxmox had the last time
	flows    map[string][]flow
	backups  Backups
	ips      map[string][]string     // server, its addresses
	names    map[string]string       // name of a host, its address
	domains  map[string]check.Domain // host of a website, its name
	docker   Containers
	hot      map[string]bool // servers that had a temperature
	peek     time.Time       // until then the owner looks at the list of containers
	hears    bool            // the helper is new enough to tell about containers
	here     check.Here

	ears        ears
	health      map[string]map[string]*model.Record // a thing, and its drives
	askedHealth map[string]time.Time                // when its script was asked for that
	hurry       chan struct{}                       // check again now
	tell        chan struct{}                       // messages may be waiting
	closing     chan struct{}                       // Porchlight stops
	order       chan struct{}                       // the helper has something to do
	restart     chan struct{}                       // a restored backup is ready
	link        backupLink                          // a download that waits
	waiting     waiting                             // a checked backup that waits for a yes
	restoring   sync.Mutex                          // one backup at a time
	replacing   bool                                // everything here goes away in a moment
	before      *backup.Kept                        // what was here before the last restore
	news        chan struct{}                       // Docker said something
	backupNow   chan struct{}                       // a backup by itself may be due
	sending     bool                                // it is on its way
	counting    sync.Mutex                          // one at a time finds out how big a backup is
	whole       int64                               // and this is the answer
	around      chan struct{}                       // a new Porchlight has to look around
	tries       guesses                             // of the password
	crowd       guesses                             // all that come through the same proxy
	tickets     map[string]*ticket                  // the password was right, now the code
	trySecond   *model.Second                       // the owner is turning on the code at sign-in
	tryUntil    time.Time
	shared      sharedCopy    // the page for other people
	posting     sync.Mutex    // one at a time sends the letters
	learn       chan struct{} // Proxmox may know something new
	waking      time.Time     // until then, what did not work yet may still be starting
	away        away          // the time before the start
}

// wakes is how long things may take to start after the whole server started.
const wakes = 5 * time.Minute

// wakingUntil is empty when the server runs for a while already.
func wakingUntil(uptime time.Duration, now time.Time) time.Time {
	if uptime <= 0 || uptime >= wakes {
		return time.Time{}
	}
	return now.Add(wakes - uptime)
}

// State is what we know about one thing right now.
type State struct {
	Known     bool
	Worked    bool      // at least once since Porchlight started
	Unknown   bool      // nobody could tell this time
	Unsure    time.Time // since when nobody can tell
	Off       bool      // turned off in Proxmox
	Why       string
	How       string // how a container is down
	FirstFail time.Time
	Fails     int
	Down      bool
	Asleep    bool // paused, and it does not answer
	BackAt    time.Time
	MS        *float64
	Recent    []sample // answer times of the last ten minutes
	CertEnd   int64
	model.Numbers
}

// sample is one answer time.
type sample struct {
	at time.Time
	ms float64
}

func newApp(dir string) (*App, error) {
	files := model.Files{Dir: dir}
	settings, secrets, known, err := files.Load()
	if err != nil {
		return nil, err
	}
	history, repaired, err := store.Open(dir)
	if err != nil {
		return nil, err
	}
	a := &App{
		files: files, settings: settings, secrets: secrets, store: history,
		states: map[string]*State{}, over: map[string]time.Time{}, reports: map[string]Report{},
		hurry: make(chan struct{}, 1), tell: make(chan struct{}, 1), learn: make(chan struct{}, 1), order: make(chan struct{}, 1), closing: make(chan struct{}),
		crowd: guesses{most: 60}, tickets: map[string]*ticket{},
		ways: map[string]*WayState{}, ips: map[string][]string{}, names: map[string]string{}, known: known,
		askedHealth: map[string]time.Time{}, domains: map[string]check.Domain{}, here: check.Here{Dir: dir}, news: make(chan struct{}, 1), restart: make(chan struct{}, 1), backupNow: make(chan struct{}, 1), around: make(chan struct{}, 1),
	}
	if err := a.takeNewPassword(); err != nil {
		return nil, err
	}
	if auto := a.settings.AutoBackup; auto != nil && a.secrets.BackupKey == nil {
		auto.Weak = false // v1.15 said it about good ones too, so ask for the password again
	}
	if repaired != "" {
		logs.Error("history", repaired, nil)
		history.AddNote(model.InternetID, repaired, time.Now())
	}
	if a.problems, err = history.OpenProblems(); err != nil {
		return nil, err
	}
	if a.health, err = history.Health(); err != nil {
		return nil, err
	}
	if a.away.compare, err = history.Seen(); err != nil {
		return nil, err
	}
	// Go on where we stopped: what was down is still down until a check says no.
	down, err := history.OpenOutages()
	if err != nil {
		return nil, err
	}
	for id, since := range down {
		if _, ok := settings.Thing(id); ok {
			a.states[id] = &State{Known: true, FirstFail: since, Fails: 99, Down: true}
		} else {
			history.EndOutage(id, since)
		}
	}
	// Servers with a script get a moment to send again, and are down if they do not.
	for _, t := range settings.Things {
		if t.Kind == model.KindScript && history.Knows(t.ID) {
			a.reports[t.ID] = Report{At: time.Now(), Waiting: true}
		}
	}
	a.before = backup.Before(dir)
	if copies := store.ListCopies(dir); len(copies) > 0 {
		a.copied = copies[len(copies)-1]
	}
	return a, nil
}

func (a *App) state(id string) *State {
	if a.states[id] == nil {
		a.states[id] = &State{}
	}
	return a.states[id]
}

func nudge(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// watch checks everything, again and again, until the program stops.
func (a *App) watch(ctx context.Context) {
	for {
		start := time.Now()
		a.round(ctx)
		if ctx.Err() != nil {
			return
		}
		a.mu.Lock()
		wait := time.Duration(a.settings.Often) * time.Second
		for _, st := range a.states {
			// Something just failed: look again soon, so the message is not late.
			if !st.FirstFail.IsZero() && !st.Down {
				wait = min(wait, 20*time.Second)
			}
		}
		a.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-a.hurry:
		case <-time.After(wait - time.Since(start)):
		}
	}
}

// round checks everything once.
func (a *App) round(ctx context.Context) {
	a.mu.Lock()
	things := slices.Clone(a.settings.Things)
	link, secret, docker := a.settings.Proxmox, a.secrets.Proxmox, a.docker
	a.mu.Unlock()

	results := map[string]check.Result{}
	var found []check.Guest
	var lock sync.Mutex
	var group sync.WaitGroup
	slots := make(chan struct{}, 20)
	run := func(work func()) {
		group.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			work()
		})
	}
	if link.Address != "" && secret == "" {
		// The key is never in a settings file, so it has to be typed again.
		for _, t := range things {
			if t.Kind == model.KindProxmox {
				results[t.ID] = check.Result{Unknown: true, Why: "Connect Proxmox again to see its numbers."}
			}
		}
	} else if link.Address != "" {
		run(func() {
			guests, _, err := check.AskProxmox(ctx, link, secret)
			lock.Lock()
			defer lock.Unlock()
			for id, r := range check.ProxmoxResults(things, guests, err) {
				results[id] = r
			}
			found = guests
		})
	}
	for _, t := range things {
		if t.Kind == model.KindHere {
			r := a.here.Read()
			if !docker.At.IsZero() && !docker.Fits { // a backup came to a server where we cannot see them
				r = check.Result{Unknown: true, Why: "Porchlight cannot read the numbers of this server."}
			}
			lock.Lock() // the checks before this one already run
			results[t.ID] = r
			lock.Unlock()
		}
		if t.IsServer() || t.Kind == model.KindContainer {
			continue
		}
		run(func() {
			r := check.Thing(ctx, t)
			lock.Lock()
			defer lock.Unlock()
			results[t.ID] = r
		})
	}
	group.Wait()
	if ctx.Err() != nil {
		return
	}

	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	if found != nil {
		a.seeGuests(found)
		a.rememberFlow(found, now)
	}
	a.addReports(results, now)
	a.addContainers(results, now)
	a.judge(results, now)
	if late := 2*time.Duration(a.settings.Often)*time.Second + time.Minute; !a.checked.IsZero() && now.Sub(a.checked) > late {
		a.secrets.Tally.Late++
	}
	a.checked = now
	a.judgeSpace(now)
	a.tidyNote(now)
	if err := a.takeNewPassword(); err != nil {
		logs.Warn("sign-in", "could not take the new password", err)
	}
	nudge(a.tell)
	a.store.Often = int64(a.settings.Often)
	if err := a.store.Add(now, results); err != nil {
		logs.Error("history", "could not save the history", err)
	}
}

// addReports puts the numbers that servers sent themselves into the results.
func (a *App) addReports(results map[string]check.Result, now time.Time) {
	for _, t := range a.settings.Things {
		report, ok := a.reports[t.ID]
		fresh := ok && now.Sub(report.At) < 150*time.Second
		if t.Kind == model.KindScript {
			switch {
			case fresh && report.Waiting:
				results[t.ID] = check.Result{Unknown: true, Why: "Waiting for its numbers."}
			case fresh:
				r := check.Result{OK: true, Numbers: report.Numbers}
				r.Drives = a.rememberDrives(t.ID, model.MergeDrives(report.Drives, nil))
				results[t.ID] = r
			case ok:
				results[t.ID] = check.Failed("It stopped sending its numbers.")
			case a.state(t.ID).Down:
				results[t.ID] = check.Failed("It stopped sending its numbers.")
			default:
				results[t.ID] = check.Result{Unknown: true, Why: "Waiting for its first numbers."}
			}
			continue
		}
		// Proxmox does not know the temperature or a VM's disk, but the script does.
		if r := results[t.ID]; fresh && r.OK && !report.Waiting {
			// A container or VM would only tell the temperature of its host.
			if t.IsHost() {
				r.Heat = report.Heat
				r.Drives = model.MergeDrives(report.Drives, r.Drives)
				if len(report.Drives) > 0 {
					r.Drives = a.rememberDrives(t.ID, r.Drives)
				}
			}
			if r.Disk == nil {
				r.Disk, r.DiskUsed, r.DiskTotal = report.Disk, report.DiskUsed, report.DiskTotal
			}
			results[t.ID] = r
		}
	}
}

// judge decides what the results mean. This is the heart of Porchlight.
func (a *App) judge(results map[string]check.Result, now time.Time) {
	a.judgeAway(results, now)
	a.judgeBlind(results, now)
	a.applyPauses(now)
	for _, t := range a.settings.Things {
		r, ok := results[t.ID]
		if !ok {
			continue
		}
		st := a.state(t.ID)
		reason := st.Why
		if r.Why == check.NoSuchName && (st.Worked || a.away.ran < a.away.calm) {
			r.Why = check.NotFoundNow // it worked with this name before, or the DNS server only starts
		}
		st.Unknown, st.Off, st.Why, st.How = r.Unknown, r.Off, r.Why, r.How
		if r.Unknown {
			if st.Unsure.IsZero() || r.Why != reason {
				st.Unsure = now
			}
			continue
		}
		st.Known, st.Unsure = true, time.Time{}
		if a.pausedBy(t.ID, now) != "" {
			st.MS, st.CertEnd, st.Numbers, st.Asleep = r.MS, r.CertEnd, r.Numbers, !r.OK
			continue
		}
		st.Asleep = false
		if r.Uptime > 0 && st.Uptime > r.Uptime+60 {
			a.store.AddNote(t.ID, "Restarted", now.Add(-time.Duration(r.Uptime)*time.Second))
		}
		st.MS, st.CertEnd, st.Numbers = r.MS, r.CertEnd, r.Numbers
		if r.OK && r.MS != nil {
			old := func(s sample) bool { return now.Sub(s.at) > 10*time.Minute }
			st.Recent = append(slices.DeleteFunc(st.Recent, old), sample{now, *r.MS})
		}
		if r.OK {
			st.Worked = true
			if st.Down {
				if err := a.store.EndOutage(t.ID, now); err != nil {
					logs.Error("history", "could not save the history", err)
				}
			}
			if st.Down && t.Kind == model.KindInternet {
				a.away.calm = a.away.ran + calmStart // everything is slow for a moment
			}
			if !st.FirstFail.IsZero() {
				st.BackAt = now
			}
			st.Down, st.FirstFail, st.Fails = false, time.Time{}, 0
			continue
		}
		if st.FirstFail.IsZero() {
			st.FirstFail = now
		}
		st.Fails++
		after := time.Duration(model.Or(t.Own.After, a.settings.Alerts.After)) * time.Second
		if !st.Worked && now.Before(a.waking) {
			continue // after a power cut everything starts, and some things need longer than we do
		}
		if !st.Down && st.Fails >= 2 && now.Sub(st.FirstFail) >= after-5*time.Second {
			st.Down = true
			if !t.OkayOff {
				if err := a.store.StartOutage(t.ID, st.FirstFail); err != nil {
					logs.Error("history", "could not save the history", err)
				}
			}
		}
	}
	a.judgeDown(now)
	a.judgeNumbers(now)
	a.judgeDomains(now)
	a.judgeGraphs(now)
	a.judgeBackups(now)
	a.judgeUnsure(now)
	a.judgeWatchers(now)
}

// applyPauses forgets every failure of what is paused. When the pause is over,
// it starts to count again from zero.
func (a *App) applyPauses(now time.Time) {
	for _, t := range a.settings.Things {
		if a.pausedBy(t.ID, now) == "" {
			continue
		}
		st := a.state(t.ID)
		if st.Down {
			if err := a.store.EndOutage(t.ID, now); err != nil {
				logs.Error("history", "could not save the history", err)
			}
		}
		st.Down, st.FirstFail, st.Fails = false, time.Time{}, 0
	}
}

// judgeBlind notices when everything fails at once. Then Porchlight itself lost
// its network, and saying that every single thing is down would be wrong.
func (a *App) judgeBlind(results map[string]check.Result, now time.Time) {
	tried, failing := 0, 0
	for _, t := range a.settings.Things {
		r, ok := results[t.ID]
		if !ok || r.Unknown || !overNetwork(t) || t.OkayOff || a.pausedBy(t.ID, now) != "" {
			continue
		}
		tried++
		if !r.OK {
			failing++
		}
	}
	blind := a.state(model.BlindID)
	if tried < 3 || failing < tried {
		blind.FirstFail, blind.Fails, blind.Down = time.Time{}, 0, false
		return
	}
	if blind.FirstFail.IsZero() {
		blind.FirstFail = now
	}
	blind.Fails++
	blind.Down = blind.Fails >= 2 && !now.Before(a.waking) && now.Sub(blind.FirstFail) >= time.Duration(a.settings.Alerts.After-5)*time.Second
	for id, r := range results {
		if t, _ := a.settings.Thing(id); !overNetwork(t) {
			continue
		}
		r.OK, r.Unknown, r.Why = false, true, "Porchlight cannot reach your network right now."
		results[id] = r
	}
}

// overNetwork tells if we ask for this thing ourselves, over the network.
func overNetwork(t model.Thing) bool {
	return t.Kind != model.KindScript && t.Kind != model.KindHere && t.Kind != model.KindContainer
}

// nightly makes the copy at 2:30 and keeps the history small.
func (a *App) nightly(ctx context.Context) {
	var squeezed int64
	var failed time.Time // the last copy that did not work, like on a full disk
	for {
		a.mu.Lock()
		now := time.Now().In(a.settings.Location())
		keep := a.settings.Keep
		due := (now.Hour()*60+now.Minute() >= 150) && a.copied != store.CopyName(now)
		a.mu.Unlock()
		if block := now.Unix() / store.StepFive; block != squeezed {
			squeezed = block
			if err := a.store.Squeeze(now, keep); err != nil {
				logs.Error("history", "could not make the history smaller", err)
			}
		}
		a.dropBefore(now)
		free, ok := freeSpace(a.files.Dir)
		a.store.DropFirst(now, ok && free < lowSpace)
		if due && now.Sub(failed) > time.Hour {
			if err := a.store.Copy(now); err != nil {
				failed = now
				logs.Error("history", "could not make the nightly copy", err)
			} else {
				a.mu.Lock()
				a.copied = store.CopyName(now)
				a.mu.Unlock()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}
