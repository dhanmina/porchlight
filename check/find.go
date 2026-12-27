package check

import (
	"cmp"
	"context"
	"html"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhanmina/porchlight/model"
)

// Found is one app that answers on a server.
type Found struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Address string `json:"address"`
	Expect  string `json:"expect,omitempty"`
	Minor   bool   `json:"minor"` // a way in, not an app
	Guess   bool   `json:"-"`     // the name comes only from its port
}

// Ports that home servers often use. The name is only a guess, so the page's own
// title wins, except where a title says nothing useful.
var KnownPorts = map[int]string{
	21: "FTP", 22: "SSH", 25: "Mail", 53: "DNS", 80: "Website", 139: "", 443: "Website", 445: "Shared folders", 548: "Shared folders (Mac)",
	631: "Printing", 1433: "SQL Server", 1883: "MQTT", 1880: "Node-RED", 2283: "Immich", 2342: "PhotoPrism", 3000: "Grafana", 3001: "Uptime Kuma",
	3306: "MySQL", 3389: "Remote Desktop", 4533: "Navidrome", 5000: "Synology", 5001: "Synology", 5055: "Overseerr", 5432: "PostgreSQL",
	5678: "n8n", 5900: "Screen sharing", 6379: "Redis", 6767: "Bazarr", 7878: "Radarr", 8000: "Website", 8006: "Proxmox", 8007: "Proxmox Backup",
	8080: "Website", 8081: "Website", 8086: "InfluxDB", 8090: "Beszel", 8096: "Jellyfin", 8112: "Deluge", 8123: "Home Assistant", 8200: "Duplicati",
	8384: "Syncthing", 8443: "Website", 8686: "Lidarr", 8787: "Readarr", 8888: "Website", 8971: "Frigate", 8989: "Sonarr", 9000: "Portainer", 9090: "Prometheus",
	9091: "Transmission", 9117: "Jackett", 9200: "OpenSearch", 9443: "Portainer", 9696: "Prowlarr", 13378: "Audiobookshelf", 19999: "Netdata",
	25565: "Minecraft", 27017: "MongoDB", 32400: "Plex", 51821: "WireGuard Easy", 61208: "Glances",
}

// These are never websites, so do not send them a web request.
var notWeb = []int{21, 22, 25, 53, 445, 548, 1433, 1883, 3306, 3389, 5432, 5900, 6379, 25565, 27017}

// These are ways into a server. If the server is watched, they say nothing new.
var waysIn = []int{21, 22, 25, 445, 548, 631, 3389, 5900}

// FindApps looks at the usual ports of one server.
func FindApps(ctx context.Context, host string) []Found {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var out []Found
	var lock sync.Mutex
	var group sync.WaitGroup
	slots := make(chan struct{}, 16)
	for port, guess := range KnownPorts {
		if guess == "" {
			continue
		}
		group.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			address := net.JoinHostPort(host, strconv.Itoa(port))
			dial, stop := context.WithTimeout(ctx, 1500*time.Millisecond)
			defer stop()
			if !Port(dial, address).OK {
				return
			}
			found := Found{Name: guess, Kind: model.KindPort, Address: address, Minor: slices.Contains(waysIn, port)}
			if port == 53 {
				found.Kind, found.Address = model.KindDNS, host
				if PageTitle(ctx, "http://"+host+"/admin") == "Pi-hole" {
					found.Name = "Pi-hole DNS"
				}
			} else if !slices.Contains(notWeb, port) {
				page := OpenPage(ctx, host, port)
				if page.Kind == model.KindWebsite {
					page.Name, page.Guess = cmp.Or(page.Name, guess), page.Name == ""
					found = page
				}
			}
			lock.Lock()
			defer lock.Unlock()
			out = append(out, found)
		})
	}
	group.Wait()
	slices.SortFunc(out, func(a, b Found) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

var titleTag = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// OpenPage finds the page on a port: https or http, and /admin when the front is empty.
func OpenPage(ctx context.Context, host string, port int) Found {
	order := []string{"http", "https"}
	if port == 443 || port%1000 == 443 || port == 8006 || port == 8007 {
		order = []string{"https", "http"}
	}
	for _, scheme := range order {
		site := scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port))
		if (scheme == "https" && port == 443) || (scheme == "http" && port == 80) {
			site = scheme + "://" + host
		}
		r := Thing(ctx, model.Thing{Kind: model.KindWebsite, Address: site})
		if r.OK {
			return Found{Name: PageTitle(ctx, site), Kind: model.KindWebsite, Address: site}
		}
		if r.Status != 404 {
			continue
		}
		// Pi-hole and others keep their page here.
		if Thing(ctx, model.Thing{Kind: model.KindWebsite, Address: site + "/admin"}).OK {
			return Found{Name: PageTitle(ctx, site+"/admin"), Kind: model.KindWebsite, Address: site + "/admin"}
		}
		return Found{Kind: model.KindWebsite, Address: site, Expect: "any"}
	}
	return Found{}
}

func PageTitle(ctx context.Context, site string) string {
	req, err := http.NewRequestWithContext(ctx, "GET", site, nil)
	if err != nil {
		return ""
	}
	res, err := anyCert.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	page, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	match := titleTag.FindSubmatch(page)
	if match == nil {
		return ""
	}
	title := strings.Join(strings.Fields(html.UnescapeString(string(match[1]))), " ")
	// "Jellyfin - Login" and "Login | Jellyfin" are both just Jellyfin.
	for _, line := range []string{" - ", " | ", " – ", " · ", ": "} {
		if parts := strings.Split(title, line); len(parts) > 1 {
			parts = slices.DeleteFunc(parts, func(p string) bool { return plainTitles[strings.ToLower(strings.TrimSpace(p))] })
			if len(parts) > 0 {
				title = strings.TrimSpace(parts[0])
			}
			break
		}
	}
	if plainTitles[strings.ToLower(title)] || len(title) > 40 {
		return ""
	}
	return title
}

var plainTitles = map[string]bool{"": true, "login": true, "log in": true, "sign in": true, "home": true, "dashboard": true, "index": true, "welcome": true, "react app": true, "loading...": true, "302 found": true, "401 unauthorized": true, "403 forbidden": true}
