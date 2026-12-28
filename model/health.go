package model

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Health is what a drive says about itself. A count that it does not have is empty.
type Health struct {
	Fails  bool   `json:"fails,omitempty"`  // the drive itself says so
	Unread *int64 `json:"unread,omitempty"` // places that it cannot read right now
	Broken *int64 `json:"broken,omitempty"` // places that it stopped using
	Errors *int64 `json:"errors,omitempty"` // times that it could not read or lost data
	Cable  *int64 `json:"cable,omitempty"`  // errors between the drive and the computer
	Life   *int64 `json:"life,omitempty"`   // percent used, only for an SSD
	Hours  *int64 `json:"hours,omitempty"`
	Cuts   *int64 `json:"cuts,omitempty"` // times that the power went away without a shutdown
	Asleep bool   `json:"asleep,omitempty"`
	Why    string `json:"why,omitempty"` // it did not tell anything, and this is the reason
}

// Reasons why a drive tells nothing.
const (
	NoTool = "tool" // smartctl is not on the server
	NoUSB  = "usb"
	NoRAID = "raid"
	NoIdea = "nothing"
)

// mostCount is more than a real drive can have. Some makers put two numbers in one.
const mostCount = 10_000_000

func count(n json.Number) *int64 {
	v, err := n.Int64()
	if err != nil || v < 0 || v > mostCount {
		return nil
	}
	return &v
}

// ReadHealth reads what smartctl says: JSON from new ones, or the text of old ones that
// are still on many NAS devices. What it does not understand is a reason, never a warning.
func ReadHealth(raw string) Health {
	raw = strings.TrimSpace(raw)
	var h Health
	if strings.HasPrefix(raw, "{") {
		h = healthOfJSON(raw)
	} else {
		h = healthOfText(raw)
	}
	if h.Asleep || h.Why != "" {
		return Health{Asleep: h.Asleep, Why: h.Why}
	}
	return h
}

// The command that did not work often says why.
func reason(raw string) string {
	low := strings.ToLower(raw)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(low, w) {
				return true
			}
		}
		return false
	}
	switch {
	case raw == "" || has("no smartctl"):
		return NoTool
	case has("megaraid", "raid controller", "cciss", "'-d raid", "aacraid"):
		return NoRAID
	case has("unknown usb bridge", "usb bridge"):
		return NoUSB
	}
	return NoIdea
}

var isAsleep = regexp.MustCompile(`(?i)device is in (standby|sleep|idle)`)

func healthOfJSON(raw string) (h Health) {
	var in struct {
		Smartctl struct {
			Messages []struct{ String string }
		}
		Status *struct{ Passed *bool } `json:"smart_status"`
		ATA    struct {
			Table []struct {
				ID  int
				Raw struct{ Value json.Number }
			}
		} `json:"ata_smart_attributes"`
		NVMe *struct {
			Warning json.Number `json:"critical_warning"`
			Used    json.Number `json:"percentage_used"`
			Errors  json.Number `json:"media_errors"`
			Cuts    json.Number `json:"unsafe_shutdowns"`
		} `json:"nvme_smart_health_information_log"`
		Endurance *struct {
			Used json.Number `json:"current_percent"`
		} `json:"endurance_used"`
		SASLife  json.Number                 `json:"scsi_percentage_used_endurance_indicator"`
		SASGrown json.Number                 `json:"scsi_grown_defect_list"`
		On       struct{ Hours json.Number } `json:"power_on_time"`
	}
	if json.Unmarshal([]byte(raw), &in) != nil {
		return Health{Why: NoIdea}
	}
	for _, m := range in.Smartctl.Messages {
		if isAsleep.MatchString(m.String) {
			return Health{Asleep: true}
		}
	}
	told := in.Status != nil && in.Status.Passed != nil
	h.Fails = told && !*in.Status.Passed
	for _, a := range in.ATA.Table {
		h.attribute(a.ID, count(a.Raw.Value))
	}
	h.Broken = first(h.Broken, count(in.SASGrown))
	h.Hours = count(in.On.Hours)
	h.Life = count(in.SASLife)
	if in.Endurance != nil {
		h.Life = first(h.Life, count(in.Endurance.Used))
	}
	if n := in.NVMe; n != nil {
		h.Errors, h.Life, h.Cuts = count(n.Errors), count(n.Used), count(n.Cuts)
		if w := count(n.Warning); w != nil {
			h.Fails, told = *w&^2 != 0, true // 2 is only heat, which has its own message
		}
	}
	if !told && h.empty() {
		h.Why = reason(raw)
	}
	return h
}

