// Package model holds what everything else talks about: things, settings, problems and their words.
package model

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dhanmina/porchlight/backup"
	"github.com/dhanmina/porchlight/logs"
)

// Kinds of things Porchlight can watch.
const (
	KindInternet = "internet"
	KindProxmox  = "proxmox" // a container, VM or host in Proxmox
	KindScript   = "script"  // a server that sends its own numbers
	KindWebsite  = "website"
	KindPort     = "port"
	KindPing     = "ping"
	KindDNS      = "dns"

	KindHere      = "here"      // the server that Porchlight runs on
	KindContainer = "container" // a Docker container beside Porchlight, its address is its name
)

// Form is how the settings are written. It goes up when an older Porchlight could not read them.
const Form = 1

const InternetID = "internet"

// Thing is one server, website or service.
type Thing struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	About     string            `json:"about,omitempty"`
	Kind      string            `json:"kind"`
	Address   string            `json:"address,omitempty"`
	Expect    string            `json:"expect,omitempty"` // website: words the page must have, or "any"
	RunsOn    string            `json:"runsOn,omitempty"`
	Fix       string            `json:"fix,omitempty"` // the owner's own note, sent with the alert
	OkayOff   bool              `json:"okayOff,omitempty"`
	Hidden    bool              `json:"hidden,omitempty"`
	Own       Limits            `json:"own"`
	Added     int64             `json:"added"`
	Cleared   int64             `json:"cleared,omitempty"`   // when the owner cleared its history
	MainDrive string            `json:"mainDrive,omitempty"` // the one the overview shows, empty is the system's
	OwnDrives map[string]Limits `json:"ownDrives,omitempty"` // what single drives do differently
}

// Since is the first moment that counts for this thing.
func (t Thing) Since() int64 { return max(t.Added, t.Cleared) }

// IsHost tells if it is a real computer, not a container or VM. Only those have a temperature.
func (t Thing) IsHost() bool {
	return t.Kind == KindScript || t.Kind == KindHere || t.Kind == KindProxmox && strings.HasPrefix(t.Address, "node/")
}

func (t Thing) IsServer() bool {
	return t.Kind == KindProxmox || t.Kind == KindScript || t.Kind == KindHere
}

// Limits holds what one thing does differently. Empty means "same as everything".
type Limits struct {
	After  *int `json:"after,omitempty"`
	Disk   *int `json:"disk,omitempty"`
	Memory *int `json:"memory,omitempty"`
	Heat   *int `json:"heat,omitempty"`
}

type Alerts struct {
	After    int    `json:"after"` // seconds down before a message
	Disk     int    `json:"disk"`
	Memory   int    `json:"memory"`
	Heat     int    `json:"heat"` // Celsius, of the CPU
	HeatNVMe int    `json:"heatNvme"`
	HeatHDD  int    `json:"heatHdd"`
	CPUFor   int    `json:"cpuFor"` // minutes above 90%, 0 is off
	Slow     bool   `json:"slow"`
	Cert     bool   `json:"cert"`
	Domain   bool   `json:"domain"`
	Backup   int    `json:"backup"`         // days a backup may be old, 0 is off
	Remind   int    `json:"remind"`         // minutes, 0 is off. 60 is once, longer repeats.
	Health   bool   `json:"health"`         // of the drives
	Buttons  bool   `json:"buttons"`        // under the messages in Telegram
	Back     string `json:"back,omitempty"` // when it is over: empty is without a sound, "sound", or "change" for no new message
}

// What happens when a problem is over.
const (
	BackSound  = "sound"
	BackChange = "change"
)

// Overview is what the first page shows beside the lists.
type Overview struct {
	Heat   bool `json:"heat"`
	Lately bool `json:"lately"`
}

type QuietHours struct {
	On    bool     `json:"on"`
	From  int      `json:"from"` // hour of the day
	Until int      `json:"until"`
	Loud  []string `json:"loud"` // these can still make a sound
}

type Look struct {
	Theme string `json:"theme"` // auto, light, dark
	Clock string `json:"clock"` // auto, 12, 24
	Heat  string `json:"heat"`  // c, f
	Style string `json:"style"` // of the graphs: line, soft, solid
	Color string `json:"color"` // of the graphs: c1 to c8, or like #2458b8
}

