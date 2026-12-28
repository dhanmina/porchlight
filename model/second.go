package model

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Second is the code at sign-in. A password app and Porchlight have the same key, and both
// make a new code from it and the clock every 30 seconds (RFC 6238).
type Second struct {
	Key   string   `json:"key"`
	Last  int64    `json:"last,omitempty"` // the step of the last code that was used, so none works twice
	Spare []string `json:"spare"`          // hashes, each one works once
	Day   int64    `json:"day,omitempty"`  // the day that these wrong codes are from
	Wrong int      `json:"wrong,omitempty"`
	Told  int64    `json:"told,omitempty"` // when the owner heard that somebody has the password
}

const (
	codeStep   = 30 // seconds
	spareCount = 8
	spareSigns = "abcdefghjkmnpqrstuvwxyz23456789"
)

// What a code can be.
const (
	CodeRight = iota
	CodeWrong
	CodeUsed
)

var keyShape = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewKey is 20 random bytes, in the letters that password apps take.
func NewKey() string {
	key := make([]byte, 20)
	rand.Read(key)
	return keyShape.EncodeToString(key)
}

func codeAt(key string, step int64) string {
	secret, err := keyShape.DecodeString(key)
	if err != nil {
		return ""
	}
	sum := hmac.New(sha1.New, secret)
	binary.Write(sum, binary.BigEndian, uint64(step))
	out := sum.Sum(nil)
	at := out[len(out)-1] & 15
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(out[at:])&0x7fffffff%1_000_000)
}

// CodeAt is the code of the password app at a moment. Only tests need it.
func (s *Second) CodeAt(at time.Time) string { return codeAt(s.Key, at.Unix()/codeStep) }

func onlyDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, s)
}

// Try checks a code and remembers it. The code before and after this one work too, because
// two clocks are never quite the same.
func (s *Second) Try(code string, now time.Time) int {
	code = onlyDigits(code)
	step, found := now.Unix()/codeStep, int64(0)
	for one := step - 1; one <= step+1; one++ {
		if subtle.ConstantTimeCompare([]byte(code), []byte(codeAt(s.Key, one))) == 1 && one > found {
			found = one
		}
	}
	switch {
	case found == 0:
		return CodeWrong
	case found <= s.Last:
		return CodeUsed
	}
	s.Last = found
	return CodeRight
}

// ClockGap says how far two clocks are apart when a code would be right at another moment.
func (s *Second) ClockGap(code string, now time.Time) time.Duration {
	code = onlyDigits(code)
	step := now.Unix() / codeStep
	for n := int64(2); n <= 60; n++ {
		if code == codeAt(s.Key, step-n) || code == codeAt(s.Key, step+n) {
			return time.Duration(n) * codeStep * time.Second
		}
	}
	return 0
}

func spareHash(code string) string {
	code = strings.Map(func(r rune) rune {
		if !strings.ContainsRune(spareSigns, r) {
			return -1
		}
		return r
	}, strings.ToLower(code))
	sum := sha256.Sum256([]byte("spare " + code))
	return hex.EncodeToString(sum[:])
}

// NewSpare makes spare codes, for somebody who lost the phone. Only their hashes are kept.
func (s *Second) NewSpare() []string {
	codes := []string{}
	s.Spare = []string{}
	for range spareCount {
		raw := make([]byte, 0, 10)
		for len(raw) < 10 {
			var one [1]byte
			rand.Read(one[:])
			if int(one[0]) < 256/len(spareSigns)*len(spareSigns) { // so every sign is as likely
				raw = append(raw, spareSigns[int(one[0])%len(spareSigns)])
			}
		}
		code := string(raw[:5]) + "-" + string(raw[5:])
		codes, s.Spare = append(codes, code), append(s.Spare, spareHash(code))
	}
	return codes
}

// UseSpare takes a spare code away when it is right.
func (s *Second) UseSpare(code string) bool {
	i := slices.Index(s.Spare, spareHash(code))
	if i < 0 {
		return false
	}
	s.Spare = slices.Delete(s.Spare, i, i+1)
	return true
}

// IsSpare tells a spare code from one of the password app, which has only digits.
func IsSpare(code string) bool {
	code = strings.ReplaceAll(code, " ", "")
	return len(code) > 6 || len(onlyDigits(code)) != len(code)
}