func (h *Health) empty() bool {
	return h.Unread == nil && h.Broken == nil && h.Errors == nil && h.Life == nil
}

func first(a, b *int64) *int64 {
	if a != nil {
		return a
	}
	return b
}

// attribute takes one line of the table that every SATA drive has.
func (h *Health) attribute(id int, v *int64) {
	if v == nil {
		return
	}
	switch id {
	case 5:
		h.Broken = v
	case 187:
		h.Errors = v
	case 197, 198:
		if h.Unread == nil || *v > *h.Unread {
			h.Unread = v // most drives count the same places in both
		}
	case 199:
		h.Cable = v
	case 9:
		h.Hours = v
	}
}

var (
	tableLine = regexp.MustCompile(`^\s*(\d+)\s+\S+\s+0x[0-9a-fA-F]+\s+\d+\s+\d+\s+\S+\s+\S+\s+\S+\s+\S+\s+(\d+)`)
	textLine  = regexp.MustCompile(`^([A-Za-z][^:]{2,60}):\s+(.+)$`)
)

func healthOfText(raw string) (h Health) {
	if isAsleep.MatchString(raw) {
		return Health{Asleep: true}
	}
	told := false
	for _, line := range strings.Split(raw, "\n") {
		if m := tableLine.FindStringSubmatch(line); m != nil {
			id, _ := strconv.Atoi(m[1])
			h.attribute(id, count(json.Number(m[2])))
			continue
		}
		m := textLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		value := strings.TrimSpace(m[2])
		number := count(json.Number(strings.ReplaceAll(strings.TrimSuffix(strings.Fields(value)[0], "%"), ",", "")))
		switch m[1] {
		case "SMART overall-health self-assessment test result":
			h.Fails, told = strings.HasPrefix(value, "FAILED"), true
		case "SMART Health Status":
			h.Fails, told = value != "OK", true
		case "Critical Warning":
			if w, err := strconv.ParseInt(strings.TrimPrefix(value, "0x"), 16, 64); err == nil {
				h.Fails, told = w&^2 != 0, true
			}
		case "Percentage Used", "Percentage used endurance indicator":
			h.Life = number
		case "Media and Data Integrity Errors":
			h.Errors = number
		case "Elements in grown defect list":
			h.Broken = number
		case "Unsafe Shutdowns":
			h.Cuts = number
		case "Power On Hours":
			h.Hours = number
		}
	}
	if !told && h.empty() {
		h.Why = reason(raw)
	}
	return h
}

// How bad it is. Each one is worse than the one before.
const (
	Worn    = "worn"    // 90% of its life is used
	Used    = "used"    // all of it
	Bad     = "bad"     // it breaks, place by place
	Failing = "failing" // it says so itself
)

var ranks = map[string]int{"": 0, Worn: 1, Used: 2, Bad: 3, Failing: 4}

func Rank(level string) int { return ranks[level] }

const (
	sureAfter = 50 * time.Minute    // one strange number happens, so look twice
	calmAfter = 24 * time.Hour      // this long good again
	oldAfter  = 30 * 24 * time.Hour // broken places never go away, but it can stop there
)

// Record is what Porchlight remembers about the health of one drive.
type Record struct {
	Now   Health `json:"now"`
	At    int64  `json:"at,omitempty"`    // the last time that it told something
	First int64  `json:"first,omitempty"` // and the first time
	Next  int64  `json:"next,omitempty"`  // when to look again

	Asleep bool   `json:"asleep,omitempty"`
	Why    string `json:"why,omitempty"`

	Most    Health `json:"most"`              // the highest counts so far, which are known
	Before  Health `json:"before"`            // the counts before it got worse
	Start   Health `json:"start"`             // the counts of the first time
	Doubt   int64  `json:"doubt,omitempty"`   // something got worse, and we look once more
	Worse   int64  `json:"worse,omitempty"`   // since then it is bad
	Changed int64  `json:"changed,omitempty"` // the last time that it got worse
	Broke   bool   `json:"broke,omitempty"`   // not only places that it cannot read now
	Clean   int64  `json:"clean,omitempty"`   // it can read everything since then
	Failing bool   `json:"failing,omitempty"`
	Passes  int64  `json:"passes,omitempty"` // it says that it is fine since then
	Told    int    `json:"told,omitempty"`   // the worst that the owner heard about
	Seen    bool   `json:"seen,omitempty"`   // the owner knows what was there before
}