// Graph is one graph the owner decided to keep.
type Graph struct {
	ID     string   `json:"id"`
	What   string   `json:"what"`
	Range  string   `json:"range"`
	Things []string `json:"things"`
	Warn   bool     `json:"warn"`
	Side   string   `json:"side"`
	Limit  float64  `json:"limit"`
	Pin    bool     `json:"pin,omitempty"`   // also on the Overview
	Quick  bool     `json:"quick,omitempty"` // made only for the pin, so it goes away with it

	// How it looks. Empty means the normal way.
	Name   string            `json:"name,omitempty"`
	Style  string            `json:"style,omitempty"`  // line, soft, solid
	Scale  string            `json:"scale,omitempty"`  // all is 0 to 100%
	Thick  string            `json:"thick,omitempty"`  // thin, thick
	Mark   *bool             `json:"mark,omitempty"`   // show the alert line
	Names  map[string]string `json:"names,omitempty"`  // thing, its name in this graph
	Colors map[string]string `json:"colors,omitempty"` // thing, its color in this graph
}

type ProxmoxLink struct {
	Address string `json:"address"`
	User    string `json:"user"`
	Print   string `json:"print"` // fingerprint of its certificate
}

type TelegramLink struct {
	Bot  string `json:"bot"`
	Chat int64  `json:"chat"`
}

// Settings is everything in settings.json. It never holds a password or token.
type Settings struct {
	Form       int              `json:"form"`
	Things     []Thing          `json:"things"`
	Alerts     Alerts           `json:"alerts"`
	Quiet      QuietHours       `json:"quiet"`
	Look       Look             `json:"look"`
	Often      int              `json:"often"` // seconds between checks
	Keep       int              `json:"keep"`  // days of history, 0 is forever
	Zone       string           `json:"zone"`
	Graphs     []Graph          `json:"graphs"`
	Proxmox    ProxmoxLink      `json:"proxmox"`
	Telegram   TelegramLink     `json:"telegram"`
	Paused     map[string]int64 `json:"paused"`   // thing, or "" for everything: no messages until then
	Seen       []string         `json:"seen"`     // what Proxmox had when the owner last looked
	NoLink     []string         `json:"noLink"`   // do not ask again what these run on
	NoBackup   []string         `json:"noBackup"` // these need no backup
	Overview   Overview         `json:"overview"`
	NoMessages bool             `json:"noMessages,omitempty"` // the owner only wants the page
	NoUpdates  bool             `json:"noUpdates,omitempty"`  // do not look for new versions
	Skip       string           `json:"skip,omitempty"`       // the owner does not want this version
	ToldUpdate string           `json:"toldUpdate,omitempty"` // the last version we sent a message about
	AutoUpdate bool             `json:"autoUpdate,omitempty"` // at night, without asking
	AutoHour   int              `json:"autoHour"`             // hour of the day for that
	Docker     Docker           `json:"docker"`
	SavedAt    int64            `json:"savedAt,omitempty"`   // the last backup that the owner saved
	Restored   *Restored        `json:"restored,omitempty"`  // until the owner saw it
	HoldUntil  int64            `json:"holdUntil,omitempty"` // no messages before this, so the owner can look around after a restore
	Found      *Found           `json:"found,omitempty"`     // until the owner saw it
	AutoBackup *AutoBackup      `json:"autoBackup,omitempty"`
	NoAskSave  bool             `json:"noAskSave,omitempty"` // do not say that the last backup is old
	Trying     bool             `json:"trying,omitempty"`    // there is a real Porchlight somewhere else, so this one stays silent
	Move       *Move            `json:"move,omitempty"`      // until everything arrived
	Share      *SharePage       `json:"share,omitempty"`     // the page for other people
	HadCode    bool             `json:"hadCode,omitempty"`   // the code at sign-in was on before the move
}

