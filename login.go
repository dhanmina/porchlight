package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	cookieName  = "porchlight"
	cookieDays  = 90
	hashRepeats = 600_000
)

func trimLine(s string) string { return strings.TrimRight(s, "\r\n") }

func hashPassword(password string) (string, error) {
	if len(password) < 8 {
		return "", errors.New("Use at least 8 letters or numbers.")
	}
	if len(password) > 200 {
		return "", errors.New("That password is too long.")
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := pbkdf2.Key(sha256.New, password, salt, hashRepeats, 32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d$%s$%s", hashRepeats, hex.EncodeToString(salt), hex.EncodeToString(key)), nil
}

func rightPassword(password, hash string) bool {
	var repeats int
	parts := strings.Split(hash, "$")
	if len(parts) != 3 || len(password) > 200 {
		return false
	}
	if _, err := fmt.Sscan(parts[0], &repeats); err != nil {
		return false
	}
	salt, _ := hex.DecodeString(parts[1])
	want, _ := hex.DecodeString(parts[2])
	key, err := pbkdf2.Key(sha256.New, password, salt, repeats, 32)
	return err == nil && subtle.ConstantTimeCompare(key, want) == 1
}

func cookieHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// signIn gives this device a cookie. The caller holds the lock.
func (a *App) signIn(w http.ResponseWriter, r *http.Request) error {
	now := time.Now()
	for hash, end := range a.secrets.Sessions {
		if end < now.Unix() {
			delete(a.secrets.Sessions, hash)
		}
	}
	value := newID(32)
	a.secrets.Sessions[cookieHash(value)] = now.AddDate(0, 0, cookieDays).Unix()
	if err := a.files.saveSecrets(a.secrets); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: value, Path: "/", MaxAge: cookieDays * 86400, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
	return nil
}

func (a *App) signedIn(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.secrets.Sessions[cookieHash(c.Value)] > time.Now().Unix()
}

// guesses slows down anyone who tries many passwords.
type guesses struct {
	mu    sync.Mutex
	wrong []time.Time
}

func (g *guesses) tooMany() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for len(g.wrong) > 0 && time.Since(g.wrong[0]) > time.Minute {
		g.wrong = g.wrong[1:]
	}
	return len(g.wrong) >= 8
}

func (g *guesses) add() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.wrong = append(g.wrong, time.Now())
}
