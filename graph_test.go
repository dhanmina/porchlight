package main

import (
	"net/http/httptest"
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
	if err := g.check(); err != nil {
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
	if (&Graph{Things: []string{"a"}, Name: strings.Repeat("x", 81)}).check() == nil {
		t.Error("a very long name is fine?")
	}
}

func TestLookColorIsOnlyAColor(t *testing.T) {
	s := normalSettings()
	s.Look.Color, s.Look.Style = "c1}body{display:none", ""
	if err := s.check(); err != nil {
		t.Fatal(err)
	}
	if s.Look.Color != "c1" || s.Look.Style != "soft" {
		t.Errorf("color %q, style %q", s.Look.Color, s.Look.Style)
	}
}

// What is taken away must be gone, also when another graph moves into its place.
func TestSavedGraphsReplaceTheOldOnes(t *testing.T) {
	a := newHouse(t).app
	send := func(body string) {
		t.Helper()
		if _, err := a.changeSettings(nil, httptest.NewRequest("PATCH", "/", strings.NewReader(body))); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"graphs":[{"id":"1","what":"cpu","things":["internet"],"name":"Old","colors":{"internet":"c5"}}]}`)
	send(`{"graphs":[{"id":"1","what":"cpu","things":["internet"]}]}`)
	if g := a.settings.Graphs[0]; g.Name != "" || len(g.Colors) != 0 {
		t.Errorf("still there: %+v", g)
	}
	send(`{"often":30}`)
	if len(a.settings.Graphs) != 1 {
		t.Error("changing something else removed the graph")
	}
}
