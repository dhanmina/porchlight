// Package backup puts everything of a Porchlight into one file, locked with a password.
package backup

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
)

// The file is a first line, a salt, and then pieces. Each piece is locked with AES-256-GCM and
// has its own number, and the last one is marked. So nobody can change, swap or cut pieces.
const (
	firstLine = "PORCHLIGHT BACKUP 1\n"
	saltSize  = 16
	piece     = 64 << 10
)

// repeats makes guessing the password slow. Tests use less.
var repeats = 600_000

var (
	ErrOther = errors.New("That is not a backup from Porchlight.")
	ErrLock  = errors.New("That is not the password of this backup.")
	ErrHalf  = errors.New("This backup is damaged or not complete. Try another one.")
)

func lockFor(password string, salt []byte) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, password, salt, repeats, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func number(n uint64, last bool) []byte {
	out := make([]byte, 12)
	binary.BigEndian.PutUint64(out[3:], n)
	if last {
		out[11] = 1
	}
	return out
}

type locker struct {
	to   io.Writer
	lock cipher.AEAD
	wait []byte
	n    uint64
}

// Lock gives a writer that locks what goes through it. Close writes the end.
func Lock(to io.Writer, password string) (io.WriteCloser, error) {
	salt := make([]byte, saltSize)
	rand.Read(salt)
	lock, err := lockFor(password, salt)
	if err != nil {
		return nil, err
	}
	if _, err := to.Write(append([]byte(firstLine), salt...)); err != nil {
		return nil, err
	}
	return &locker{to: to, lock: lock, wait: make([]byte, 0, piece)}, nil
}

func (l *locker) send(last bool) error {
	_, err := l.to.Write(l.lock.Seal(nil, number(l.n, last), l.wait, nil))
	l.n++
	l.wait = l.wait[:0]
	return err
}

func (l *locker) Write(data []byte) (int, error) {
	all := len(data)
	for len(data) > 0 {
		if len(l.wait) == piece {
			if err := l.send(false); err != nil {
				return 0, err
			}
		}
		n := min(len(data), piece-len(l.wait))
		l.wait = append(l.wait, data[:n]...)
		data = data[n:]
	}
	return all, nil
}

func (l *locker) Close() error { return l.send(true) }

type opener struct {
	from *bufio.Reader
	lock cipher.AEAD
	left []byte
	n    uint64
	end  bool
}

// Open gives a reader for what Lock wrote. A wrong password shows at once.
func Open(from io.Reader, password string) (io.Reader, error) {
	o := &opener{from: bufio.NewReaderSize(from, piece+64)}
	head := make([]byte, len(firstLine)+saltSize)
	if _, err := io.ReadFull(o.from, head); err != nil || string(head[:len(firstLine)]) != firstLine {
		return nil, ErrOther
	}
	var err error
	if o.lock, err = lockFor(password, head[len(firstLine):]); err != nil {
		return nil, err
	}
	if err := o.next(); errors.Is(err, ErrHalf) {
		return nil, ErrLock
	} else if err != nil {
		return nil, err
	}
	return o, nil
}

func (o *opener) next() error {
	data := make([]byte, piece+o.lock.Overhead())
	n, err := io.ReadFull(o.from, data)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		if errors.Is(err, io.EOF) {
			return ErrHalf
		}
		return err
	}
	_, err = o.from.Peek(1)
	o.end = err != nil
	if o.left, err = o.lock.Open(data[:0], number(o.n, o.end), data[:n], nil); err != nil {
		return ErrHalf
	}
	o.n++
	return nil
}

func (o *opener) Read(into []byte) (int, error) {
	for len(o.left) == 0 {
		if o.end {
			return 0, io.EOF
		}
		if err := o.next(); err != nil {
			return 0, err
		}
	}
	n := copy(into, o.left)
	o.left = o.left[n:]
	return n, nil
}
