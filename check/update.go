package check

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Where new versions are. These are different in tests.
var (
	Registry = "https://ghcr.io"
	NewsPage = "https://raw.githubusercontent.com/dhanmina/porchlight"
)

const imageName = "dhanmina/porchlight"

// Release is a version that people can install, and what is new in it.
type Release struct {
	Version string   `json:"version"`
	News    []string `json:"news"`
}

var versionShape = regexp.MustCompile(`^v(\d{1,4})(?:\.(\d{1,4}))?(?:\.(\d{1,4}))?$`)

func numbersOf(version string) (n [3]int, ok bool) {
	m := versionShape.FindStringSubmatch(version)
	for i := range n {
		if m != nil {
			n[i], _ = strconv.Atoi(m[i+1])
		}
	}
	return n, m != nil
}

// IsNewer tells if a version came after another one. A version it cannot read is never newer.
func IsNewer(version, than string) bool {
	x, okX := numbersOf(version)
	y, okY := numbersOf(than)
	return okX && okY && cmp.Or(cmp.Compare(x[0], y[0]), cmp.Compare(x[1], y[1]), cmp.Compare(x[2], y[2])) > 0
}

// Newest looks for the newest ready image, and reads what is new since mine.
// It sends nothing about this Porchlight.
func Newest(ctx context.Context, mine string) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var pass struct{ Token string }
	var list struct{ Tags []string }
	data, err := download(ctx, Registry+"/token?scope=repository:"+imageName+":pull", "")
	if err == nil {
		err = json.Unmarshal(data, &pass)
	}
	if err == nil {
		data, err = download(ctx, Registry+"/v2/"+imageName+"/tags/list?n=1000", pass.Token)
	}
	if err == nil {
		err = json.Unmarshal(data, &list)
	}
	if err != nil {
		return Release{}, err
	}
	out := Release{Version: mine, News: []string{}}
	for _, tag := range list.Tags {
		if IsNewer(tag, out.Version) {
			out.Version = tag
		}
	}
	if out.Version == mine {
		return out, nil
	}
	// Without the news, the version alone is still worth telling.
	if data, err = download(ctx, NewsPage+"/"+out.Version+"/NEWS.md", ""); err == nil {
		out.News = NewsSince(string(data), mine, out.Version)
	}
	return out, nil
}

const mostNews = 60

// Fixed is in front of a line about something that was wrong. The other lines are new things.
const Fixed = "Fixed: "

// NewsSince reads NEWS.md and gives all lines that came after the version "mine", up to the
// version "until". First what is new, then what is fixed.
func NewsSince(page, mine, until string) []string {
	news, fixed := []string{}, []string{}
	fresh, isFixed := false, false
	for line := range strings.Lines(page) {
		line = strings.TrimSpace(line)
		if version, ok := strings.CutPrefix(line, "## "); ok {
			fresh, isFixed = IsNewer(version, mine) && !IsNewer(version, until), false
		} else if name, ok := strings.CutPrefix(line, "### "); ok {
			isFixed = name == "Fixed"
		} else if text, ok := strings.CutPrefix(line, "- "); ok && fresh && len(news)+len(fixed) < mostNews {
			if isFixed {
				fixed = append(fixed, Fixed+cut(text, 240))
			} else {
				news = append(news, cut(text, 240))
			}
		}
	}
	return append(news, fixed...)
}

// NewsOf gives the lines of one version.
func NewsOf(page, version string) []string {
	_, rest, _ := strings.Cut("\n"+page, "\n## "+version+"\n")
	part, _, _ := strings.Cut(rest, "\n## ")
	return NewsSince("## "+version+"\n"+part, "v0", version)
}

func download(ctx context.Context, address, token string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Porchlight")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := messageHTTP.Do(req)
	if err != nil {
		return nil, errors.New("Porchlight cannot reach GitHub right now. " + serviceError(err))
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub gave error %d.", res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, 1<<20))
}
