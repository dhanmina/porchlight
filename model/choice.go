package model

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// What a person can do about a problem, on the Overview or with a button in Telegram.
const (
	DoKnow = "know"
	DoHour = "hour"
	DoDay  = "day"
	DoWeek = "week"
	DoOut  = "out" // the drive was taken out
	DoUndo = "undo"
)

// Key is one button under a message.
type Key struct {
	Do, Text string
	Data     string // what Telegram gives back
}

// Handled tells if somebody already said what to do about it.
func (p *Problem) Handled(now time.Time) bool { return p.Known || p.RemindAt > now.Unix() }

// Choices are the buttons that make sense now. A disk takes days to replace, so slow
// problems have a week in place of an hour.
func (p *Problem) Choices(now time.Time) []string {
	if p.End != 0 {
		return nil
	}
	if p.Handled(now) {
		return []string{DoUndo}
	}
	switch p.Kind {
	case IsLost:
		if p.Side == LostGone {
			return []string{DoKnow, DoOut, DoDay}
		}
	case IsGone:
		return []string{DoKnow, DoOut, DoDay}
	case IsHealth:
		if p.Side == Failing {
			return []string{DoKnow, DoDay} // a week is too late
		}
		return []string{DoKnow, DoDay, DoWeek}
	case IsDisk, IsSpace, IsBackup:
		return []string{DoKnow, DoDay, DoWeek}
	case IsCert, IsDomain:
		// A reminder after the end helps nobody.
		out := []string{DoKnow}
		if p.Value >= 2 {
			out = append(out, DoDay)
		}
		if p.Value >= 8 {
			out = append(out, DoWeek)
		}
		return out
	}
	return []string{DoKnow, DoHour, DoDay}
}

// Keys are the same choices with their words.
func (p *Problem) Keys(now time.Time) []Key {
	words := map[string]string{
		DoKnow: "I know", DoHour: "Remind me in 1 hour", DoDay: "Remind me tomorrow",
		DoWeek: "Remind me in a week", DoOut: "I took it out", DoUndo: "Undo",
	}
	switch {
	case p.Kind == IsLost && len(p.Members) > 1:
		words[DoOut] = "I removed them"
	case p.Kind == IsLost:
		words[DoOut] = "I removed it"
	case len(p.Drives) > 1:
		words[DoOut] = "I took them out"
	}
	var out []Key
	for _, do := range p.Choices(now) {
		out = append(out, Key{do, words[do], strings.Join([]string{"p", strconv.FormatInt(p.ID, 10), p.Tag, do}, ":")})
	}
	return out
}

// Decide remembers what somebody chose. who is empty when it was the owner.
func (p *Problem) Decide(do, who string, s Settings, now time.Time) {
	p.Known, p.By, p.RemindAt, p.Asked = do == DoKnow, "", 0, now.Unix()
	switch do {
	case DoKnow:
		p.By = who
	case DoHour, DoDay, DoWeek:
		p.RemindAt = remindTime(do, p.Thing, s, now)
	}
}

// remindTime is never in the quiet hours.
func remindTime(do, thing string, s Settings, now time.Time) int64 {
	at := now.In(s.Location()).Add(time.Hour + 59*time.Second).Truncate(time.Minute)
	if do != DoHour {
		days := map[string]int{DoDay: 1, DoWeek: 7}[do]
		y, m, d := now.In(s.Location()).Date()
		if now.In(s.Location()).Hour() < 5 {
			days-- // at 2 in the night, "tomorrow" is after you slept
		}
		at = time.Date(y, m, d+days, 9, 0, 0, 0, s.Location())
	}
	for range 24 {
		if !s.IsSilent(thing, at) {
			break
		}
		at = time.Date(at.Year(), at.Month(), at.Day(), at.Hour()+1, 0, 0, 0, at.Location())
	}
	return at.Unix()
}

// Again makes it a new message, because it got more serious than what somebody knows.
func (p *Problem) Again() {
	p.Known, p.By, p.RemindAt, p.Asked = false, "", 0, 0
	p.Done, p.Batch = nil, 0
	for way, sent := range p.Messages {
		sent.Retire()
		p.Messages[way] = Sent{Old: sent.Old}
	}
}

