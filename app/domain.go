package app

import (
	"context"
	"math"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

// domainSteps are the days before the end when a new message goes out.
var domainSteps = []int{1, 7, 21}

// watchDomains asks once a day when the names of the websites end.
func (a *App) watchDomains(ctx context.Context) {
	tried := map[string]time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second):
		}
		a.askDomains(ctx, tried, time.Now())
	}
}

func (a *App) askDomains(ctx context.Context, tried map[string]time.Time, now time.Time) {
	a.mu.Lock()
	hosts, again := []string{}, time.Hour
	if a.away.ran < calmStart {
		again = 10 * time.Minute // after a power cut the internet comes back later than we do
	}
	for _, t := range a.settings.Things {
		host := domainHost(t)
		if a.settings.Alerts.Domain && host != "" && now.Sub(tried[host]) >= again && now.Unix()-a.domains[host].Checked > 24*3600 {
			hosts = append(hosts, host)
		}
	}
	a.mu.Unlock()
	for _, host := range hosts {
		if now.Sub(tried[host]) < again { // two pages of one website
			continue
		}
		tried[host] = now
		found, err := check.AskDomain(ctx, host)
		if err != nil {
			logs.Warn("domains", "could not ask when "+host+" ends", err)
			continue
		}
		a.mu.Lock()
		a.domains[host] = found
		a.mu.Unlock()
		nudge(a.hurry)
	}
}

// domainHost is the name of a website that somebody has to renew, or nothing.
func domainHost(t model.Thing) string {
	if t.Kind != model.KindWebsite {
		return ""
	}
	if host := check.HostOf(t); check.HasDomain(host) {
		return host
	}
	return ""
}

// judgeDomains warns before a name ends. Many websites under one name are one problem.
func (a *App) judgeDomains(now time.Time) {
	seen := map[string]bool{}
	for _, t := range a.settings.Things {
		p := a.problem(t.ID, model.IsDomain, "")
		d := a.domains[domainHost(t)]
		if p != nil && (!a.settings.Alerts.Domain || seen[d.Name]) {
			p.Told = true // nothing is renewed, so there is nothing to say
			a.endProblem(p, now)
			continue
		}
		if !a.settings.Alerts.Domain || d.End == 0 || seen[d.Name] || a.pausedBy(t.ID, now) != "" {
			continue
		}
		seen[d.Name] = true
		days, step := math.Floor(max(0, float64(d.End-now.Unix())/86400)), 0
		for _, s := range domainSteps {
			if step == 0 && days <= float64(s) {
				step = s
			}
		}
		switch {
		case step == 0 && p != nil:
			a.endProblem(p, now)
		case step != 0 && p == nil:
			a.openProblem(&model.Problem{Thing: t.ID, Name: d.Name, Kind: model.IsDomain, Start: now.Unix(), Value: days, Limit: float64(step)})
		case p != nil && p.Value != days:
			p.Value = days
			if float64(step) < p.Limit {
				p.Limit = float64(step)
				// Closer now, so say it again. Who knows it hears it once more, on the last day.
				if step == 1 || !p.Handled(now) {
					p.Again()
				}
			}
			a.save(p)
		}
	}
}
