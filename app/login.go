package app

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/store"
)

const (
	cookieName  = "porchlight"
	cookieDays  = 90
	hashRepeats = 600_000
)

func trimLine(s string) string { return strings.TrimRight(s, "\r\n") }

func hashPassword(password string) (string, error) {
	switch s := strength(password); {
	case s == easy:
		return "", errors.New("That is too easy to guess. Take a few words together, like the names of four things you see.")
	case s < good:
		return "", errors.New("That is weak. Make it longer.")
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
	newCookie(w, r, &a.secrets)
	// With a full disk the owner must still get in. The sign-in is then only in memory.
	if err := a.files.SaveSecrets(a.secrets); store.IsFull(err) {
		log.Println("could not save the sign-in:", err)
	} else if err != nil {
		return err
	}
	return nil
}

func newCookie(w http.ResponseWriter, r *http.Request, secrets *model.Secrets) {
	value := model.NewID(32)
	secrets.Sessions[cookieHash(value)] = time.Now().AddDate(0, 0, cookieDays).Unix()
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: value, Path: "/", MaxAge: cookieDays * 86400, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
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
