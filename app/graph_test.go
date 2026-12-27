package app

import (
	"net/http/httptest"
	"strings"
	"testing"
)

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