// Secrets is everything in secrets.json. It is never sent to a page or a copy.
type Secrets struct {
	Password string            `json:"password"`
	Sessions map[string]int64  `json:"sessions"`          // hash of the cookie, last day it works
	Devices  map[string]Device `json:"devices,omitempty"` // the same hash, what we know about that device
	Known    map[string]int64  `json:"known,omitempty"`   // hash of another cookie: devices that signed in once
	Second   *Second           `json:"second,omitempty"`  // the code at sign-in
	Proxmox  string            `json:"proxmox"`
	Telegram string            `json:"telegram"`
	Reports  map[string]string `json:"reports"`            // thing, key of its script
	Watchers map[string]int64  `json:"watchers,omitempty"` // devices that watch Porchlight, and when they last did
	WatchKey string            `json:"watchKey,omitempty"` // shows that a device got its command from here

	UpdateKey  string        `json:"updateKey,omitempty"` // of the helper that updates Porchlight
	Helper     int64         `json:"helper,omitempty"`    // when it last asked
	Updating   *Updating     `json:"updating,omitempty"`  // what it does now
	LastUpdate *UpdateResult `json:"lastUpdate,omitempty"`
	UpdateNote *UpdateNote   `json:"updateNote,omitempty"`

	// Where messages go is also secret: with it, anyone could write or read them.
	Discord string    `json:"discord,omitempty"` // number and key of the webhook
	Ntfy    NtfyLink  `json:"ntfy,omitzero"`
	Email   EmailLink `json:"email,omitzero"`

	Letters   []Letter         `json:"letters,omitempty"`
	Away      *AwayNote        `json:"away,omitempty"`      // Porchlight was off, and tells about it
	Morning   int64            `json:"morning,omitempty"`   // the end of the last quiet hours that we told about
	Broken    map[string]int64 `json:"broken,omitempty"`    // ways that stopped, and since when the others know
	PauseSaid int64            `json:"pauseSaid,omitempty"` // the last time we said that everything is paused
	Tally     Tally            `json:"tally,omitzero"`

	BackupKey *backup.Key `json:"backupKey,omitempty"` // locks the backups that go out by themselves
}

// Letter is a message that is not about a problem. It waits here until every way has it.
type Letter struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Lines []string `json:"lines,omitempty"`
	At    int64    `json:"at"`
	Loud  bool     `json:"loud,omitempty"`
	ByDay bool     `json:"byDay,omitempty"`
	To    []string `json:"to"` // the ways that do not have it yet
}

// Tally is how well this version of Porchlight did.
type Tally struct {
	Version string `json:"version"`
	Since   int64  `json:"since"`
	Starts  int    `json:"starts"`
	Crashes int    `json:"crashes"`
	Errors  int    `json:"errors"`
	Late    int    `json:"late"` // checks that came much too late
	Arrived int    `json:"arrived"`
}

// Device is one that is signed in.
type Device struct {
	Name  string `json:"name"`
	Last  int64  `json:"last"`            // the day it was here
	Known string `json:"known,omitempty"` // its other cookie
}

// Updating is an update that the helper is busy with. It is on the disk, because the new
// version has to know about it.
type Updating struct {
	Version string   `json:"version"`
	From    string   `json:"from"`
	News    []string `json:"news,omitempty"`
	Auto    bool     `json:"auto,omitempty"`
	At      int64    `json:"at"`
	Step    string   `json:"step,omitempty"` // what the helper does now: download or copy
}

// UpdateNote is the message about a new version, so it can change when the update is done.
type UpdateNote struct {
	Version string            `json:"version"`
	From    string            `json:"from"`
	News    []string          `json:"news,omitempty"`
	At      int64             `json:"at"`
	Sent    map[string]string `json:"sent"` // the message of each way
}

type UpdateResult struct {
	Version string `json:"version"`
	From    string `json:"from"`
	OK      bool   `json:"ok"`
	Why     string `json:"why,omitempty"`
	At      int64  `json:"at"`

	Auto bool     `json:"auto,omitempty"`
	News []string `json:"news,omitempty"`
	Seen bool     `json:"seen,omitempty"` // the owner opened Updates after it
}

type NtfyLink struct {
	Server string `json:"server"`
	Topic  string `json:"topic"`
	Token  string `json:"token,omitempty"` // only for a server that needs one
}

type EmailLink struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Server   string `json:"server"` // like smtp.gmail.com:465
	User     string `json:"user"`
	Password string `json:"password,omitempty"`
}

// hide keeps all of it out of the log.
func (s Secrets) hide() {
	words := []string{s.Proxmox, s.Telegram, s.Discord, s.WatchKey, s.UpdateKey, s.Ntfy.Topic, s.Ntfy.Token, s.Email.Password}
	for _, key := range s.Reports {
		words = append(words, key)
	}
	if s.Second != nil {
		words = append(words, s.Second.Key)
	}
	logs.Hide(words...)
}

