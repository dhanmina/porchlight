package check

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Many homes use one DNS server, like Pi-hole, for every name. If that one is down,
// Porchlight must still find Telegram, or it cannot say that Pi-hole is down.
var (
	NormalDNS = net.DefaultResolver
	BackupDNS = []*net.Resolver{AskDNS("1.1.1.1:53"), AskDNS("8.8.8.8:53")}
)

var errBlocked = errors.New("blocked by the DNS server")

func AskDNS(server string) *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server)
	}}
}

// FindIPs asks the normal DNS server first. Only when that one does not answer, and
// only for public names, it asks another one. A "no" is a real answer.
func FindIPs(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	ips, err := lookup(ctx, NormalDNS, host)
	if err == nil {
		// Pi-hole answers with an empty address when it blocks a name.
		if ips[0].IsUnspecified() {
			return nil, errBlocked
		}
		return ips, nil
	}
	if noSuchName(err) || IsLocalHost(host) {
		return nil, err
	}
	for _, dns := range BackupDNS {
		if ips, second := lookup(ctx, dns, host); second == nil {
			return ips, nil
		} else if noSuchName(second) {
			return nil, second
		}
	}
	return nil, err
}

func noSuchName(err error) bool {
	var dns *net.DNSError
	return errors.As(err, &dns) && dns.IsNotFound
}

func lookup(ctx context.Context, dns *net.Resolver, host string) ([]net.IP, error) {
	ctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	ips, err := dns.LookupIP(ctx, "ip4", host)
	if err != nil || len(ips) == 0 {
		if more, second := dns.LookupIP(ctx, "ip6", host); second == nil && len(more) > 0 {
			return more, nil
		}
		if err == nil {
			err = &net.DNSError{Err: "no address", Name: host, IsNotFound: true}
		}
		return nil, err
	}
	return ips, nil
}

// dial connects to a name or an address, and finds names with findIPs.
func dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := FindIPs(ctx, host)
	if err != nil {
		return nil, err
	}
	var conn net.Conn
	for _, ip := range ips[:min(len(ips), 3)] {
		if conn, err = (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port)); err == nil {
			return conn, nil
		}
	}
	return nil, err
}

var messageHTTP = &http.Client{
	Transport:     &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: dial, IdleConnTimeout: time.Minute},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// IsLocal tells if an address is inside the home or office.
func IsLocal(address string) bool {
	u, err := url.Parse(address)
	return err == nil && IsLocalHost(u.Hostname())
}

func IsLocalHost(host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || tailscale.Contains(ip)
	}
	for _, end := range []string{".lan", ".local", ".home", ".internal", ".home.arpa", ".ts.net"} {
		if strings.HasSuffix(host, end) {
			return true
		}
	}
	return !strings.Contains(host, ".")
}

var _, tailscale, _ = net.ParseCIDR("100.64.0.0/10")
