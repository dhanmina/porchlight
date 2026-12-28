package app

import (
	"cmp"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

// guesses counts the tries of every address, so one guesser cannot lock out the others.
type guesses struct {
	mu    sync.Mutex
	most  int // a minute, or 0 for the normal number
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
	if len(list) >= cmp.Or(g.most, maxTries) || (len(list) == 0 && len(g.tries) >= maxPeople) {
		return false
	}
	g.tries[who] = append(list, now)
	return true
}

// wait is how many seconds it takes until the next try counts.
func (g *guesses) wait(remote string, now time.Time) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	list := g.tries[network(remote)]
	if len(list) == 0 {
		return 0
	}
	left := time.Minute - now.Sub(list[max(0, len(list)-cmp.Or(g.most, maxTries))])
	return max(0, int(left/time.Second)+1)
}

func (g *guesses) forget(remote string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.tries, network(remote))
}

// visitor is the address that counts for a try. Behind a proxy or a tunnel all visitors come
// from the same one, so then it is the address that the proxy wrote down last.
func visitor(r *http.Request) string {
	via := network(r.RemoteAddr)
	ip := net.ParseIP(via)
	if ip == nil || !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
		return via
	}
	list := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
	last := strings.TrimSpace(list[strings.LastIndex(list, ",")+1:])
	if host, _, err := net.SplitHostPort(last); err == nil {
		last = host
	}
	if net.ParseIP(last) == nil {
		return via
	}
	return network(last)
}

// mayTry counts a try to sign in. A device that signed in before has its own count, so
// strangers who guess cannot lock out the owner.
func (a *App) mayTry(r *http.Request, now time.Time) bool {
	if known := a.knownDevice(r); known != "" {
		return a.tries.allow("known "+known, now)
	}
	who, via := visitor(r), network(r.RemoteAddr)
	// Anyone at home can write that he comes from somewhere else, so all of them together
	// have a limit too.
	if who != via && !a.crowd.allow(via, now) {
		return false
	}
	return a.tries.allow(who, now)
}

// tried forgets the tries after the right password.
func (a *App) tried(r *http.Request) {
	if known := a.knownDevice(r); known != "" {
		a.tries.forget("known " + known)
		return
	}
	a.tries.forget(visitor(r))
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

// takeNewPassword signs out every device. The caller holds the lock.
func (a *App) takeNewPassword() error {
	data, err := os.ReadFile(a.files.NewPasswordFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if hash := trimLine(string(data)); strings.Count(hash, "$") == 2 {
		a.secrets.Password = hash
		a.signOutAll()
		// Who can run that command has the server anyway. It is the way back for a lost phone.
		a.secrets.Second = nil
		a.secrets.BackupKey = nil // the next sign in makes it again
		if err := a.files.SaveSecrets(a.secrets); err != nil {
			return err
		}
		logs.Info("sign-in", "there is a new password, so every device must sign in again")
	}
	return os.Remove(a.files.NewPasswordFile())
}

// doorClosed says why nobody can choose the first password on the page.
func (a *App) doorClosed() string {
	switch {
	case a.secrets.Password != "":
		return ""
	case a.known:
		return "lost"
	}
	return ""
}

// lockWait is a bit longer than an old Porchlight needs to stop during an update.
var lockWait = 70 * time.Second

// onlyOne makes sure that no other Porchlight uses the folder. Two of them would write over
// each other's settings. The lock goes away by itself when the program ends, also after a crash.
func onlyOne(dir string) (leave func(), err error) {
	file, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for start := time.Now(); ; time.Sleep(200 * time.Millisecond) {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return func() { file.Close() }, nil // some network disks have no locks, and that is fine
		}
		if time.Since(start) > lockWait {
			file.Close()
			return nil, errors.New("Another Porchlight already uses this folder: " + dir + ". Stop that one first.")
		}
	}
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
	free, ok := freeSpace(a.files.Dir)
	if !ok {
		return
	}
	p := a.problem(model.BlindID, model.IsSpace, "")
	switch {
	case free < lowSpace && p == nil:
		a.openProblem(&model.Problem{Thing: model.BlindID, Name: "Porchlight", Kind: model.IsSpace, Start: now.Unix(), Value: float64(free >> 20)})
	case p != nil && free > lowSpace*3/2:
		a.endProblem(p, now)
	case p != nil && p.Value != float64(free>>20):
		p.Value = float64(free >> 20) // only for the page, a message for every megabyte is too much
	}
}
