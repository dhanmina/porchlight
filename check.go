package main

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const checkTimeout = 8 * time.Second

// Numbers says how hard a server works. Nil means "not known".
type Numbers struct {
	CPU       *float64 `json:"cpu"`
	Memory    *float64 `json:"memory"`
	Disk      *float64 `json:"disk"`
	Heat      *float64 `json:"heat"`
	MemUsed   int64    `json:"memUsed,omitempty"` // bytes
	MemTotal  int64    `json:"memTotal,omitempty"`
	DiskUsed  int64    `json:"diskUsed,omitempty"`
	DiskTotal int64    `json:"diskTotal,omitempty"`
	Uptime    int64    `json:"uptime,omitempty"` // seconds
}

// Result is the answer of one check.
type Result struct {
	OK      bool
	Off     bool // someone turned it off, it did not break
	Unknown bool // nobody could tell, for example when Proxmox does not answer
	Why     string
	MS      *float64
	CertEnd int64 // when the certificate stops working
	Numbers
}

func failed(why string) Result { return Result{Why: why} }

func timed(start time.Time) *float64 {
	ms := float64(time.Since(start).Microseconds()) / 1000
	return &ms
}

// checkThing runs one check. Proxmox and script servers are not checked here.
func checkThing(ctx context.Context, t Thing) Result {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	switch t.Kind {
	case KindInternet:
		return checkInternet(ctx)
	case KindWebsite:
		return checkWebsite(ctx, t)
	case KindPort:
		return checkPort(ctx, t.Address)
	case KindPing:
		return checkPing(ctx, t.Address)
	case KindDNS:
		return checkDNS(ctx, t.Address)
	}
	return Result{Unknown: true}
}

// internetHosts are three companies, so one of them failing is not "no internet".
var internetHosts = []string{"1.1.1.1:443", "8.8.8.8:443", "9.9.9.9:443"}

func checkInternet(ctx context.Context) Result {
	answers := make(chan Result, len(internetHosts))
	for _, host := range internetHosts {
		go func() { answers <- checkPort(ctx, host) }()
	}
	for range internetHosts {
		if r := <-answers; r.OK {
			return r
		}
	}
	return failed("No connection to the outside.")
}

func checkPort(ctx context.Context, address string) Result {
	start := time.Now()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return failed(plainError(err))
	}
	conn.Close()
	return Result{OK: true, MS: timed(start)}
}

func checkWebsite(ctx context.Context, t Thing) Result {
	var certEnd int64
	client := &http.Client{Transport: &http.Transport{
		DisableKeepAlives: true,
		TLSClientConfig: &tls.Config{
			// Home servers often sign their own certificate, so only public names must have a real one.
			InsecureSkipVerify: isLocal(t.Address),
			VerifyConnection: func(c tls.ConnectionState) error {
				if certEnd == 0 && len(c.PeerCertificates) > 0 {
					certEnd = c.PeerCertificates[0].NotAfter.Unix()
				}
				return nil
			},
		},
	}}
	req, err := http.NewRequestWithContext(ctx, "GET", t.Address, nil)
	if err != nil {
		return failed("That address does not work.")
	}
	req.Header.Set("User-Agent", "Porchlight")
	start := time.Now()
	res, err := client.Do(req)
	if err != nil {
		return failed(plainError(err))
	}
	defer res.Body.Close()
	out := Result{MS: timed(start), CertEnd: certEnd}
	if t.Expect == "any" {
		out.OK = true
		return out
	}
	// A page that asks for a login is working.
	login := res.StatusCode == 401 || res.StatusCode == 403
	if res.StatusCode >= 400 && !login {
		out.Why = "It answers with error " + strconv.Itoa(res.StatusCode) + "."
		return out
	}
	if t.Expect != "" {
		page, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		if !strings.Contains(string(page), t.Expect) {
			out.Why = "The page opens, but your words are not on it."
			return out
		}
	}
	out.OK = true
	return out
}

