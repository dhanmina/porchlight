package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dhanmina/porchlight/model"
)

// This server is read while the websites already answer. With -race this finds two parts
// that write at the same time.
func TestThisServerAndWebsitesTogether(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	defer site.Close()
	a, err := newApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := range 40 {
		kind, address := model.KindWebsite, fmt.Sprint(site.URL, "/", i)
		if i%2 == 1 {
			kind, address = model.KindHere, ""
		}
		a.settings.Things = append(a.settings.Things, model.Thing{ID: fmt.Sprint("t", i), Name: fmt.Sprint("n", i), Kind: kind, Address: address})
	}
	a.round(t.Context())
	for i := range 40 {
		if st := a.states[fmt.Sprint("t", i)]; st == nil || !st.Known {
			t.Fatalf("t%d was not checked", i)
		}
	}
}
