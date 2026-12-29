package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

func TestBackups(t *testing.T) {
	h := newHouse(t)
	h.app.settings.Things = append(h.app.settings.Things, model.Thing{ID: "files", Name: "files", Kind: model.KindProxmox, Address: "lxc/105", Added: h.now.AddDate(0, -2, 0).Unix()})
	media, _ := h.app.settings.Thing("media")
	number := strings.TrimPrefix(media.Address, "lxc/")
	left, bad := `{"vmid":105}`, false
	day := func(n int) int64 { return h.now.AddDate(0, 0, -n).Unix() }
	asked := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data := "[]"
		switch {
		case strings.HasSuffix(r.URL.Path, "/cluster/backup"):
			data = `[{"enabled":1,"type":"vzdump"}]`
		case strings.HasSuffix(r.URL.Path, "not-backed-up"):
			data = "[" + left + "]"
		case strings.HasSuffix(r.URL.Path, "/tasks"):
			data = fmt.Sprintf(`[{"upid":"UPID:a:","endtime":%d},{"upid":"UPID:b:","endtime":%d}`, day(5), day(3))
			if bad {
				data += fmt.Sprintf(`,{"upid":"UPID:c:","endtime":%d}`, day(0))
			}
			data += "]"
		case strings.Contains(r.URL.Path, "UPID:a:"):
			asked++
			data = `[{"n":1,"t":"INFO: Finished Backup of VM 105 (00:01:02)"}]`
		case strings.Contains(r.URL.Path, "UPID:b:"):
			data = `[{"n":1,"t":"INFO: Starting Backup of VM ` + number + ` (lxc)"},{"n":2,"t":"INFO: Finished Backup of VM ` + number + ` (00:00:21)"}]`
		case strings.Contains(r.URL.Path, "UPID:c:"):
			data = `[{"n":1,"t":"ERROR: Backup of VM ` + number + ` failed - no space left on device"}]`
		}
		fmt.Fprint(w, `{"data":`+data+`}`)
	}))
	defer server.Close()
	h.app.settings.Proxmox = model.ProxmoxLink{Address: server.URL, User: "x@pve!read"}
	h.app.guests = []check.Guest{{Ref: "node/pve", Name: "pve", Type: "node", Up: true}, {Ref: media.Address, Type: "lxc"}, {Ref: "lxc/105", Type: "lxc"}}
	look := func() {
		h.app.readBackups(t.Context(), h.now)
		h.app.mu.Lock()
		h.app.judgeBackups(h.now)
		h.app.mu.Unlock()
		h.app.sendAll(t.Context(), h.now)
	}
	h.app.settings.Alerts.Remind = 0
	look()
	h.want(0)
	if u := h.app.unsaved(); len(u) != 1 || u[0].Thing != "files" || u[0].Last != day(5) {
		t.Fatalf("%+v", u)
	}
	h.app.settings.NoBackup = []string{"files"}
	if len(h.app.unsaved()) != 0 {
		t.Fatal("it asks again")
	}
	bad = true
	look()
	h.want(1, "media has no fresh backup", "no space left")
	if asked != 1 {
		t.Fatal("it reads the same log again")
	}
	left = "" // files is in a job now, but the job did not work for ten days
	h.now = h.now.AddDate(0, 0, 4)
	look()
	h.want(1, "2 servers have no fresh backup", "The last one of files is from")
	known := h.app.backups
	h.app.backups = Backups{} // Porchlight just started, and does not know anything yet
	h.app.judgeBackups(h.now)
	h.app.sendAll(t.Context(), h.now)
	h.want(1, "2 servers have no fresh backup")
	h.app.backups = known
	h.app.settings.Alerts.Backup = 0
	look()
	h.want(1, "The backups are fine again")
	h.app.settings.Alerts.Backup = 8
	h.app.settings.Paused["media"], h.app.settings.Paused["files"] = forever, forever
	look()
	h.want(1)
}

func TestLately(t *testing.T) {
	h := newHouse(t)
	h.now = time.Now().Add(-time.Hour)
	h.pass(time.Minute)
	h.fail["media"], h.fail["jelly"] = true, true
	h.pass(5 * time.Minute)
	h.fail["media"], h.fail["jelly"] = false, false
	h.pass(5 * time.Minute)
	h.app.store.AddNote("media", "Restarted", h.now)
	h.app.store.AddNote("pve", "Restarted", h.now.Add(-20*time.Second))
	list, err := h.app.lately(nil, h.now)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %+v", err, list)
	}
	if list[0].Text != "pve and 1 other restarted" || list[1].Text != "media was down for 5 minutes" {
		t.Fatalf("%+v", list)
	}
}

func TestDriveGraphAlert(t *testing.T) {
	h := newHouse(t)
	h.pass(time.Minute)
	h.app.settings.Graphs = []model.Graph{{ID: "g", What: "heat", Things: []string{"pve", "pve:7"}, Warn: true, Side: "above", Limit: 40}}
	h.app.states["pve"].Drives = []model.Drive{{ID: "7", Name: "Old disk", Heat: heatOf(45)}}
	for range 10 {
		h.now = h.now.Add(20 * time.Second)
		h.app.judgeGraphs(h.now)
	}
	h.app.sendAll(t.Context(), h.now)
	h.want(1, "pve: Old disk: temperature is above 40 °C")
}
