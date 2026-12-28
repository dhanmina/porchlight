package app

import (
	"cmp"
	"context"
	"net/http"
	"strings"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

// Looked is what an address turned out to be: a server with apps, or one thing.
type Looked struct {
	Server string        `json:"server"` // the server we know at that address
	Apps   []check.Found `json:"apps,omitempty"`
	One    *check.Found  `json:"one,omitempty"`
	OK     bool          `json:"ok"`
	Why    string        `json:"why,omitempty"`
	MS     *float64      `json:"ms"`
}

// look works out what someone typed: a server, one app on it, or a website.
func (a *App) look(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Text string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	text := strings.TrimSuffix(strings.TrimSpace(in.Text), "/")
	if text == "" || strings.ContainsAny(text, " \t\n") {
		return nil, bad("Type an address, like 192.168.1.5 or example.com.")
	}
	ctx := r.Context()
	full := strings.Contains(text, "://")
	address := text
	if !full {
		address = "http://" + text
	}
	host := check.HostOf(model.Thing{Kind: model.KindWebsite, Address: address})
	if host == "" {
		return nil, bad("That is not an address.")
	}
	out := Looked{Server: a.serverFor(ctx, host)}
	_, port, _ := model.SplitPort(text)

	switch {
	case !full && text == host && (check.IsLocalHost(host) || out.Server != ""):
		// Only a server's address: list what runs there.
		if _, err := check.FindIPs(ctx, host); err != nil {
			return nil, bad(check.PlainError(err))
		}
		out.Apps, out.OK = check.FindApps(ctx, host), true
		if out.Apps == nil {
			out.Apps = []check.Found{}
		}
		return out, nil
	case !full && port != 0:
		out.One = &check.Found{Kind: model.KindWebsite, Address: address}
		if page := check.OpenPage(ctx, host, port); page.Kind != "" {
			out.One = &page
			out.One.Name = cmp.Or(page.Name, check.KnownPorts[port])
		} else if check.Port(ctx, text).OK {
			out.One = &check.Found{Name: check.KnownPorts[port], Kind: model.KindPort, Address: text}
		}
	case full:
		out.One = &check.Found{Kind: model.KindWebsite, Address: text}
	default:
		// A public name. Almost all of them have https now.
		out.One = &check.Found{Kind: model.KindWebsite, Address: "https://" + text}
		if try := check.Thing(ctx, model.Thing{Kind: model.KindWebsite, Address: out.One.Address}); !try.OK && try.Status == 0 {
			if check.Thing(ctx, model.Thing{Kind: model.KindWebsite, Address: "http://" + text}).OK {
				out.One.Address = "http://" + text
			}
		}
	}
	res := check.Thing(ctx, model.Thing{Kind: out.One.Kind, Address: out.One.Address, Expect: out.One.Expect})
	out.OK, out.Why, out.MS = res.OK, res.Why, res.MS
	if res.OK && out.One.Kind == model.KindWebsite {
		out.One.Name = cmp.Or(out.One.Name, check.PageTitle(ctx, out.One.Address))
	}
	if !res.OK && strings.Contains(res.Why, "the app is not running") {
		out.Why = "The server is on, but nothing answers at this address. Check the number after the colon."
	}
	if out.One.Name == "" && out.One.Kind != model.KindWebsite {
		a.mu.Lock()
		on, _ := a.settings.Thing(out.Server)
		a.mu.Unlock()
		out.One.Name = check.NameFor(ctx, model.Thing{Kind: out.One.Kind, Address: out.One.Address}, on.Name)
	}
	out.One.Name = cmp.Or(out.One.Name, host)
	return out, nil
}

func (a *App) serverFor(ctx context.Context, host string) string {
	a.mu.Lock()
	server := a.servers()(host)
	a.mu.Unlock()
	if server != "" {
		return server
	}
	ips, err := check.FindIPs(ctx, host)
	if err != nil {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.servers()(ips[0].String())
}

// try looks at something once, before the owner adds it.
func (a *App) try(w http.ResponseWriter, r *http.Request) (any, error) {
	var t model.Thing
	if err := read(r, &t); err != nil {
		return nil, err
	}
	t.Name = cmp.Or(t.Name, "try")
	if err := t.Check(); err != nil {
		return nil, bad(err.Error())
	}
	res := check.Thing(r.Context(), t)
	out := map[string]any{"ok": res.OK, "why": res.Why, "ms": res.MS, "address": t.Address}
	if t.Kind == model.KindWebsite && res.OK {
		out["title"] = check.PageTitle(r.Context(), t.Address)
	}
	a.mu.Lock()
	server := a.servers()(check.HostOf(t))
	on, _ := a.settings.Thing(server)
	a.mu.Unlock()
	out["server"] = server
	if t.Kind != model.KindWebsite {
		out["name"] = check.NameFor(r.Context(), t, on.Name)
	}
	return out, nil
}