func NormalSettings() Settings {
	return Settings{
		Things:   []Thing{{ID: InternetID, Name: "Internet", Kind: KindInternet, Added: time.Now().Unix()}},
		Alerts:   Alerts{After: 60, Disk: 85, Memory: 90, Heat: 80, HeatNVMe: 70, HeatHDD: 55, Slow: true, Cert: true, Domain: true, Backup: 8, Remind: 60, Health: true, Buttons: true},
		Quiet:    QuietHours{On: true, From: 23, Until: 6, Loud: []string{}},
		Look:     Look{Theme: "auto", Clock: "auto", Heat: "c", Style: "soft", Color: "c1"},
		Often:    20,
		Keep:     365,
		Zone:     "UTC",
		Graphs:   []Graph{},
		Paused:   map[string]int64{},
		Overview: Overview{Heat: true, Lately: true},
		AutoHour: 3,
	}
}

// Installed is when somebody chose the first password, which is when the internet was added.
func (s Settings) Installed() int64 {
	first, _ := s.Thing(InternetID)
	return first.Added
}

func (s Settings) Thing(id string) (Thing, bool) {
	for i := range s.Things {
		if s.Things[i].ID == id {
			return s.Things[i], true
		}
	}
	return Thing{}, false
}

// Has tells if we already watch something at that address.
func (s Settings) Has(kind, address string) bool {
	return slices.ContainsFunc(s.Things, func(t Thing) bool { return t.Kind == kind && t.Address == address })
}

// Parents lists what a thing runs on, nearest first.
func (s Settings) Parents(id string) []string {
	var list []string
	for {
		t, ok := s.Thing(id)
		if !ok || t.RunsOn == "" || slices.Contains(list, t.RunsOn) || len(list) > 20 {
			return list
		}
		list = append(list, t.RunsOn)
		id = t.RunsOn
	}
}

func Or(own *int, normal int) int {
	if own != nil {
		return *own
	}
	return normal
}

// zones remembers the time zones, because reading one takes longer than everything around it.
var zones sync.Map

func (s Settings) Location() *time.Location {
	if known, ok := zones.Load(s.Zone); ok {
		return known.(*time.Location)
	}
	zone, err := time.LoadLocation(s.Zone)
	if err != nil {
		return time.UTC
	}
	zones.Store(s.Zone, zone)
	return zone
}

// Check fixes what is missing and refuses what makes no sense.
func (s *Settings) Check() error {
	if s.AutoBackup != nil {
		s.AutoBackup.clean()
	}
	s.Form = max(s.Form, Form)
	if s.Things == nil {
		s.Things = []Thing{}
	}
	if s.Graphs == nil {
		s.Graphs = []Graph{}
	}
	if s.Paused == nil {
		s.Paused = map[string]int64{}
	}
	if s.Quiet.Loud == nil {
		s.Quiet.Loud = []string{}
	}
	if s.Often < 10 || s.Often > 3600 {
		return errors.New("Checking can be from every 10 seconds to every hour.")
	}
	if s.Keep < 0 {
		return errors.New("History cannot be kept for less than a day.")
	}
	if s.Alerts.After < 10 || s.Alerts.After > 86400 {
		return errors.New("The time before a message can be from 10 seconds to a day.")
	}
	for _, v := range []int{s.Alerts.Disk, s.Alerts.Memory} {
		if v < 1 || v > 100 {
			return errors.New("Type a number from 1 to 100.")
		}
	}
	for _, v := range []int{s.Alerts.Heat, s.Alerts.HeatNVMe, s.Alerts.HeatHDD} {
		if v < 1 || v > 150 {
			return errors.New("Type a temperature from 1 to 150 °C.")
		}
	}
	if s.Alerts.Back != "" && s.Alerts.Back != BackSound && s.Alerts.Back != BackChange {
		return errors.New("Porchlight did not understand that.")
	}
	if s.Alerts.Backup < 0 || s.Alerts.Backup > 365 {
		return errors.New("A backup can be up to a year old.")
	}
	if s.Quiet.From < 0 || s.Quiet.From > 23 || s.Quiet.Until < 0 || s.Quiet.Until > 23 {
		return errors.New("Quiet hours need an hour from 0 to 23.")
	}
	if s.AutoHour < 0 || s.AutoHour > 23 {
		return errors.New("Updates need an hour from 0 to 23.")
	}
	if _, err := time.LoadLocation(s.Zone); err != nil {
		return errors.New("That time zone is not known.")
	}
	seen := map[string]bool{}
	for i := range s.Things {
		t := &s.Things[i]
		if t.ID == "" || seen[t.ID] {
			return errors.New("Two things have the same ID.")
		}
		seen[t.ID] = true
		if err := t.Check(); err != nil {
			return err
		}
		// Without this, every website would send its own message when the internet is down.
		if t.Kind == KindInternet {
			t.OkayOff = false
		}
	}
	for i := range s.Things {
		t := &s.Things[i]
		if t.RunsOn != "" && (!seen[t.RunsOn] || slices.Contains(s.Parents(t.ID), t.ID)) {
			t.RunsOn = ""
		}
	}
	if s.Share != nil {
		if err := s.Share.check(s.Things); err != nil {
			return err
		}
	}
	if !isVersion.MatchString(s.Skip) {
		s.Skip = ""
	}
	if !isVersion.MatchString(s.ToldUpdate) {
		s.ToldUpdate = ""
	}
	s.Look.Style = oneOf(s.Look.Style, "soft", "line", "solid")
	if !isColor.MatchString(s.Look.Color) {
		s.Look.Color = "c1"
	}
	pinned := 0
	for i := range s.Graphs {
		if err := s.Graphs[i].Check(); err != nil {
			return err
		}
		if s.Graphs[i].Pin {
			pinned++
		}
	}
	if pinned > MostPinned {
		return fmt.Errorf("The Overview has space for %d graphs. Take one away first.", MostPinned)
	}
	return nil
}

