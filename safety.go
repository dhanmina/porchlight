package main

import (
	"errors"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// guesses counts the tries of every address, so one guesser cannot lock out the others.
type guesses struct {
	mu    sync.Mutex
	tries map[string][]time.Time
}

const (
	maxTries  = 8 // a minute
	maxPeople = 5000
)

// allow counts the try before the password is checked. Counting after it would let
// many tries at the same moment go through.
func (g *guesses) allow(remote string, now time.Time) bool {
	who := network(remote)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.tries == nil {
		g.tries = map[string][]time.Time{}
	}
	old := func(list []time.Time) []time.Time {
		for len(list) > 0 && now.Sub(list[0]) > time.Minute {
			list = list[1:]
		}
		return list
	}
	if len(g.tries) >= maxPeople {
		for x, list := range g.tries {
			if len(old(list)) == 0 {
				delete(g.tries, x)
			}
		}
	}
	list := old(g.tries[who])
	if len(list) >= maxTries || (len(list) == 0 && len(g.tries) >= maxPeople) {
		return false
	}
	g.tries[who] = append(list, now)
	return true
}

func (g *guesses) forget(remote string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.tries, network(remote))
}

// network is the address of a visitor. One home has millions of IPv6 addresses, so
// those count together.
func network(remote string) string {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() != nil {
		return host
	}
	return ip.Mask(net.CIDRMask(64, 128)).String()
}

// hashing lets one password be checked at a time. It is slow on purpose, and many
// at once would take the whole processor.
var hashing = make(chan struct{}, 1)

func hashSlot() (free func(), ok bool) {
	select {
	case hashing <- struct{}{}:
		return func() { <-hashing }, true
	case <-time.After(5 * time.Second):
		return nil, false
	}
}

// fairListener gives every address a limited number of connections.
type fairListener struct {
	net.Listener
	mu   sync.Mutex
	open map[string]int
}

const maxConnections = 200

func (l *fairListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		who := network(conn.RemoteAddr().String())
		l.mu.Lock()
		full := l.open[who] >= maxConnections
		if !full {
			l.open[who]++
		}
		l.mu.Unlock()
		if full {
			conn.Close()
			continue
		}
		return &fairConn{Conn: conn, leave: sync.OnceFunc(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.open[who]--; l.open[who] == 0 {
				delete(l.open, who)
			}
		})}, nil
	}
}

type fairConn struct {
	net.Conn
	leave func()
}

func (c *fairConn) Close() error {
	c.leave()
	return c.Conn.Close()
}

// The command "password" leaves the new password in this file. The running Porchlight
// takes it from there, because it would write its own secrets over any other change.
func (f Files) newPasswordFile() string { return filepath.Join(f.dir, "password.new") }

// takeNewPassword signs out every device. The caller holds the lock.
func (a *App) takeNewPassword() error {
	data, err := os.ReadFile(a.files.newPasswordFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if hash := trimLine(string(data)); strings.Count(hash, "$") == 2 {
		a.secrets.Password, a.secrets.Sessions = hash, map[string]int64{}
		if err := a.files.saveSecrets(a.secrets); err != nil {
			return err
		}
		log.Println("There is a new password. Every device must sign in again.")
	}
	return os.Remove(a.files.newPasswordFile())
}

// doorClosed says why nobody can choose the first password on the page.
func (a *App) doorClosed(now time.Time) string {
	switch {
	case a.secrets.Password != "":
		return ""
	case a.known:
		return "lost"
	case now.Sub(started) > time.Hour:
		return "late"
	}
	return ""
}

// hideTyping turns off the letters while someone types a password in a terminal.
func hideTyping(file *os.File) (back func()) {
	var old syscall.Termios
	ask := func(what uintptr, t *syscall.Termios) bool {
		_, _, err := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), what, uintptr(unsafe.Pointer(t)))
		return err == 0
	}
	if !ask(syscall.TCGETS, &old) {
		return func() {} // not a terminal
	}
	quiet := old
	quiet.Lflag &^= syscall.ECHO
	ask(syscall.TCSETS, &quiet)
	return func() { ask(syscall.TCSETS, &old) }
}

// isFull tells if saving failed because the disk has no space left.
func isFull(err error) bool {
	return err != nil && (errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) || strings.Contains(err.Error(), "disk is full"))
}

// freeSpace is how much still fits on the disk of a folder.
func freeSpace(dir string) (int64, bool) {
	var fs syscall.Statfs_t
	if syscall.Statfs(dir, &fs) != nil {
		return 0, false
	}
	return int64(fs.Bavail) * int64(fs.Bsize), true
}

// lowSpace is when there is still time to do something.
const lowSpace = 100 << 20

// judgeSpace opens a problem before Porchlight cannot save any more.
func (a *App) judgeSpace(now time.Time) {
	free, ok := freeSpace(a.files.dir)
	if !ok {
		return
	}
	p := a.problem(blindID, isSpace, "")
	switch {
	case free < lowSpace && p == nil:
		a.openProblem(&Problem{Thing: blindID, Name: "Porchlight", Kind: isSpace, Start: now.Unix(), Value: float64(free >> 20)})
	case p != nil && free > lowSpace*3/2:
		a.endProblem(p, now)
	case p != nil && p.Value != float64(free>>20):
		p.Value = float64(free >> 20) // only for the page, a message for every megabyte is too much
	}
}
