package app

import (
	"slices"
	"strings"
	"unicode"
)

// How hard a password is to guess. web/strength.js counts in the same way while you type,
// and strength_test.go has the examples for both.
const (
	easy = iota
	weak
	good
	strong
)

// These are in every list that people use for guessing, so each counts like one letter.
var known = []string{
	"password", "passwort", "passord", "porchlight", "qwertyuiop", "qwerty", "azerty", "asdfghjkl", "asdfgh", "zxcvbnm", "administrator", "admin", "welcome", "letmein",
	"iloveyou", "sunshine", "princess", "football", "baseball", "basketball", "superman", "batman", "pokemon", "dragon", "monkey", "master", "shadow", "michael", "jordan",
	"changeme", "default", "secret", "server", "homelab", "proxmox", "docker", "raspberry", "ubuntu", "google", "samsung", "iphone", "starwars", "whatever", "trustno",
	"hello", "login", "guest", "test", "root", "user", "love", "abc", "home", "wifi", "internet", "computer", "correcthorsebatterystaple", "rivercandlesevenmoon",
}

func strength(password string) int {
	text := []rune{}
	for _, r := range strings.ToLower(password) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			text = append(text, r)
		}
	}
	marks := len([]rune(password)) - len(text) // spaces, dashes and others
	plain := string(text)
	for _, word := range known {
		plain = strings.ReplaceAll(plain, word, "\x00")
	}
	text = []rune(plain)
	points, digits := 0.0, 0.0
	for i, r := range text {
		// A year, and rows like 1234 or aaaa, count only once.
		if i > 0 {
			step := r - text[i-1]
			if step == 0 || (step == 1 || step == -1) && i > 1 && text[i-1]-text[i-2] == step {
				continue
			}
			if i+3 <= len(text) && i > 0 && (string(text[i-1:i+1]) == "19" || string(text[i-1:i+1]) == "20") && unicode.IsDigit(text[i+1]) {
				continue
			}
		}
		if unicode.IsDigit(r) {
			digits += 0.7
		} else {
			points++
		}
	}
	points += digits + min(float64(marks), 4)*0.5
	// The same few letters again and again are not a long password.
	different := map[rune]bool{}
	for _, r := range text {
		different[r] = true
	}
	points = min(points, float64(len(different))*2)
	switch {
	case points < 4:
		return easy
	case points < 9 || len([]rune(password)) < 10:
		return weak
	case points < 15:
		return good
	}
	return strong
}

func init() { slices.SortStableFunc(known, func(a, b string) int { return len(b) - len(a) }) }
