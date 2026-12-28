package app

import (
	"os"
	"strings"
	"testing"

	"github.com/dhanmina/porchlight/check"
)

func TestNewsLines(t *testing.T) {
	many := strings.Split("a: x,b,c,d,e,f,g,1,2,3,4,Fixed: h: y,Fixed: i", ",")
	if got := strings.Join(newsLines(many), "|"); got != "New:|• a|• b|• c|• d|• e|• f|• g|• 1|• 2|• 3|Fixed:|• h|• i|And 1 more, in Settings, Updates." {
		t.Fatal(got)
	}
	if got := newsLines(nil); len(got) != 0 {
		t.Fatal(got)
	}
}

// The real file: each version can be read, and the new version knows better what is in it than
// the old one that asked for the lines.
func TestNotes(t *testing.T) {
	data, err := os.ReadFile("../NEWS.md")
	if err != nil {
		t.Fatal(err)
	}
	page, versions := string(data), 0
	for line := range strings.Lines(page) {
		if version, ok := strings.CutPrefix(strings.TrimSpace(line), "## "); ok {
			versions++
			if len(check.NewsOf(page, version)) == 0 {
				t.Fatal(version, "has no lines")
			}
		}
	}
	if versions < 10 {
		t.Fatal(versions)
	}
	was, wasV := Notes, Version
	defer func() { Notes, Version = was, wasV }()
	Notes, Version = "## v1.3\n- C\n\n## v1.2\n- B\n\n### Fixed\n- F\n\n## v1.1\n- A\n", "v1.2"
	if got := strings.Join(changesSince("v1.1", []string{"B", "And 1 smaller change"}), "|"); got != "B|Fixed: F" {
		t.Fatal(got)
	}
	if got := changesSince("v1.2", []string{"B"}); got[0] != "B" {
		t.Fatal(got)
	}
}