func more(now, most *int64) bool {
	return now != nil && (most == nil && *now > 0 || most != nil && *now > *most)
}

func highest(a, b *int64) *int64 {
	if a == nil || b != nil && *b > *a {
		return b
	}
	return a
}

// Take adds a new look at the drive, and says when to look again.
func (r *Record) Take(h Health, now time.Time) {
	t := now.Unix()
	r.Asleep, r.Why = h.Asleep, h.Why
	if h.Asleep {
		r.Next = now.Add(time.Hour).Unix()
		return
	}
	r.Next = now.Add(24*time.Hour - 10*time.Minute).Unix()
	if h.Why != "" {
		return
	}
	first := r.First == 0
	r.Now, r.At = h, t
	if first {
		r.First, r.Most, r.Start, r.Before = t, h, h, h
	}
	if h.Fails {
		r.Failing, r.Passes = true, 0
	} else if r.Failing {
		if r.Passes == 0 {
			r.Passes = t
		}
		if t-r.Passes >= int64(calmAfter/time.Second) {
			r.Failing = false
		}
	}
	broke := more(h.Broken, r.Most.Broken) || more(h.Errors, r.Most.Errors)
	switch worse := broke || more(h.Unread, r.Most.Unread); {
	case first || !worse:
		r.Doubt = 0
	case r.Doubt == 0:
		r.Doubt = t
	case t-r.Doubt >= int64(sureAfter/time.Second):
		if r.Worse == 0 {
			r.Worse, r.Broke, r.Before = t, false, r.Most
		}
		r.Doubt, r.Changed, r.Broke = 0, t, r.Broke || broke
		r.Most.Broken, r.Most.Errors, r.Most.Unread = highest(r.Most.Broken, h.Broken), highest(r.Most.Errors, h.Errors), highest(r.Most.Unread, h.Unread)
	}
	if h.Unread != nil && *h.Unread > 0 {
		r.Clean = 0
	} else if r.Clean == 0 {
		r.Clean = t
	}
	if r.Worse != 0 && r.Doubt == 0 {
		calm := !r.Broke && r.Clean != 0 && t-r.Clean >= int64(calmAfter/time.Second)
		if calm || t-r.Changed >= int64(oldAfter/time.Second) && r.Clean != 0 {
			r.Worse = 0
		}
	}
	// After something new, look every hour for a day.
	if r.Doubt != 0 || t-max(r.Changed, r.Passes) < 86400 && max(r.Changed, r.Passes) != 0 || r.Worse != 0 && !r.Broke && r.Clean != 0 {
		r.Next = now.Add(time.Hour).Unix()
	}
}

// Level is how bad it is now.
func (r *Record) Level() string {
	switch life := r.Now.Life; {
	case r.Failing:
		return Failing
	case r.Worse != 0:
		return Bad
	case life != nil && *life >= 100:
		return Used
	case life != nil && *life >= 90:
		return Worn
	}
	return ""
}

