package main

import (
	"context"
	"errors"
	"log"
	"slices"
	"sync"
	"time"
)

// App holds everything that is alive while Porchlight works.
type App struct {
	mu       sync.Mutex
	files    Files
	settings Settings
	secrets  Secrets
	store    *Store
	known    bool // it was used before, so a missing password is not a new start
	pairing  pairing

	states   map[string]*State
	problems []*Problem // open, or ended but not told yet
	over     map[string]time.Time
	reports  map[string]Report
	checked  time.Time
	copied   string // day of the last nightly copy
	telegram TelegramState
	guests   []Guest // what Proxmox had the last time
	backups  Backups
	ips      map[string][]string // server, its addresses
	names    map[string]string   // name of a host, its address

	hurry chan struct{} // check again now
	tell  chan struct{} // messages may be waiting
	learn chan struct{} // Proxmox may know something new
}

// State is what we know about one thing right now.
type State struct {
	Known     bool
	Unknown   bool // nobody could tell this time
	Off       bool // turned off in Proxmox
	Why       string
	FirstFail time.Time
	Fails     int
	Down      bool
	Asleep    bool // paused, and it does not answer
	BackAt    time.Time
	MS        *float64
	Recent    []sample // answer times of the last ten minutes
	CertEnd   int64
	Numbers
}

// sample is one answer time.
type sample struct {
	at time.Time
	ms float64
}

