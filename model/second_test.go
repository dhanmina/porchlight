package model

import (
	"encoding/base32"
	"slices"
	"strings"
	"testing"
	"time"
)

// The numbers in RFC 6238 itself, with their last 6 digits.
func TestCodesOfTheRFC(t *testing.T) {
	key := base32.StdEncoding.EncodeToString([]byte("12345678901234567890"))
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		if got := codeAt(key, at/30); got != want {
			t.Errorf("at %d: %s, want %s", at, got, want)
		}
	}
}

func TestSecond(t *testing.T) {
	s := &Second{Key: NewKey()}
	now := time.Unix(1_800_000_010, 0)
	step := now.Unix() / 30
	code := codeAt(s.Key, step)
	if len(s.Key) != 32 {
		t.Fatal("the QR has space for 32 letters:", len(s.Key))
	}
	for _, wrong := range []string{"", "0", "abcdef", code + "1", codeAt(s.Key, step-2), codeAt(s.Key, step+2), codeAt(NewKey(), step)} {
		if s.Try(wrong, now) != CodeWrong && wrong != code {
			t.Errorf("%q works", wrong)
		}
	}
	if s.Try(code[:3]+" "+code[3:], now) != CodeRight {
		t.Fatal("the right code, with a space in it")
	}
	if s.Try(code, now) != CodeUsed || s.Try(codeAt(s.Key, step-1), now) != CodeUsed {
		t.Fatal("a code works twice")
	}
	if s.Try(codeAt(s.Key, step+1), now) != CodeRight {
		t.Fatal("the next code, from a clock that is a bit ahead")
	}
	if gap := s.ClockGap(codeAt(s.Key, step-8), now); gap != 4*time.Minute {
		t.Fatal(gap)
	}
	if s.ClockGap(codeAt(s.Key, step), now) != 0 {
		t.Fatal("the right clock has no gap")
	}
}

func TestSpareCodes(t *testing.T) {
	s := &Second{Key: NewKey()}
	codes := s.NewSpare()
	if len(codes) != 8 || len(slices.Compact(slices.Sorted(slices.Values(codes)))) != 8 {
		t.Fatal(codes)
	}
	for _, c := range codes {
		if !IsSpare(c) || strings.Contains(strings.Join(s.Spare, " "), c) {
			t.Fatal(c)
		}
	}
	if IsSpare("123 456") || IsSpare("123456") || !IsSpare("23456-78923") {
		t.Fatal("6 digits are not a spare code")
	}
	if !s.UseSpare(" "+strings.ToUpper(strings.ReplaceAll(codes[2], "-", " "))) || s.UseSpare(codes[2]) || len(s.Spare) != 7 {
		t.Fatal("a spare code works once, in big letters too")
	}
	if s.UseSpare("") || s.UseSpare("aaaaa-aaaaa") {
		t.Fatal("a wrong one works")
	}
}