// Retire puts the messages on the list of those that lose their buttons.
func (s *Sent) Retire() {
	for _, m := range []OldMessage{{s.ID, s.Plain}, {s.Again, s.AgainPlain}} {
		if m.ID != "" && m.Text != "" {
			s.Old = append(s.Old, m)
		}
	}
	s.Old = s.Old[max(0, len(s.Old)-10):]
}

// State is the line under the message after somebody pressed a button.
func (p *Problem) State(look Look, zone *time.Location, now time.Time) string {
	switch {
	case p.End != 0:
		return ""
	case p.Known && p.By != "":
		return p.By + " knows about it."
	case p.Known:
		return "You know about it."
	case p.RemindAt > now.Unix():
		return "Next reminder " + p.RemindWords(look, zone) + "."
	}
	return ""
}

// RemindWords is like "at 3:20 PM" or "on Tuesday at 9 AM". It counts from when it was
// asked, so it does not change at midnight.
func (p *Problem) RemindWords(look Look, zone *time.Location) string {
	at, asked := time.Unix(p.RemindAt, 0).In(zone), time.Unix(p.Asked, 0).In(zone)
	clock := "at " + shortClock(at, look)
	switch days := dayNumber(at) - dayNumber(asked); {
	case days == 0:
		return clock
	case days < 6:
		return "on " + at.Format("Monday") + " " + clock
	}
	return "on " + at.Format("January 2") + " " + clock
}

func dayNumber(t time.Time) int {
	y, m, d := t.Date()
	return int(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

// Answer is the small text that Telegram shows for a moment.
func (p *Problem) Answer(do string, look Look, zone *time.Location) string {
	switch do {
	case DoKnow:
		if p.LastDay() {
			return "Okay. I will only write again the day before it ends."
		}
		if p.Kind == IsHealth && p.Side == Bad {
			return "Okay. I will only write again if the drive says that it is failing."
		}
		if p.Kind == IsHealth && p.Side != Failing {
			return "Okay. I will only write again if it starts to fail."
		}
		return "Okay, no more messages about it."
	case DoHour, DoDay, DoWeek:
		return "Okay, I will remind you " + p.RemindWords(look, zone) + "."
	case DoOut:
		if p.Kind == IsLost {
			return "Okay, it is not in Porchlight any more."
		}
		if len(p.Drives) > 1 {
			return "Okay, they are off the list. They come back by themselves when you plug them in."
		}
		return "Okay, it is off the list. It comes back by itself when you plug it in."
	}
	return "Okay, like before."
}

// LastDay tells if one more message comes the day before it ends.
func (p *Problem) LastDay() bool {
	return (p.Kind == IsCert || p.Kind == IsDomain) && p.Value > 1
}

// StillTitle is for a reminder.
func (p *Problem) StillTitle(look Look) string {
	title := p.Title(look)
	switch p.Kind {
	case IsDown:
		if p.Side != Loops && p.Side != Sick {
			return p.Name + " is still down"
		}
	case IsCert, IsDomain, IsHealth:
		return title
	case IsSpace:
		return "The disk of Porchlight is still almost full"
	case IsMany, IsLost, IsWatch:
		return title
	case IsBlind:
		return "Porchlight still cannot reach your network"
	}
	// The name stays as it is, also when it has one of these words in it.
	name := p.Name
	if p.Kind == IsBackup && len(p.Members) == 1 {
		name = p.Members[0]
	}
	rest, ok := strings.CutPrefix(title, name)
	if !ok {
		name, rest = "", title
	}
	for _, w := range [][2]string{{" is ", " is still "}, {" are ", " are still "}, {" restarts ", " still restarts "}, {" has no ", " still has no "}, {" have no ", " still have no "}} {
		if strings.Contains(rest, w[0]) {
			return name + strings.Replace(rest, w[0], w[1], 1)
		}
	}
	return title
}

// Still is the reminder.
func (p *Problem) Still(s Settings, now time.Time) Message {
	m := Message{Title: p.StillTitle(s.Look)}
	switch p.Kind {
	case IsCert:
	case IsDomain, IsBackup, IsHealth, IsMany, IsLost, IsWatch:
		m.Lines = p.Lines(s)
	default:
		m.Lines = []string{"For " + SpanWords(now.Sub(time.Unix(p.Start, 0))) + " now."}
	}
	return m
}

// Knows tells if every one of these drives or servers was in the message.
func Knows(old, now []string) bool {
	return !slices.ContainsFunc(now, func(id string) bool { return !slices.Contains(old, id) })
}
