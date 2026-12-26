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
	h.want(2, "pve: Old disk is gone", "Check its cable")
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
