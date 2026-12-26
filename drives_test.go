package main

import (
	"strings"
	"testing"
	"time"
)

const gb = 1 << 30

func heatOf(v float64) *float64 { return &v }

func TestDrives(t *testing.T) {
	h := newHouse(t)
	script := []Drive{
		{ID: "1", Name: "Fast NVMe", Kind: driveNVMe, Used: 20 * gb, Total: 66 * gb, Heat: heatOf(60)},
		{ID: "2", Name: "Old disk", Kind: driveHDD, Used: 91 * gb, Total: 435 * gb, Heat: heatOf(50)},
	}
	proxmox := []Drive{
		{ID: "storage-local", Name: "local", Kind: driveStorage, Used: 20 * gb, Total: 69 * gb},
		{ID: "storage-lvm", Name: "local-lvm", Kind: driveStorage, Used: 30 * gb, Total: 140 * gb},
		{ID: "storage-hdd", Name: "storage-hdd", Kind: driveStorage, Used: 91 * gb, Total: 457 * gb},
	}
	merged := mergeDrives(script, proxmox)
	if len(merged) != 3 || merged[2].Name != "local-lvm" || int(*merged[1].Disk) != 20 {
		t.Fatalf("%+v", merged)
	}

	missing := false
	pass := func(long time.Duration) {
		h.app.mu.Lock()
		h.app.reports["pve"] = Report{At: h.now, Script: 2, Numbers: Numbers{Heat: heatOf(45), Drives: script}}
		h.app.mu.Unlock()
		for end := h.now.Add(long); h.now.Before(end); h.now = h.now.Add(20 * time.Second) {
			now := script
			if missing {
				now = script[:1]
			}
			mem := 40.0
			r := map[string]Result{"pve": {OK: true, Numbers: Numbers{Memory: &mem}}, "media": {OK: true, Numbers: Numbers{Memory: &mem}}}
			h.app.mu.Lock()
			h.app.reports["pve"] = Report{At: h.now, Script: 2, Numbers: Numbers{Heat: heatOf(45), Drives: now}}
			h.app.reports["media"] = Report{At: h.now, Script: 2, Numbers: Numbers{Heat: heatOf(99), Drives: now}}
			h.app.addReports(r, h.now)
			h.app.judge(r, h.now)
			h.app.store.add(h.now, r)
			h.app.mu.Unlock()
			h.app.sendAll(t.Context(), h.now)
		}
	}
	pass(5 * time.Minute)
	h.want(0) // 60 is fine for an NVMe, and media only repeats its host
	script[1].Heat = heatOf(57)
	pass(3 * time.Minute)
	h.want(1, "pve: Old disk is hot (57 °C)")
	forty := 60
	h.app.settings.Things[1].OwnDrives = map[string]Limits{"2": {Heat: &forty}}
	pass(time.Minute)
	h.want(1, "pve: Old disk is fine again")

	missing = true
	pass(5 * time.Minute)
	h.want(2, "pve: Old disk is gone", "Check the cables")
	h.app.store.forgetDrive("pve", "2")
	pass(time.Minute)
	h.want(2, "not watched any more")

	line, _ := h.app.store.line(driveKey("pve", "1"), "heat", Span{5 * time.Minute, stepRaw, 20}, h.now)
	if line[3] == nil || *line[3] != 60 {
		t.Fatal("a drive has no history")
	}
	if h.app.states["media"].Heat != nil || len(h.app.states["media"].Drives) != 0 {
		t.Fatal("a container has no temperature of its own")
	}
	h.app.store.clear("pve")
	if h.app.store.knows(driveKey("pve", "1")) || h.app.store.knows("pve") {
		t.Fatal("not everything was cleared")
	}
}

