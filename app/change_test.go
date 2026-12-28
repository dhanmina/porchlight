package app

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func (h *house) ask(do handler, id, body string) {
	h.t.Helper()
	r := httptest.NewRequest("POST", "/", strings.NewReader(body))
	r.SetPathValue("id", id)
	if _, err := do(httptest.NewRecorder(), r); err != nil {
		h.t.Fatal(err)
	}
}

// Another address does not mean that it works. The next check says it.
func TestNewAddressWhileDown(t *testing.T) {
	h := newHouse(t)
	h.fail["site"] = true
	h.pass(3 * time.Minute)
	h.want(1, "example.com is down")
	h.ask(h.app.changeThing, "site", `{"address":"https://example.org"}`)
	h.app.sendAll(t.Context(), h.now)
	h.pass(5 * time.Minute)
	h.want(1, "example.com is down")
	h.fail["site"] = false
	h.pass(time.Minute)
	h.want(1, "example.com is working again")
}

func TestOrderWithSomethingNew(t *testing.T) {
	h := newHouse(t)
	h.ask(h.app.reorder, "", `["site","jelly","gone","media"]`)
	ids := ""
	for _, thing := range h.app.settings.Things {
		ids += thing.ID + " "
	}
	if ids != "site jelly media internet pve " {
		t.Fatal(ids)
	}
}

func TestNothingStaysOfARemovedThing(t *testing.T) {
	h := newHouse(t)
	h.mem = 97
	h.pass(5 * time.Minute)
	h.app.record("media", "d1")
	h.ask(h.app.removeThing, "media", "")
	for key := range h.app.over {
		if strings.HasPrefix(key, "media ") {
			t.Error(key)
		}
	}
	if h.app.health["media"] != nil || h.app.states["media"] != nil {
		t.Error("something stays")
	}
}
