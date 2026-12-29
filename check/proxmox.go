package check

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/dhanmina/porchlight/model"
)

// Guest is one container, VM or host that Proxmox knows.
type Guest struct {
	Ref    string  `json:"ref"` // like "lxc/104" or "node/pve"
	Name   string  `json:"name"`
	Type   string  `json:"type"` // lxc, qemu or node
	Node   string  `json:"node"`
	Up     bool    `json:"up"`
	Moved  int64   `json:"-"` // bytes that it read and wrote since it started
	Cores  float64 `json:"-"` // of the CPU that it uses now
	Result Result  `json:"-"`
}

// proxmoxSessions makes the next connection cheaper for both sides.
var proxmoxSessions = tls.NewLRUClientSessionCache(8)

var ErrProxmoxCert = errors.New("The certificate of Proxmox is not the one Porchlight knows. If you changed it, connect Proxmox again in Settings.")

// ProxmoxAddress fills in what people leave out: https and port 8006.
func ProxmoxAddress(typed string) (string, error) {
	typed = strings.TrimSpace(typed)
	if !strings.Contains(typed, "://") {
		typed = "https://" + typed
	}
	u, err := url.Parse(typed)
	if err != nil || u.Hostname() == "" {
		return "", errors.New("That is not an address.")
	}
	if u.Port() == "" {
		u.Host += ":8006"
	}
	return "https://" + u.Host, nil
}

// ProxmoxGet asks one question. It trusts the certificate it saw when the owner
// connected, and no other.
func ProxmoxGet(ctx context.Context, link model.ProxmoxLink, secret, path string, into any) (print string, err error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext:       dial,
		TLSClientConfig: &tls.Config{
			ClientSessionCache: proxmoxSessions,
			InsecureSkipVerify: true, // checked by fingerprint just below
			VerifyConnection: func(c tls.ConnectionState) error {
				sum := sha256.Sum256(c.PeerCertificates[0].Raw)
				print = hex.EncodeToString(sum[:])
				if link.Print != "" && link.Print != print {
					return ErrProxmoxCert
				}
				return nil
			},
		},
	}}
	req, err := http.NewRequestWithContext(ctx, "GET", link.Address+"/api2/json"+path, nil)
	if err != nil {
		return "", errors.New("That is not an address.")
	}
	req.Header.Set("Authorization", "PVEAPIToken="+link.User+"="+secret)
	res, err := client.Do(req)
	if errors.Is(err, ErrProxmoxCert) {
		return print, ErrProxmoxCert
	}
	if err != nil {
		return print, errors.New(PlainError(err))
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == 401:
		return print, errors.New("Proxmox does not accept that key.")
	case res.StatusCode != 200:
		return print, fmt.Errorf("Proxmox answers with error %d.", res.StatusCode)
	}
	answer := struct{ Data any }{into}
	if err := json.NewDecoder(res.Body).Decode(&answer); err != nil {
		return print, errors.New("That does not look like Proxmox.")
	}
	return print, nil
}

// AskProxmox lists everything in Proxmox with one question.
func AskProxmox(ctx context.Context, link model.ProxmoxLink, secret string) (guests []Guest, print string, err error) {
	var answer []struct {
		ID, Type, Name, Node, Status, Storage string
		CPU, MaxCPU                           float64
		DiskRead, DiskWrite                   int64
		MaxMem, Mem, MaxDisk, Disk, Uptime    int64
		Template                              int
	}
	if print, err = ProxmoxGet(ctx, link, secret, "/cluster/resources", &answer); err != nil {
		return nil, print, err
	}
	storages := map[string][]model.Drive{}
	for _, d := range answer {
		if d.Type == "storage" && d.Status == "available" && d.MaxDisk > 0 {
			storages[d.Node] = append(storages[d.Node], model.Drive{ID: "storage-" + d.Storage, Name: d.Storage, Kind: model.DriveStorage, Used: d.Disk, Total: d.MaxDisk, Disk: model.Share(d.Disk, d.MaxDisk)})
		}
	}
	for _, d := range answer {
		if (d.Type != "lxc" && d.Type != "qemu" && d.Type != "node") || d.Template == 1 {
			continue
		}
		g := Guest{Ref: d.ID, Name: d.Name, Type: d.Type, Node: d.Node, Moved: d.DiskRead + d.DiskWrite, Cores: d.CPU * d.MaxCPU}
		if d.Type == "node" {
			g.Name = d.Node
		}
		g.Up = d.Status == "running" || d.Status == "online"
		if g.Up {
			n := model.Numbers{Uptime: d.Uptime, MemUsed: d.Mem, MemTotal: d.MaxMem, DiskUsed: d.Disk, DiskTotal: d.MaxDisk}
			cpu := d.CPU * 100
			n.CPU = &cpu
			n.Memory = model.Share(d.Mem, d.MaxMem)
			n.Disk = model.Share(d.Disk, d.MaxDisk) // Proxmox cannot see inside a VM's disk
			g.Result = Result{OK: true, Numbers: n}
		} else {
			g.Result = Result{Why: "Turned off in Proxmox.", Off: true}
			if d.Type == "node" {
				g.Result = Failed("This Proxmox host is offline.")
			}
		}
		if d.Type == "node" {
			g.Result.Drives = storages[d.Node]
		}
		guests = append(guests, g)
	}
	return guests, print, nil
}

// ProxmoxResults matches the answer to the things we watch.
func ProxmoxResults(things []model.Thing, guests []Guest, err error) map[string]Result {
	byRef := map[string]Guest{}
	for _, g := range guests {
		byRef[g.Ref] = g
	}
	out := map[string]Result{}
	for _, t := range things {
		if t.Kind != model.KindProxmox {
			continue
		}
		g, found := byRef[t.Address]
		switch {
		case err != nil && strings.HasPrefix(t.Address, "node/"):
			out[t.ID] = Failed("Proxmox: " + err.Error())
		case err != nil:
			out[t.ID] = Result{Unknown: true, Why: "Proxmox does not answer, so nobody can tell."}
		case !found:
			out[t.ID] = Failed("Proxmox does not have it any more.")
		default:
			out[t.ID] = g.Result
		}
	}
	return out
}