func some(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

// WasBroken tells if it had broken places when we saw it for the first time.
func (r *Record) WasBroken() bool {
	return some(r.Start.Broken)+some(r.Start.Unread)+some(r.Start.Errors) > 0
}

// Reasons are the lines of the message.
func (r *Record) Reasons(level string) []string {
	switch level {
	case Failing:
		return []string{"Copy your files from it today, then replace it."}
	case Used:
		return []string{"It can go on working, but nobody knows how long. Keep a backup."}
	case Worn:
		return []string{fmt.Sprintf("It used %d%% of its life. Plan a new one.", some(r.Now.Life))}
	}
	var out []string
	if n := some(r.Now.Unread); n > 0 {
		out = append(out, "It has "+Many(n, "place")+" that it cannot read.")
	}
	if n, was := some(r.Now.Broken), some(r.Before.Broken); n > was {
		line := "It has " + Many(n, "broken place")
		if was > 0 {
			line += fmt.Sprintf(", and it had %s before", Big(was))
		}
		out = append(out, line+".")
	}
	if n, was := some(r.Now.Errors), some(r.Before.Errors); n > was {
		out = append(out, "It lost data or could not read it "+Many(n-was, "time")+".")
	}
	return append(out, "Copy your files from it, then replace it.")
}

// Big writes 1853 as 1,853.
func Big(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func Many(n int64, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return Big(n) + " " + word + "s"
}

// HealthView is what the page of a drive shows.
type HealthView struct {
	Word  string   `json:"word"`
	Tone  string   `json:"tone,omitempty"` // bad, or empty
	Lines []string `json:"lines"`
	At    int64    `json:"at,omitempty"`
	Tool  bool     `json:"tool,omitempty"` // it needs smartmontools
}

// View says it in plain words. It never says "healthy", because one in four dies without a sign.
func (r *Record) View(s Settings, now time.Time) HealthView {
	v := HealthView{At: r.At, Lines: []string{}}
	add := func(line string) { v.Lines = append(v.Lines, line) }
	switch r.Why {
	case NoTool:
		return HealthView{Word: "Needs one more tool", Lines: []string{"Install smartmontools on this server. It asks the drives how they are."}, Tool: true}
	case NoUSB:
		add("Its USB case hides it.")
	case NoRAID:
		add("A RAID card hides it.")
	case NoIdea:
		add("The drive did not say anything that Porchlight understands.")
	}
	if r.Why != "" && r.At == 0 {
		v.Word = "Cannot tell"
		return v
	}
	if r.At == 0 {
		if r.Asleep {
			return HealthView{Word: "Asleep", Lines: []string{"Porchlight looks when it wakes up."}}
		}
		return HealthView{Word: "Not checked yet", Lines: []string{}}
	}
	day := func(t int64) string { return time.Unix(t, 0).In(s.Location()).Format("Jan 2") }
	switch level := r.Level(); level {
	case Failing:
		v.Word, v.Tone = "It says that it is failing", "bad"
		v.Lines = append(v.Lines, r.Reasons(level)...)
	case Bad:
		v.Word, v.Tone = "It may fail soon", "bad"
		v.Lines = append(v.Lines, r.Reasons(level)...)
	case Used:
		v.Word = "It used all of its planned life"
		v.Lines = append(v.Lines, r.Reasons(level)...)
	case Worn:
		v.Word = "Almost worn out"
		v.Lines = append(v.Lines, r.Reasons(level)...)
	default:
		v.Word = "No warnings"
		since := day(max(r.First, r.Changed))
		if n := some(r.Now.Unread); n > 0 {
			add(Many(n, "place") + " that it cannot read, not more since " + since)
		}
		if n := some(r.Now.Broken); n > 0 {
			add(Many(n, "broken place") + ", not more since " + since)
		}
	}
	if n := some(r.Now.Cable) - some(r.Start.Cable); n > 0 {
		add(Many(n, "new error") + " on its cable since " + day(r.First) + ". Check the cable.")
	}
	// Next to a drive that dies, this would only confuse.
	if life := r.Now.Life; life != nil && *life < 90 && Rank(r.Level()) < Rank(Bad) {
		if *life == 0 {
			add("It used less than 1% of its life")
		} else {
			add(fmt.Sprintf("It used %d%% of its life", *life))
		}
	}
	if n := some(r.Now.Hours); n > 0 {
		if n < 72 {
			add("It ran for " + Many(n, "hour"))
		} else {
			add("It ran for " + Many(int64(math.Round(float64(n)/24)), "day"))
		}
	}
	if n := some(r.Now.Cuts); n > 0 {
		add("The power went away " + Many(n, "time") + " without a shutdown")
	}
	if r.Asleep {
		add("It is asleep now, so Porchlight does not wake it")
	}
	return v
}