func newApp(dir string) (*App, error) {
	files := Files{dir}
	settings, secrets, known, err := files.load()
	if err != nil {
		return nil, err
	}
	store, repaired, err := openStore(dir)
	if err != nil {
		return nil, err
	}
	a := &App{
		files: files, settings: settings, secrets: secrets, store: store,
		states: map[string]*State{}, over: map[string]time.Time{}, reports: map[string]Report{},
		hurry: make(chan struct{}, 1), tell: make(chan struct{}, 1), learn: make(chan struct{}, 1),
		ips: map[string][]string{}, names: map[string]string{}, known: known,
	}
	if err := a.takeNewPassword(); err != nil {
		return nil, err
	}
	if secrets.Password != "" {
		// Older versions had no spare files, so they are made here.
		if err := errors.Join(files.saveSettings(a.settings), files.saveSecrets(a.secrets)); err != nil {
			log.Println("could not save the spare files:", err)
		}
	}
	if repaired != "" {
		log.Println(repaired)
		store.addNote(internetID, repaired, time.Now())
	}
	if a.problems, err = store.openProblems(); err != nil {
		return nil, err
	}
	// Go on where we stopped: what was down is still down until a check says no.
	down, err := store.openOutages()
	if err != nil {
		return nil, err
	}
	for id, since := range down {
		if _, ok := settings.thing(id); ok {
			a.states[id] = &State{Known: true, FirstFail: since, Fails: 99, Down: true}
		} else {
			store.endOutage(id, since)
		}
	}
	// Servers with a script get a moment to send again, and are down if they do not.
	for _, t := range settings.Things {
		if t.Kind == KindScript && store.knows(t.ID) {
			a.reports[t.ID] = Report{At: time.Now(), Waiting: true}
		}
	}
	if copies := listCopies(dir); len(copies) > 0 {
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
	link, secret := a.settings.Proxmox, a.secrets.Proxmox
	a.mu.Unlock()

	results := map[string]Result{}
	var found []Guest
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
			if t.Kind == KindProxmox {
				results[t.ID] = Result{Unknown: true, Why: "Connect Proxmox again to see its numbers."}
			}
		}
	} else if link.Address != "" {
		run(func() {
			guests, _, err := askProxmox(ctx, link, secret)
			lock.Lock()
			defer lock.Unlock()
			for id, r := range proxmoxResults(things, guests, err) {
				results[id] = r
			}
			found = guests
		})
	}
	for _, t := range things {
		if t.isServer() {
			continue
		}
		run(func() {
			r := checkThing(ctx, t)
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
	}
	a.addReports(results, now)
	a.judge(results, now)
	a.checked = now
	a.judgeSpace(now)
	if err := a.takeNewPassword(); err != nil {
		log.Println("could not take the new password:", err)
	}
	nudge(a.tell)
	a.store.often = int64(a.settings.Often)
	if err := a.store.add(now, results); err != nil {
		log.Println("could not save the history:", err)
	}
}

// addReports puts the numbers that servers sent themselves into the results.
func (a *App) addReports(results map[string]Result, now time.Time) {
	for _, t := range a.settings.Things {
		report, ok := a.reports[t.ID]
		fresh := ok && now.Sub(report.At) < 150*time.Second
		if t.Kind == KindScript {
			switch {
			case fresh && report.Waiting:
				results[t.ID] = Result{Unknown: true, Why: "Waiting for its numbers."}
			case fresh:
				r := Result{OK: true, Numbers: report.Numbers}
				r.Drives = a.rememberDrives(t.ID, mergeDrives(report.Drives, nil))
				results[t.ID] = r
			case ok:
				results[t.ID] = failed("It stopped sending its numbers.")
			case a.state(t.ID).Down:
				results[t.ID] = failed("It stopped sending its numbers.")
			default:
				results[t.ID] = Result{Unknown: true, Why: "Waiting for its first numbers."}
			}
			continue
		}
		// Proxmox does not know the temperature or a VM's disk, but the script does.
		if r := results[t.ID]; fresh && r.OK && !report.Waiting {
			// A container or VM would only tell the temperature of its host.
			if t.isHost() {
				r.Heat = report.Heat
				r.Drives = mergeDrives(report.Drives, r.Drives)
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
func (a *App) judge(results map[string]Result, now time.Time) {
	a.judgeBlind(results, now)
	a.applyPauses(now)
	for _, t := range a.settings.Things {
		r, ok := results[t.ID]
		if !ok {
			continue
		}
		st := a.state(t.ID)
		st.Unknown, st.Off, st.Why = r.Unknown, r.Off, r.Why
		if r.Unknown {
			continue
		}
		st.Known = true
		if a.pausedBy(t.ID, now) != "" {
			st.MS, st.CertEnd, st.Numbers, st.Asleep = r.MS, r.CertEnd, r.Numbers, !r.OK
			continue
		}
		st.Asleep = false
		if r.Uptime > 0 && st.Uptime > r.Uptime+60 {
			a.store.addNote(t.ID, "Restarted", now.Add(-time.Duration(r.Uptime)*time.Second))
		}
		st.MS, st.CertEnd, st.Numbers = r.MS, r.CertEnd, r.Numbers
		if r.OK && r.MS != nil {
			old := func(s sample) bool { return now.Sub(s.at) > 10*time.Minute }
			st.Recent = append(slices.DeleteFunc(st.Recent, old), sample{now, *r.MS})
		}
		if r.OK {
			if st.Down {
				if err := a.store.endOutage(t.ID, now); err != nil {
					log.Println("could not save the history:", err)
				}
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
		after := time.Duration(or(t.Own.After, a.settings.Alerts.After)) * time.Second
		if !st.Down && st.Fails >= 2 && now.Sub(st.FirstFail) >= after-5*time.Second {
			st.Down = true
			if !t.OkayOff {
				if err := a.store.startOutage(t.ID, st.FirstFail); err != nil {
					log.Println("could not save the history:", err)
				}
			}
		}
	}
	a.judgeDown(now)
	a.judgeNumbers(now)
	a.judgeGraphs(now)
	a.judgeBackups(now)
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
			if err := a.store.endOutage(t.ID, now); err != nil {
				log.Println("could not save the history:", err)
			}
		}
		st.Down, st.FirstFail, st.Fails = false, time.Time{}, 0
	}
}

// judgeBlind notices when everything fails at once. Then Porchlight itself lost
// its network, and saying that every single thing is down would be wrong.
func (a *App) judgeBlind(results map[string]Result, now time.Time) {
	tried, failing := 0, 0
	for _, t := range a.settings.Things {
		r, ok := results[t.ID]
		if !ok || r.Unknown || t.Kind == KindScript || t.OkayOff || a.pausedBy(t.ID, now) != "" {
			continue
		}
		tried++
		if !r.OK {
			failing++
		}
	}
	blind := a.state(blindID)
	if tried < 3 || failing < tried {
		blind.FirstFail, blind.Fails, blind.Down = time.Time{}, 0, false
		return
	}
	if blind.FirstFail.IsZero() {
		blind.FirstFail = now
	}
	blind.Fails++
	blind.Down = blind.Fails >= 2 && now.Sub(blind.FirstFail) >= time.Duration(a.settings.Alerts.After-5)*time.Second
	for id, r := range results {
		r.OK, r.Unknown, r.Why = false, true, "Porchlight cannot reach your network right now."
		results[id] = r
	}
}

// nightly makes the copy at 2:30 and keeps the history small.
func (a *App) nightly(ctx context.Context) {
	var squeezed int64
	for {
		a.mu.Lock()
		now := time.Now().In(a.settings.location())
		keep := a.settings.Keep
		due := (now.Hour()*60+now.Minute() >= 150) && a.copied != "history-"+now.Format("2006-01-02")+".db"
		a.mu.Unlock()
		if block := now.Unix() / stepFive; block != squeezed {
			squeezed = block
			if err := a.store.squeeze(now, keep); err != nil {
				log.Println("could not make the history smaller:", err)
			}
		}
		if due {
			if err := a.store.copy(now); err != nil {
				log.Println("could not make the nightly copy:", err)
			} else {
				a.mu.Lock()
				a.copied = "history-" + now.Format("2006-01-02") + ".db"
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
