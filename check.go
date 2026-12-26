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
	Drives    []Drive  `json:"drives,omitempty"`
}

// Result is the answer of one check.
type Result struct {
	OK      bool
	Off     bool // someone turned it off, it did not break
	Unknown bool // nobody could tell, for example when Proxmox does not answer
	Why     string
	MS      *float64
	Status  int   // what a website answered, like 404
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
	conn, err := dial(ctx, "tcp", address)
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
		DialContext:       dial,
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
	out := Result{MS: timed(start), CertEnd: certEnd, Status: res.StatusCode}
	if t.Expect == "any" {
		out.OK = true
		return out
	}
	// A page that asks for a login is working.
	login := res.StatusCode == 401 || res.StatusCode == 403
	if res.StatusCode >= 400 && !login {
		out.Why = "It answers with error " + strconv.Itoa(res.StatusCode) + "."
		if res.StatusCode == 404 {
			out.Why = "The server answers, but there is no page at this address."
		}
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

// checkPing sends up to three pings and stops at the first answer.
func checkPing(ctx context.Context, host string) Result {
	ips, err := findIPs(ctx, host)
	if err != nil {
		return failed(plainError(err))
	}
	if ips[0].To4() == nil {
		return failed("Porchlight can only ping addresses like 192.168.1.5.")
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
	start := time.Now()
	_, err := askDNS(server).LookupIP(ctx, "ip4", "cloudflare.com.")
	if err != nil {
		var dns *net.DNSError
		if errors.As(err, &dns) && dns.IsNotFound {
			return failed("It is on, but it does not find names.")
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
	case errors.Is(err, errBlocked):
		return "Your DNS server blocks that name, like Pi-hole does."
	case noSuchName(err):
		return "That name does not exist. Check the spelling."
	case errors.As(err, &dns):
		return "Your DNS server does not answer, so nobody can find that name."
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