func TestClearHistory(t *testing.T) {
	h := newHouse(t)
	h.now = time.Now().Add(-20 * time.Minute)
	b := openBrowser(t, h.app)
	b.call("POST", "/api/start", map[string]string{"password": "long enough"}, 200)
	h.pass(time.Minute)
	h.fail["jelly"] = true
	h.pass(5 * time.Minute)
	h.fail["jelly"] = false
	h.pass(5 * time.Minute)
	b.call("POST", "/api/things/jelly/clear", nil, 200)
	page := b.call("GET", "/api/things/jelly", nil, 200)
	if !strings.Contains(page, `"downs":0`) || !strings.Contains(page, "History cleared") || strings.Contains(page, `"start"`) {
		t.Fatal(page)
	}
	if o, _ := h.app.settings.thing("jelly"); o.RunsOn != "media" || o.Cleared == 0 {
		t.Fatal("the settings are gone too")
	}
}

func TestManyHotDrives(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	st := h.app.states["pve"]
	pve, _ := h.app.settings.thing("pve")
	run := func(a, b float64) {
		st.Drives = []Drive{{ID: "1", Name: "Disk one", Kind: driveHDD, Heat: heatOf(a)}, {ID: "2", Name: "Disk two", Kind: driveHDD, Heat: heatOf(b)}}
		for range 10 {
			h.now = h.now.Add(20 * time.Second)
			h.app.judgeDrives(pve, st, h.now)
		}
		h.app.sendAll(t.Context(), h.now)
	}
	// Before v1.5 every drive had its own problem.
	h.app.openProblem(&Problem{Thing: "pve", Name: "pve: Disk one", Kind: isHeat, Graph: "1", Start: h.now.Unix(), Value: 58, Limit: 55})
	run(58, 40)
	h.want(1, "pve: Disk one is hot (58 °C)")
	run(59, 61)
	h.want(1, "2 drives in pve are hot (61 °C)", "Disk one: 59 °C", "Disk two: 61 °C")
	run(40, 61)
	h.want(1, "pve: Disk two is hot (61 °C)")
	run(40, 40)
	h.want(1, "pve: Disk two is fine again")
}

func TestShownDrive(t *testing.T) {
	s := normalSettings()
	full := func(v float64) *float64 { return &v }
	pve := Thing{ID: "pve", Kind: KindProxmox, Address: "node/pve"}
	n := Numbers{Disk: full(11), DiskUsed: 7 * gb, DiskTotal: 68 * gb, Drives: []Drive{
		{ID: "1", Name: "NVMe", Kind: driveNVMe, Used: 7 * gb, Total: 66 * gb, Disk: full(11), Heat: full(44)},
		{ID: "2", Name: "Toshiba", Kind: driveHDD, Used: 130 * gb, Total: 435 * gb, Disk: full(30), Heat: full(45)},
		{ID: "3", Name: "local-lvm", Kind: driveStorage, Used: 75 * gb, Total: 141 * gb, Disk: full(53)},
	}}
	is := func(name string, disk float64, heat *float64, how string, hot bool) {
		t.Helper()
		got := s.show(pve, n)
		sameHeat := got.Heat == nil && heat == nil || got.Heat != nil && heat != nil && *got.Heat == *heat
		if got.Name != name || *got.Disk != disk || !sameHeat || got.Full != how || got.Hot != hot {
			t.Fatalf("%+v", got)
		}
	}
	is("", 11, full(44), "", false)
	n.Drives[2].Disk = full(81)
	is("local-lvm", 81, nil, "almost", false)
	n.Drives[1].Heat = full(58) // too hot is worse than almost full
	is("Toshiba", 30, full(58), "", true)
	n.Drives[2].Disk, n.Drives[1].Heat = full(53), full(45)
	pve.MainDrive = "2"
	is("", 30, full(45), "", false)
}

func TestSameModel(t *testing.T) {
	got := mergeDrives([]Drive{{ID: "1", Dev: "sda", Name: "IronWolf"}, {ID: "2", Dev: "sdb", Name: "IronWolf"}, {ID: "3", Dev: "sdc", Name: "Other"}}, nil)
	if got[0].Name != "IronWolf (sda)" || got[1].Name != "IronWolf (sdb)" || got[2].Name != "Other" {
		t.Fatalf("%+v", got)
	}
}
