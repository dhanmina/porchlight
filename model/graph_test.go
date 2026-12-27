package model

import (
	"strings"
	"testing"
)

func TestGraphKeepsOnlyWhatMakesSense(t *testing.T) {
	g := Graph{
		Things: []string{"a", "b"},
		Name:   "  Memory at home ",
		Style:  "wild",
		Thick:  "thin",
		Colors: map[string]string{"a": "#12ab3f", "b": "red;background:url(//x)", "gone": "c1"},
		Names:  map[string]string{"a": "Main", "b": " ", "gone": "x"},
	}
	if err := g.Check(); err != nil {
		t.Fatal(err)
	}
	if g.Name != "Memory at home" || g.Style != "" || g.Thick != "thin" {
		t.Errorf("name %q, style %q, line %q", g.Name, g.Style, g.Thick)
	}
	if len(g.Colors) != 1 || g.Colors["a"] != "#12ab3f" {
		t.Errorf("colors: %v", g.Colors)
	}
	if len(g.Names) != 1 || g.Names["a"] != "Main" {
		t.Errorf("names: %v", g.Names)
	}
	if (&Graph{Things: []string{"a"}, Name: strings.Repeat("x", 81)}).Check() == nil {
		t.Error("a very long name is fine?")
	}
}

func TestLookColorIsOnlyAColor(t *testing.T) {
	s := NormalSettings()
	s.Look.Color, s.Look.Style = "c1}body{display:none", ""
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if s.Look.Color != "c1" || s.Look.Style != "soft" {
		t.Errorf("color %q, style %q", s.Look.Color, s.Look.Style)
	}
}

func TestSpaceOnTheOverview(t *testing.T) {
	s := NormalSettings()
	for range MostPinned {
		s.Graphs = append(s.Graphs, Graph{Things: []string{"a"}, Pin: true})
	}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	s.Graphs = append(s.Graphs, Graph{Things: []string{"a"}, Pin: true})
	if s.Check() == nil {
		t.Fatal("one graph too many")
	}
}
