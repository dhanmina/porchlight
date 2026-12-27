package check

import (
	"cmp"
	"context"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/dhanmina/porchlight/model"
)

// GuestAddresses asks for the addresses of one container or VM. A VM only
// knows them when the guest agent is installed in it.
func GuestAddresses(ctx context.Context, link model.ProxmoxLink, secret string, g Guest) []string {
	path := "/nodes/" + url.PathEscape(g.Node) + "/" + g.Ref
	var out []string
	keep := func(text string) {
		ip := net.ParseIP(strings.Split(text, "/")[0])
		if ip != nil && ip.To4() != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !slices.Contains(out, ip.String()) {
			out = append(out, ip.String())
		}
	}
	if g.Type == "lxc" {
		var cards []struct{ Inet string }
		if _, err := ProxmoxGet(ctx, link, secret, path+"/interfaces", &cards); err == nil {
			for _, c := range cards {
				keep(c.Inet)
			}
		}
		return out
	}
	var answer struct {
		Result []struct {
			IPs []struct {
				Address string `json:"ip-address"`
			} `json:"ip-addresses"`
		}
	}
	if _, err := ProxmoxGet(ctx, link, secret, path+"/agent/network-get-interfaces", &answer); err == nil {
		for _, c := range answer.Result {
			for _, ip := range c.IPs {
				keep(ip.Address)
			}
		}
	}
	return out
}

// HostOf is the address of a thing without its port.
func HostOf(t model.Thing) string {
	switch t.Kind {
	case model.KindWebsite:
		if u, err := url.Parse(t.Address); err == nil {
			return u.Hostname()
		}
	case model.KindPort:
		host, _, _ := model.SplitPort(t.Address)
		return host
	case model.KindPing:
		return t.Address
	case model.KindDNS:
		if host, _, err := net.SplitHostPort(t.Address); err == nil {
			return host
		}
		return t.Address
	}
	return ""
}

// Past is one moment that Proxmox remembers.
type Past struct {
	Time                                   Amount
	CPU, Mem, MaxMem, Disk, MaxDisk        *Amount
	MemUsed, MemTotal, RootUsed, RootTotal *Amount
}

// Percents are the CPU, the memory and the disk of that moment.
func (p Past) Percents() (cpu, memory, disk *float64) {
	percent := func(used, total *Amount) *float64 {
		if used == nil || total == nil {
			return nil
		}
		return model.Share(int64(*used), int64(*total))
	}
	if p.CPU != nil {
		v := float64(*p.CPU) * 100
		cpu = &v
	}
	return cpu, percent(cmp.Or(p.Mem, p.MemUsed), cmp.Or(p.MaxMem, p.MemTotal)), percent(cmp.Or(p.Disk, p.RootUsed), cmp.Or(p.MaxDisk, p.RootTotal))
}

func RrdPath(g Guest) string {
	path := "/nodes/" + url.PathEscape(g.Node)
	if g.Type != "node" {
		path += "/" + g.Ref
	}
	return path + "/rrddata"
}

// amount is a number that Proxmox sometimes writes as text.
type Amount float64

func (n *Amount) UnmarshalJSON(data []byte) error {
	v, err := strconv.ParseFloat(strings.Trim(string(data), `"`), 64)
	*n = Amount(v)
	return err
}
