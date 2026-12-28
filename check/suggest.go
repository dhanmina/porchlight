package check

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/model"
)

var publicDNS = map[string]string{
	"1.1.1.1": "Cloudflare DNS", "1.0.0.1": "Cloudflare DNS", "8.8.8.8": "Google DNS", "8.8.4.4": "Google DNS", "9.9.9.9": "Quad9 DNS",
}

var waysInNames = map[int]string{21: "FTP", 22: "SSH", 25: "Mail", 80: "Web page", 443: "Web page", 445: "Files", 548: "Files", 631: "Printer", 3389: "Remote desktop", 5900: "Screen sharing"}

// NameFor suggests what to call a device, a port or a DNS server, because an address is no
// name. on is the server where it runs, when somebody knows it.
func NameFor(ctx context.Context, t model.Thing, on string) string {
	host := HostOf(t)
	short := host
	if ip := net.ParseIP(host); ip != nil && ip.To4() != nil {
		short = host[strings.LastIndex(host, "."):]
	}
	switch t.Kind {
	case model.KindDNS:
		if name := publicDNS[host]; name != "" {
			return name
		}
		ctx, stop := context.WithTimeout(ctx, 2*time.Second)
		defer stop()
		if PageTitle(ctx, "http://"+host+"/admin") == "Pi-hole" {
			return "Pi-hole"
		}
		return "DNS server " + short
	case model.KindPort:
		_, number, _ := net.SplitHostPort(t.Address)
		port, _ := strconv.Atoi(number)
		name := KnownPorts[port]
		if name == "" {
			name = waysInNames[port]
		}
		if name == "" {
			name = "Port " + number
		}
		if on == "" {
			on = short
		}
		return name + " on " + on
	}
	if name := nameInNetwork(ctx, host); name != "" {
		return name
	}
	if short == ".1" || short == ".254" {
		return "Router"
	}
	return "Device " + short
}

// nameInNetwork is what the DNS server at home calls it, like "printer" for printer.lan.
func nameInNetwork(ctx context.Context, host string) string {
	if net.ParseIP(host) == nil {
		name, _, _ := strings.Cut(host, ".")
		return name
	}
	ctx, stop := context.WithTimeout(ctx, time.Second)
	defer stop()
	names, err := net.DefaultResolver.LookupAddr(ctx, host)
	if err != nil || len(names) == 0 {
		return ""
	}
	name, _, _ := strings.Cut(names[0], ".")
	if len(name) < 2 || len(name) > 40 || strings.ContainsAny(name, "_") || strings.HasPrefix(name, strings.ReplaceAll(host, ".", "-")) {
		return ""
	}
	return name
}
