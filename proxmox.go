package main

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
	"time"
)

// Guest is one container, VM or host that Proxmox knows.
type Guest struct {
	Ref    string `json:"ref"` // like "lxc/104" or "node/pve"
	Name   string `json:"name"`
	Type   string `json:"type"` // lxc, qemu or node
	Node   string `json:"node"`
	Up     bool   `json:"up"`
	Result Result `json:"-"`
}

// proxmoxSessions makes the next connection cheaper for both sides.
var proxmoxSessions = tls.NewLRUClientSessionCache(8)

var errProxmoxCert = errors.New("The certificate of Proxmox is not the one Porchlight knows. If you changed it, connect Proxmox again in Settings.")

// proxmoxAddress fills in what people leave out: https and port 8006.
func proxmoxAddress(typed string) (string, error) {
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

// proxmoxGet asks one question. It trusts the certificate it saw when the owner
// connected, and no other.
func proxmoxGet(ctx context.Context, link ProxmoxLink, secret, path string, into any) (print string, err error) {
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
					return errProxmoxCert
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
	if errors.Is(err, errProxmoxCert) {
		return print, errProxmoxCert
	}
	if err != nil {
		return print, errors.New(plainError(err))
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

// askProxmox lists everything in Proxmox with one question.
func askProxmox(ctx context.Context, link ProxmoxLink, secret string) (guests []Guest, print string, err error) {
	var answer []struct {
		ID, Type, Name, Node, Status, Storage string
		CPU                                   float64
		MaxMem, Mem, MaxDisk, Disk, Uptime    int64
		Template                              int
	}
	if print, err = proxmoxGet(ctx, link, secret, "/cluster/resources", &answer); err != nil {
		return nil, print, err
	}
	storages := map[string][]Drive{}
	for _, d := range answer {
		if d.Type == "storage" && d.Status == "available" && d.MaxDisk > 0 {
			storages[d.Node] = append(storages[d.Node], Drive{ID: "storage-" + d.Storage, Name: d.Storage, Kind: driveStorage, Used: d.Disk, Total: d.MaxDisk, Disk: share(d.Disk, d.MaxDisk)})
		}
	}
	for _, d := range answer {
		if (d.Type != "lxc" && d.Type != "qemu" && d.Type != "node") || d.Template == 1 {
			continue
		}
		g := Guest{Ref: d.ID, Name: d.Name, Type: d.Type, Node: d.Node}
		if d.Type == "node" {
			g.Name = d.Node
		}
		g.Up = d.Status == "running" || d.Status == "online"
		if g.Up {
			n := Numbers{Uptime: d.Uptime, MemUsed: d.Mem, MemTotal: d.MaxMem, DiskUsed: d.Disk, DiskTotal: d.MaxDisk}
			cpu := d.CPU * 100
			n.CPU = &cpu
			n.Memory = share(d.Mem, d.MaxMem)
			n.Disk = share(d.Disk, d.MaxDisk) // Proxmox cannot see inside a VM's disk
			g.Result = Result{OK: true, Numbers: n}
		} else {
			g.Result = Result{Why: "Turned off in Proxmox.", Off: true}
			if d.Type == "node" {
				g.Result = failed("This Proxmox host is offline.")
			}
		}
		if d.Type == "node" {
			g.Result.Drives = storages[d.Node]
		}
		guests = append(guests, g)
	}
	return guests, print, nil
}

func share(used, total int64) *float64 {
	if used <= 0 || total <= 0 {
		return nil
	}
	v := float64(used) / float64(total) * 100
	return &v
}

// proxmoxResults matches the answer to the things we watch.
func proxmoxResults(things []Thing, guests []Guest, err error) map[string]Result {
	byRef := map[string]Guest{}
	for _, g := range guests {
		byRef[g.Ref] = g
	}
	out := map[string]Result{}
	for _, t := range things {
		if t.Kind != KindProxmox {
			continue
		}
		g, found := byRef[t.Address]
		switch {
		case err != nil && strings.HasPrefix(t.Address, "node/"):
			out[t.ID] = failed("Proxmox: " + err.Error())
		case err != nil:
			out[t.ID] = Result{Unknown: true, Why: "Proxmox does not answer, so nobody can tell."}
		case !found:
			out[t.ID] = failed("Proxmox does not have it any more.")
		default:
			out[t.ID] = g.Result
		}
	}
	return out
}

// Report is what the small script sends from a server.
type Report struct {
	At      time.Time
	Script  int  // version of the script
	Waiting bool // Porchlight just started, nothing came yet
	Numbers
}
