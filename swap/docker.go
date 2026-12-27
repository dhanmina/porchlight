package swap

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dhanmina/porchlight/model"
)

// When the owner wants to hear about containers, the helper also listens to Docker. It tells
// Porchlight only the name of a container, how it is and which ports it opens. Porchlight
// cannot ask for anything else.

const (
	lookEvery  = 5 * time.Minute  // in case we missed something
	countsFor  = 10 * time.Minute // a container that ended longer ago does not count any more
	mostListed = 300
)

// ending is one time that a container ended.
type ending struct {
	name string
	at   time.Time
}

var (
	exitCode = regexp.MustCompile(`^Exited \((\d+)\)`)
	health   = regexp.MustCompile(`\((?:health: )?(healthy|unhealthy|starting)\)`)
)

func (s *Swapper) news(ctx context.Context, ends []ending) (model.DockerNews, error) {
	var info struct {
		Name     string
		MemTotal int64
		NCPU     int
	}
	out := model.DockerNews{List: []model.Container{}}
	if err := s.call(ctx, "GET", "/info", nil, &info); err != nil {
		return out, err
	}
	out.Host, out.Memory, out.CPUs = info.Name, info.MemTotal, info.NCPU
	var list []struct {
		Names                  []string
		Command, State, Status string
		Ports                  []struct {
			IP, Type   string
			PublicPort int
		}
	}
	if err := s.call(ctx, "GET", "/containers/json?all=1", nil, &list); err != nil {
		return out, err
	}
	for _, x := range list {
		if len(x.Names) == 0 || isOurs(x.Command) {
			continue
		}
		c := model.Container{Name: strings.TrimPrefix(slices.MinFunc(x.Names, func(a, b string) int { return len(a) - len(b) }), "/"), State: x.State}
		if m := health.FindStringSubmatch(x.Status); m != nil {
			c.Health = m[1]
		}
		if m := exitCode.FindStringSubmatch(x.Status); m != nil {
			c.Exit, _ = strconv.Atoi(m[1])
		}
		for _, e := range ends {
			if e.name == c.Name {
				c.Ends++
			}
		}
		for _, p := range x.Ports {
			if p.PublicPort != 0 && p.Type == "tcp" && !strings.HasPrefix(p.IP, "127.") && p.IP != "::1" && !slices.Contains(c.Ports, p.PublicPort) {
				c.Ports = append(c.Ports, p.PublicPort)
			}
		}
		slices.Sort(c.Ports)
		out.List = append(out.List, c)
	}
	slices.SortFunc(out.List, func(a, b model.Container) int { return strings.Compare(a.Name, b.Name) })
	out.List = out.List[:min(len(out.List), mostListed)]
	return out, nil
}

func isOurs(command string) bool {
	return command == "/porchlight" || strings.HasPrefix(command, "/porchlight ")
}

// listen tells Porchlight about the containers, now and whenever something changes. The first
// look is done when it comes back. The rest goes on until stop, or until something fails, and
// then ended is closed.
func (s *Swapper) listen(ctx context.Context, id string) (stop func(), ended chan struct{}, err error) {
	ctx, cancel := context.WithCancel(ctx)
	filters := `{"type":["container"],"event":["start","die","destroy","rename","pause","unpause","health_status"]}`
	res, err := s.open(ctx, "GET", "/events?filters="+url.QueryEscape(filters), nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	var ends []ending
	tell := func() error {
		ends = slices.DeleteFunc(ends, func(e ending) bool { return time.Since(e.at) > countsFor })
		news, err := s.news(ctx, ends)
		if err != nil {
			return err
		}
		text, err := json.Marshal(news)
		if err != nil {
			return err
		}
		_, err = s.talk(ctx, id, "docker "+string(text))
		return err
	}
	if err := tell(); err != nil {
		res.Body.Close()
		cancel()
		return nil, nil, err
	}
	happened := make(chan *ending)
	go func() {
		defer res.Body.Close()
		defer close(happened)
		for lines := json.NewDecoder(res.Body); ; {
			var e struct {
				Action string
				Actor  struct{ Attributes map[string]string }
			}
			if lines.Decode(&e) != nil {
				return
			}
			var one *ending
			if e.Action == "die" {
				one = &ending{e.Actor.Attributes["name"], time.Now()}
			}
			select {
			case happened <- one:
			case <-ctx.Done():
				return
			}
		}
	}()
	ended = make(chan struct{})
	go func() {
		defer close(ended)
		defer cancel()
		wait, told := time.NewTimer(lookEvery), time.Now()
		defer wait.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case one, ok := <-happened:
				if !ok {
					return
				}
				if one != nil {
					ends = append(ends, *one)
				}
				// More may follow, like when a whole stack restarts.
				wait.Reset(max(time.Second, 5*time.Second-time.Since(told)))
			case <-wait.C:
				if err := tell(); err != nil {
					if ctx.Err() == nil {
						fmt.Println("could not tell about the containers:", err)
					}
					return
				}
				told = time.Now()
				wait.Reset(lookEvery)
			}
		}
	}()
	return cancel, ended, nil
}
