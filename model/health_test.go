package model

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sample(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func is(v *int64, want int64) bool { return v != nil && *v == want }

func TestReadHealth(t *testing.T) {
	read := func(name string) Health { t.Helper(); return ReadHealth(sample(t, name)) }
	if h := read("hdd-failing.json"); !h.Fails || !is(h.Broken, 1975) || !is(h.Unread, 8) || h.Errors != nil {
		t.Fatalf("%+v", h)
	}
	if h := read("hdd-387-broken.json"); h.Fails || !is(h.Broken, 387) {
		t.Fatalf("%+v", h)
	}
	if h := read("nvme-7-lost.json"); h.Fails || !is(h.Errors, 7) || !is(h.Life, 3) || !is(h.Cuts, 10) {
		t.Fatalf("%+v", h)
	}
	if h := read("nvme-warning.json"); !h.Fails {
		t.Fatalf("%+v", h)
	}
	if h := read("sas-260-broken.json"); h.Fails || !is(h.Broken, 260) {
		t.Fatalf("%+v", h)
	}
	if h := read("ssd-kingston.json"); h.Fails || h.Why != "" || h.Broken != nil {
		t.Fatalf("%+v", h)
	}
	if h := read("nvme-75-used.json"); !is(h.Life, 75) {
		t.Fatalf("%+v", h)
	}
	if h := read("old-text.txt"); h.Fails || !is(h.Broken, 3) || !is(h.Unread, 24) || !is(h.Hours, 28741) || h.Why != "" {
		t.Fatalf("%+v", h)
	}
	for text, want := range map[string]Health{
		"": {Why: NoTool}, "no smartctl": {Why: NoTool},
		"/dev/sda: Unknown USB bridge [0x152d:0x0583 (0x214)]":                                                  {Why: NoUSB},
		"Smartctl open device: /dev/sda failed: DELL or MegaRaid controller, please try adding '-d megaraid,N'": {Why: NoRAID},
		"Device is in STANDBY mode, exit(2)":                                                                    {Asleep: true},
		`{"smartctl":{"messages":[{"string":"Device is in SLEEP mode, exit(2)","severity":"information"}]}}`:    {Asleep: true},
		`{"smartctl":{"messages":[{"string":"/dev/sdb: Unknown USB bridge [0x152d]","severity":"error"}]}}`:     {Why: NoUSB},
		"{broken": {Why: NoIdea}, "hello": {Why: NoIdea}, "SMART Health Status: OK": {},
		"SMART Health Status: FIRMWARE IMPENDING FAILURE [asc=5d]": {Fails: true},
		"Critical Warning:                   0x02":                 {}, "Critical Warning: 0x04": {Fails: true},
		`{"smart_status":{"passed":false},"nvme_smart_health_information_log":{"critical_warning":2}}`:                 {}, // only hot
		`{"smart_status":{"passed":true},"ata_smart_attributes":{"table":[{"id":5,"raw":{"value":281474976710655}}]}}`: {},
	} {
		if h := ReadHealth(text); h != want {
			t.Fatalf("%q: %+v", text, h)
		}
	}
	for _, name := range []string{"usb-no-answer.json", "raid-card.json"} {
		if h := read(name); h.Why == "" || h.Fails {
			t.Fatalf("%s: %+v", name, h)
		}
	}
}

// With SMART=folder it reads every real output in there. Nothing may look like a failing
// drive that is not one.
func TestManyRealDrives(t *testing.T) {
	folder := os.Getenv("SMART")
	if folder == "" {
		t.Skip("no folder with real outputs")
	}
	all, failing := 0, []string{}
	filepath.WalkDir(folder, func(path string, d os.DirEntry, _ error) error {
		if !strings.HasSuffix(path, ".json") || !strings.Contains(path, "testdata") {
			return nil
		}
		data, _ := os.ReadFile(path)
		if !strings.Contains(string(data), `"smart_status"`) {
			return nil
		}
		all++
		r := Record{}
		now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
		for range 40 {
			r.Take(ReadHealth(string(data)), now)
			now = now.Add(25 * time.Hour)
		}
		if r.Level() != "" {
			failing = append(failing, filepath.Base(path)+" "+r.Level())
		}
		return nil
	})
	t.Log(all, "outputs,", failing)
	if len(failing) > 4 {
		t.Fatal("too many")
	}
}

// days plays what a drive says once a day, or once an hour when we look closer.
type play struct {
	r   Record
	now time.Time
}

func (p *play) next(h Health) string {
	p.r.Take(h, p.now)
	p.now = time.Unix(p.r.Next, 0).Add(time.Minute)
	return p.r.Level()
}

func n(v int64) *int64 { return &v }

func TestLifeOfADrive(t *testing.T) {
	start := func() *play { return &play{now: time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)} }
	p := start()
	if p.next(Health{Broken: n(387)}) != "" || !p.r.WasBroken() || p.next(Health{Broken: n(387)}) != "" {
		t.Fatal("what was there before is no warning")
	}
	if p.next(Health{Broken: n(388)}) != "" || p.r.Doubt == 0 || p.r.Next-p.r.At > 3700 {
		t.Fatal("one look is not enough")
	}
	if p.next(Health{Broken: n(388)}) != Bad {
		t.Fatal("twice is")
	}
	if got := strings.Join(p.r.Reasons(Bad), " "); got != "It has 388 broken places, and it had 387 before. Copy your files from it, then replace it." {
		t.Fatal(got)
	}
	days := 0
	for p.next(Health{Broken: n(388)}) == Bad {
		days++
	}
	if since := p.r.At - p.r.Changed; since < 30*86400 || since > 31*86400 || p.r.Broke == false {
		t.Fatal("30 days without more", since/86400, days)
	}

	p = start() // a strange number that goes away
	p.next(Health{Unread: n(0)})
	p.next(Health{Unread: n(8)})
	if p.next(Health{Unread: n(0)}) != "" || p.r.Doubt != 0 {
		t.Fatal("it was only once")
	}
	p.next(Health{Unread: n(8)})
	if p.next(Health{Unread: n(8)}) != Bad {
		t.Fatal("now it is sure")
	}
	from := p.now
	for p.next(Health{Unread: n(0)}) == Bad {
	}
	if long := time.Unix(p.r.At, 0).Sub(from); long < 23*time.Hour || long > 28*time.Hour {
		t.Fatal("a day without them", long)
	}
	for range 50 { // it jumps between 0 and 8, and that is known
		if p.next(Health{Unread: n(8)}) != "" || p.next(Health{Unread: n(0)}) != "" {
			t.Fatal("again and again")
		}
	}
	p.next(Health{Unread: n(9)})
	if p.next(Health{Unread: n(9)}) != Bad {
		t.Fatal("more than ever is new")
	}
	if p.next(Health{Fails: true}) != Failing || p.next(Health{Asleep: true}) != Failing || p.next(Health{Why: NoIdea}) != Failing {
		t.Fatal("a sleeping drive is not better")
	}
	p = start()
	for used, want := range map[int64]string{89: "", 90: Worn, 99: Worn, 100: Used, 255: Used} {
		if got := p.next(Health{Life: n(used)}); got != want {
			t.Fatal(used, got)
		}
	}
	p = start()
	p.next(Health{Cable: n(3118119)})
	if p.next(Health{Cable: n(4000000)}) != "" || p.next(Health{Cable: n(5000000)}) != "" {
		t.Fatal("a cable is no reason for a message")
	}
	if v := p.r.View(Settings{}, p.now); v.Word != "No warnings" || !strings.Contains(strings.Join(v.Lines, "|"), "1,881,881 new errors on its cable since Dec 28. Check the cable.") {
		t.Fatalf("%+v", v)
	}
}
