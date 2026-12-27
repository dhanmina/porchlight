package app

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

// The examples are in a file, because tools/check.sh tests the page with them too.
func TestStrength(t *testing.T) {
	file, err := os.Open("../tools/passwords.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	names := []string{"easy", "weak", "good", "strong"}
	for lines := bufio.NewScanner(file); lines.Scan(); {
		want, password, _ := strings.Cut(lines.Text(), " ")
		if got := names[strength(password)]; got != want {
			t.Errorf("%q is %s, want %s", password, got, want)
		}
	}
	if _, err := hashPassword("dhan"); err == nil {
		t.Error("a weak password must not be taken")
	}
}