var isVersion = regexp.MustCompile(`^v\d+(\.\d+){0,2}$`)

// MostPinned graphs on the Overview still leave the servers in sight.
const MostPinned = 4

// A color goes into the page as it is, so nothing else may get in.
var isColor = regexp.MustCompile(`^(c[1-8]|#[0-9a-f]{6})$`)

func oneOf(v, normal string, others ...string) string {
	if slices.Contains(others, v) {
		return v
	}
	return normal
}

func (g *Graph) Check() error {
	if len(g.Things) == 0 || len(g.Things) > 8 {
		return errors.New("A graph shows 1 to 8 things.")
	}
	g.Name = strings.TrimSpace(g.Name)
	if len(g.Name) > 80 {
		return errors.New("Give it a name, up to 80 letters.")
	}
	g.Style = oneOf(g.Style, "", "line", "soft", "solid")
	g.Scale = oneOf(g.Scale, "", "all")
	g.Thick = oneOf(g.Thick, "", "thin", "thick")
	gone := func(id string) bool { return !slices.Contains(g.Things, id) }
	maps.DeleteFunc(g.Colors, func(id, color string) bool { return gone(id) || !isColor.MatchString(color) })
	maps.DeleteFunc(g.Names, func(id, name string) bool { return gone(id) || strings.TrimSpace(name) == "" })
	for _, name := range g.Names {
		if len(name) > 80 {
			return errors.New("Give it a name, up to 80 letters.")
		}
	}
	return nil
}

func (t *Thing) Check() error {
	t.Name = strings.TrimSpace(t.Name)
	t.Address = strings.TrimSpace(t.Address)
	if t.Name == "" || len(t.Name) > 80 {
		return errors.New("Give it a name, up to 80 letters.")
	}
	if len(t.About) > 200 || len(t.Fix) > 1000 || len(t.Address) > 500 {
		return errors.New("That text is too long.")
	}
	for id, own := range t.OwnDrives {
		if own == (Limits{}) {
			delete(t.OwnDrives, id)
		}
	}
	for _, own := range append(slices.Collect(maps.Values(t.OwnDrives)), t.Own) {
		for _, v := range []*int{own.Disk, own.Memory} {
			if v != nil && (*v < 1 || *v > 100) {
				return errors.New("Type a number from 1 to 100.")
			}
		}
		if v := own.Heat; v != nil && (*v < 1 || *v > 150) {
			return errors.New("Type a temperature from 1 to 150 °C.")
		}
	}
	if v := t.Own.After; v != nil && (*v < 10 || *v > 86400) {
		return errors.New("The time before a message can be from 10 seconds to a day.")
	}
	switch t.Kind {
	case KindInternet, KindScript, KindHere:
	case KindWebsite:
		if !strings.Contains(t.Address, "://") {
			t.Address = "http://" + t.Address
		}
		u, err := url.Parse(t.Address)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return errors.New("That is not a website address.")
		}
	case KindPort:
		if _, _, err := SplitPort(t.Address); err != nil {
			return errors.New("Type the address and the port, like 192.168.1.5:22.")
		}
	case KindPing, KindDNS, KindProxmox, KindContainer:
		if t.Address == "" || strings.ContainsAny(t.Address, " \t\n") {
			return errors.New("Type its address.")
		}
	default:
		return fmt.Errorf("Porchlight cannot watch a %q.", t.Kind)
	}
	return nil
}

