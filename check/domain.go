package check

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// DomainList says which registry knows the names of each ending. Tests use another one.
var DomainList = "https://data.iana.org/rdap/dns.json"

// Domain is what its registry says about a name.
type Domain struct {
	Name    string `json:"name"` // the part that someone bought, like example.com
	End     int64  `json:"end,omitempty"`
	Silent  bool   `json:"silent,omitempty"` // this ending does not tell when it ends
	Checked int64  `json:"checked"`
}

// Under these names people get a part for free. They belong to a company, so nobody has to
// renew them.
var given = []string{
	"duckdns.org", "ddns.net", "no-ip.org", "hopto.org", "zapto.org", "sytes.net", "dynu.net", "freeddns.org", "dyndns.org", "ts.net",
	"myqnapcloud.com", "synology.me", "myds.me", "i234.me", "quickconnect.to", "asuscomm.com", "nabu.casa", "github.io", "gitlab.io", "pages.dev", "workers.dev",
	"trycloudflare.com", "vercel.app", "netlify.app", "herokuapp.com", "fly.dev", "onrender.com", "web.app", "firebaseapp.com", "ngrok.io", "ngrok-free.app", "ngrok.app",
	"blogspot.com", "wordpress.com", "wixsite.com", "sslip.io", "nip.io",
}

// HasDomain tells if a host is a name that someone has to renew.
func HasDomain(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") || IsLocalHost(host) {
		return false
	}
	return !slices.ContainsFunc(given, func(g string) bool { return host == g || strings.HasSuffix(host, "."+g) })
}

var registries struct {
	sync.Mutex
	known map[string]string // ending, address. Empty is an ending that nobody tells about.
}

func registryOf(ctx context.Context, ending string) (string, error) {
	registries.Lock()
	defer registries.Unlock()
	if address, ok := registries.known[ending]; ok {
		return address, nil
	}
	var list struct {
		Services [][][]string
	}
	if _, err := getJSON(ctx, DomainList, 4<<20, &list); err != nil {
		return "", err
	}
	// Only what we need stays in memory.
	found := ""
	for _, s := range list.Services {
		if len(s) == 2 && len(s[1]) > 0 && slices.Contains(s[0], ending) {
			i := max(0, slices.IndexFunc(s[1], func(x string) bool { return strings.HasPrefix(x, "https://") }))
			found = strings.TrimSuffix(s[1][i], "/") + "/"
		}
	}
	if registries.known == nil {
		registries.known = map[string]string{}
	}
	registries.known[ending] = found
	return found, nil
}

// AskDomain asks when the name of a website ends. For www.example.co.uk it tries co.uk,
// which nobody can buy, and then example.co.uk.
func AskDomain(ctx context.Context, host string) (Domain, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	parts := strings.Split(strings.ToLower(strings.TrimSuffix(host, ".")), ".")
	out := Domain{Name: strings.Join(parts[max(0, len(parts)-2):], "."), Checked: time.Now().Unix()}
	registry, err := registryOf(ctx, parts[len(parts)-1])
	if err != nil {
		return out, err
	}
	if registry == "" {
		out.Silent = true
		return out, nil
	}
	for n := 2; n <= min(3, len(parts)); n++ {
		name := strings.Join(parts[len(parts)-n:], ".")
		var answer struct {
			Events []struct {
				Action string `json:"eventAction"`
				Date   string `json:"eventDate"`
			}
		}
		code, err := getJSON(ctx, registry+"domain/"+name, 1<<20, &answer)
		if code == 404 || code == 400 || code == 422 {
			continue
		}
		if err != nil {
			return out, err
		}
		out.Name = name
		for _, e := range answer.Events {
			if e.Action != "expiration" {
				continue
			}
			for _, form := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
				if end, err := time.Parse(form, e.Date); err == nil {
					out.End = end.Unix()
					break
				}
			}
		}
		out.Silent = out.End == 0
		return out, nil
	}
	out.Silent = true
	return out, nil
}

// A registry may send us on to another address. Nothing secret goes there.
var registryHTTP = &http.Client{Transport: messageHTTP.Transport}

func getJSON(ctx context.Context, address string, most int64, into any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Porchlight")
	req.Header.Set("Accept", "application/rdap+json, application/json")
	res, err := registryHTTP.Do(req)
	if err != nil {
		return 0, errors.New(serviceError(err))
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return res.StatusCode, fmt.Errorf("the registry answered with error %d", res.StatusCode)
	}
	return 200, json.NewDecoder(io.LimitReader(res.Body, most)).Decode(into)
}
