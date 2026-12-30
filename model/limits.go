package model

import (
	"maps"
	"slices"

	"github.com/dhanmina/porchlight/logs"
)

// Outside of these a limit makes no sense: 1% full or 1 °C would send a message all the time.
const (
	leastPart, mostPart = 10, 100 // percent, of a disk or the memory
	leastHeat, mostHeat = 30, 100 // Celsius
)

// limit is one number that somebody can choose, for everything, one thing or one drive.
type limit struct {
	heat  bool
	value func() *int // nothing means "same as everything"
	reset func()
}

func (l limit) fits(v int) bool {
	if l.heat {
		return v >= leastHeat && v <= mostHeat
	}
	return v >= leastPart && v <= mostPart
}

func (s *Settings) limits() []limit {
	var list []limit
	normal := NormalSettings().Alerts
	all := func(heat bool, v *int, normal int) {
		list = append(list, limit{heat, func() *int { return v }, func() { *v = normal }})
	}
	all(false, &s.Alerts.Disk, normal.Disk)
	all(false, &s.Alerts.Memory, normal.Memory)
	all(true, &s.Alerts.Heat, normal.Heat)
	all(true, &s.Alerts.HeatNVMe, normal.HeatNVMe)
	all(true, &s.Alerts.HeatHDD, normal.HeatHDD)
	one := func(heat bool, v **int) {
		list = append(list, limit{heat, func() *int { return *v }, func() { *v = nil }})
	}
	for i := range s.Things {
		t := &s.Things[i]
		one(false, &t.Own.Disk)
		one(false, &t.Own.Memory)
		one(true, &t.Own.Heat)
	}
	return append(list, s.driveLimits()...)
}

// A map gives only copies, so a change has to go back in.
func (s *Settings) driveLimits() []limit {
	var list []limit
	for i := range s.Things {
		drives := s.Things[i].OwnDrives
		for _, id := range slices.Sorted(maps.Keys(drives)) {
			one := func(heat bool, field func(*Limits) **int) {
				list = append(list, limit{heat, func() *int {
					own := drives[id]
					return *field(&own)
				}, func() {
					own := drives[id]
					*field(&own) = nil
					drives[id] = own
				}})
			}
			one(false, func(l *Limits) **int { return &l.Disk })
			one(false, func(l *Limits) **int { return &l.Memory })
			one(true, func(l *Limits) **int { return &l.Heat })
		}
	}
	return list
}

// fixLimits is for files from before v1.21, which could have a limit of 1%. Porchlight must
// start with them, so such a limit is the normal one again.
func (s *Settings) fixLimits() {
	for _, l := range s.limits() {
		if v := l.value(); v != nil && !l.fits(*v) {
			logs.Warn("settings", "a limit made no sense, so it is the normal one again", nil)
			l.reset()
		}
	}
}