// Files reads and writes the two JSON files in the data folder.
type Files struct{ Dir string }

// Load reads both files. known tells if Porchlight was used before.
func (f Files) Load() (settings Settings, secrets Secrets, known bool, err error) {
	settings, known, err = loadJSON(filepath.Join(f.Dir, "settings.json"), NormalSettings)
	if err != nil {
		return settings, secrets, known, err
	}
	secrets, _, err = loadJSON(filepath.Join(f.Dir, "secrets.json"), func() Secrets { return Secrets{} })
	if err != nil {
		return settings, secrets, known, err
	}
	secrets.hide()
	if secrets.Sessions == nil {
		secrets.Sessions = map[string]int64{}
	}
	if secrets.Devices == nil {
		secrets.Devices = map[string]Device{}
	}
	if secrets.Known == nil {
		secrets.Known = map[string]int64{}
	}
	if secrets.Reports == nil {
		secrets.Reports = map[string]string{}
	}
	return settings, secrets, known, settings.Check()
}

func (f Files) SaveSettings(s Settings) error {
	return writeJSON(filepath.Join(f.Dir, "settings.json"), s)
}

func (f Files) SaveSecrets(s Secrets) error {
	s.hide()
	return writeJSON(filepath.Join(f.Dir, "secrets.json"), s)
}

// loadJSON uses the spare file when the real one is damaged or gone.
func loadJSON[T any](path string, normal func() T) (value T, found bool, err error) {
	for _, name := range []string{path, path + ".spare"} {
		data, readErr := os.ReadFile(name)
		if errors.Is(readErr, os.ErrNotExist) {
			continue
		}
		found = true
		value = normal()
		if readErr == nil {
			readErr = json.Unmarshal(data, &value)
		}
		if readErr == nil {
			if name != path {
				logs.Error("settings", filepath.Base(path)+" was damaged or gone, so Porchlight uses the spare one", nil)
				os.Rename(path, path+".damaged")
				return value, true, WriteFile(path, data)
			}
			return value, true, nil
		}
		err = errors.Join(err, fmt.Errorf("%s: %w", filepath.Base(name), readErr))
	}
	return normal(), found, err
}

// writeJSON saves the same thing twice. The spare one is never older, so it does not
// keep a password or token that the owner removed.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := WriteFile(path, data); err != nil {
		return err
	}
	return WriteFile(path+".spare", data)
}

// WriteFile writes a new file first, so a power cut never leaves half a file.
func WriteFile(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// CopyOf makes a full copy, so changing it never touches the original.
func CopyOf[T any](v T) T {
	var out T
	data, _ := json.Marshal(v)
	json.Unmarshal(data, &out)
	return out
}

func NewID(bytes int) string {
	b := make([]byte, bytes)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// IsSilent tells if a message should come without a sound.
func (s Settings) IsSilent(id string, now time.Time) bool {
	hour := now.In(s.Location()).Hour()
	night := hour >= s.Quiet.From && hour < s.Quiet.Until
	if s.Quiet.From > s.Quiet.Until {
		night = hour >= s.Quiet.From || hour < s.Quiet.Until
	}
	return s.Quiet.On && night && !slices.Contains(s.Quiet.Loud, id)
}

// The command "password" leaves the new password in this file. The running Porchlight
// takes it from there, because it would write its own secrets over any other change.
func (f Files) NewPasswordFile() string { return filepath.Join(f.Dir, "password.new") }