// isLocal tells if an address is inside the home or office.
func isLocal(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	host := u.Hostname()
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

// checkPing sends up to three pings and stops at the first answer.
func checkPing(ctx context.Context, host string) Result {
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil || len(ips) == 0 {
		return failed("That name leads nowhere.")
	}
	conn, to, err := openPing(ips[0])
	if err != nil {
		return failed("This computer does not let Porchlight ping.")
	}
	defer conn.Close()
	id := uint16(rand.Uint32())
	answer := make([]byte, 512)
	for n := uint16(1); n <= 3; n++ {
		start := time.Now()
		if _, err := conn.WriteTo(echo(id, n), to); err != nil {
			return failed(plainError(err))
		}
		conn.SetReadDeadline(start.Add(2 * time.Second))
		for {
			size, from, err := conn.ReadFrom(answer)
			if err != nil {
				break
			}
			// The second way hears every answer on this computer, so check that it is ours.
			_, all := to.(*net.IPAddr)
			ours := !all || (from.String() == to.String() && binary.BigEndian.Uint16(answer[4:]) == id)
			if size >= 8 && answer[0] == 0 && binary.BigEndian.Uint16(answer[6:]) == n && ours {
				return Result{OK: true, MS: timed(start)}
			}
		}
	}
	return failed("It does not answer.")
}

// openPing tries the way that needs no rights first. Docker inside an unprivileged
// container does not allow that one, but it allows the old way.
func openPing(ip net.IP) (net.PacketConn, net.Addr, error) {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, syscall.IPPROTO_ICMP)
	if err == nil {
		file := os.NewFile(uintptr(fd), "ping")
		defer file.Close()
		if conn, err := net.FilePacketConn(file); err == nil {
			return conn, &net.UDPAddr{IP: ip}, nil
		}
	}
	conn, err := net.ListenPacket("ip4:icmp", "0.0.0.0")
	return conn, &net.IPAddr{IP: ip}, err
}

// echo makes one ping packet.
func echo(id, n uint16) []byte {
	p := make([]byte, 16)
	p[0] = 8
	binary.BigEndian.PutUint16(p[4:], id)
	binary.BigEndian.PutUint16(p[6:], n)
	copy(p[8:], "porchlit")
	var sum uint32
	for i := 0; i < len(p); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(p[i:]))
	}
	for sum>>16 != 0 {
		sum = sum&0xffff + sum>>16
	}
	binary.BigEndian.PutUint16(p[2:], ^uint16(sum))
	return p
}

// checkDNS asks a DNS server, like Pi-hole, a real question.
func checkDNS(ctx context.Context, server string) Result {
	if _, _, err := net.SplitHostPort(server); err != nil {
		server = net.JoinHostPort(server, "53")
	}
	resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server)
	}}
	start := time.Now()
	_, err := resolver.LookupIP(ctx, "ip4", "cloudflare.com.")
	if err != nil {
		var dns *net.DNSError
		if errors.As(err, &dns) && dns.IsNotFound {
			return failed("It answers, but cannot find names.")
		}
		return failed("It does not answer questions.")
	}
	return Result{OK: true, MS: timed(start)}
}

func splitPort(address string) (string, int, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", 0, err
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || host == "" {
		return "", 0, errors.New("bad port")
	}
	return host, n, nil
}

// plainError turns a network error into words anyone can read.
func plainError(err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	switch {
	case errors.As(err, &dns):
		return "That name leads nowhere."
	case errors.As(err, &cert):
		return "Its security certificate is not valid."
	case errors.Is(err, syscall.ECONNREFUSED):
		return "The computer answers, but the app is not running."
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "Porchlight cannot reach that computer."
	case errors.Is(err, context.DeadlineExceeded), os.IsTimeout(err):
		return "It does not answer."
	case strings.Contains(err.Error(), "HTTP response to HTTPS"):
		return "It answers with http, not https."
	}
	return "The connection broke."
}
