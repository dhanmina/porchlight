package model

import (
	"cmp"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// Title is the first line of the message, and the sentence on the main page.
func (p *Problem) Title(look Look) string {
	is := " is "
	if len(p.Drives) > 1 {
		is = " are "
	}
	if p.End != 0 {
		switch {
		case p.Removed && p.Kind == IsLost:
			return strings.TrimSuffix(strings.TrimSuffix(lostNames(p), " is"), " are") + " removed from Porchlight"
		case p.Removed && p.Kind == IsWatch:
			return p.Name + " is off the list"
		case p.Removed:
			return p.Name + is + "not watched any more"
		case p.Paused && p.Kind == IsMany:
			return Count(len(p.Parts), "thing") + " are paused"
		case p.Paused:
			return p.Name + is + "paused"
		case p.Allowed:
			return p.Name + is + "okay to be off"
		case p.Kind == IsDown && p.Flaps && p.Side == Stays:
			return p.Name + " went up and down"
		case p.Kind == IsDown && p.Flaps:
			return p.Name + is + "steady again"
		case p.Kind == IsDown:
			return p.Name + is + "working again"
		case p.Kind == IsMany:
			return "All " + Count(len(p.Parts), "thing") + " are working again"
		case p.Kind == IsLost && p.Side == LostGone:
			return lostNames(p) + " back"
		case p.Kind == IsLost:
			return "Porchlight can see your " + lostWords[p.Side] + " again"
		case p.Kind == IsWatch:
			return p.Name + " watches Porchlight again"
		case p.Kind == IsHealth:
			return p.Name + map[string]string{EndGone: " is gone", EndReads: " can read everything again", EndCalm: " did not get worse for 30 days", EndOff: " is not watched for this any more", EndFine: " says that it is fine again"}[cmp.Or(p.Why, EndFine)]
		case p.Kind == IsGone:
			return p.Name + is + "back"
		case p.Kind == IsBackup:
			return "The backups are fine again"
		case p.Kind == IsSpace:
			return "The disk of Porchlight has space again"
		case p.Kind == IsBlind:
			return "Porchlight can see your network again"
		case p.Kind == IsSlow:
			return p.Name + is + "as fast as usual again"
		case p.Kind == IsCert:
			return p.Name + " has a good certificate again"
		case p.Kind == IsDomain:
			return p.Name + " is renewed"
		}
		return p.Name + is + "fine again"
	}
	value := fmt.Sprintf("%.0f%%", p.Value)
	if p.Kind == IsBackup {
		if len(p.Members) == 1 {
			return p.Members[0] + " has no fresh backup"
		}
		return Count(len(p.Members), "server") + " have no fresh backup"
	}
	switch p.Kind {
	case IsMany:
		down := 0
		for _, one := range p.Parts {
			if !one.Over {
				down++
			}
		}
		if down < len(p.Parts) {
			be := "are"
			if down == 1 {
				be = "is"
			}
			return fmt.Sprintf("%d of %s %s still down", down, Count(len(p.Parts), "thing"), be)
		}
		return Count(down, "thing") + " are down"
	case IsLost:
		if p.Side == LostGone {
			return lostNames(p) + " gone"
		}
		return "Porchlight cannot see your " + lostWords[p.Side]
	case IsWatch:
		return p.Name + " does not watch Porchlight any more"
	case IsDown:
		if p.Flaps {
			return p.Name + " goes up and down"
		}
		switch p.Side {
		case Stopped:
			return p.Name + " stopped"
		case Loops:
			return p.Name + " restarts again and again"
		case Sick:
			return p.Name + " is not healthy"
		}
		return p.Name + is + "down"
	case IsBlind:
		return "Porchlight cannot reach your network"
	case IsSpace:
		return "The disk of Porchlight is almost full"
	case IsDisk:
		return p.Name + is + "almost full (" + value + ")"
	case IsMemory:
		return p.Name + is + "low on memory (" + value + " used)"
	case IsGone:
		return p.Name + is + "gone"
	case IsHealth:
		return p.Name + map[string]string{Worn: " is almost worn out", Used: " used all of its planned life", Bad: " may fail soon", Failing: " says that it is failing"}[p.Side]
	case IsHeat:
		return p.Name + is + "hot (" + HeatWords(p.Value, look) + ")"
	case IsCPU:
		return p.Name + is + "very busy"
	case IsSlow:
		return p.Name + is + "slower than usual"
	case IsCert:
		if p.Value < 1 {
			return p.Name + "'s certificate stops working today"
		}
		return p.Name + "'s certificate stops working in " + Count(int(p.Value), "day")
	case IsDomain:
		if p.Value < 1 {
			return p.Name + " ends today"
		}
		return p.Name + " ends in " + Count(int(p.Value), "day")
	case IsGraph:
		what := map[string]string{"cpu": "CPU", "memory": "memory", "disk": "disk", "heat": "temperature", "time": "answer time"}[p.Why]
		side := "above"
		if p.Side == "below" {
			side = "below"
		}
		return fmt.Sprintf("%s: %s is %s %s", p.Name, what, side, ValueWords(p.Why, p.Limit, look))
	}
	return p.Name
}

var lostWords = map[string]string{LostDocker: "containers", LostProxmox: "containers and VMs"}

// lostNames is "radarr is" or "3 containers are".
func lostNames(p *Problem) string {
	if len(p.Members) == 1 {
		return p.Members[0] + " is"
	}
	return Count(len(p.Members), "container") + " are"
}

// Lines are the details under the title.
func (p *Problem) Lines(s Settings) []string {
	var out []string
	zone := s.Location()
	start := time.Unix(p.Start, 0).In(zone)
	if p.Paused {
		return []string{"You are working on it, so there are no messages until the pause is over."}
	}
	if p.Allowed {
		return []string{"You will not hear about it when it is off."}
	}
	if p.Kind == IsBackup || p.Kind == IsHealth {
		switch {
		case p.End == 0:
			return p.Details
		case p.Why == EndReads || p.Why == EndCalm || cmp.Or(p.Why, EndFine) == EndFine && p.Side == Failing:
			return []string{"Keep a backup. A drive that did this once can do it again."}
		}
		return nil
	}
	switch {
	case p.Kind == IsMany:
		var down, over []string
		for _, one := range p.Parts {
			if one.Over {
				over = append(over, one.Name)
			} else {
				down = append(down, one.Name)
			}
		}
		if len(down) > 0 {
			out = append(out, "Down: "+Names(down)+".")
			if len(over) > 0 {
				out = append(out, "Over: "+Names(over)+".")
			}
			return append(out, "Since "+clockWords(start, s.Look)+".")
		}
		return []string{Names(over) + "."}
	case p.Kind == IsLost && p.End == 0 && p.Side == LostGone:
		if len(p.Members) > 1 {
			return []string{Names(p.Members) + ".", "Docker does not have them any more. If you removed them, remove them in Porchlight too."}
		}
		return []string{"Docker does not have it any more. If you removed it, remove it in Porchlight too."}
	case p.Kind == IsLost && p.End == 0:
		return []string{p.Why, "Until it is back, you get no messages about them."}
	case p.Kind == IsWatch && p.End == 0:
		return []string{p.Why}
	case p.Kind == IsWatch:
		return nil
	case p.Kind == IsDown && p.Flaps && p.End == 0:
		return []string{"It went down " + Count(p.Times, "time") + " since " + clockWords(start, s.Look) + "."}
	case p.Kind == IsDown && p.Flaps:
		end := time.Unix(cmp.Or(p.Steady, p.End), 0).In(zone)
		from, to := fromTo(start, end, s.Look)
		return []string{fmt.Sprintf("It went down %s, from %s to %s.", Count(p.Times, "time"), from, to)}
	}
	if p.Kind == IsDomain {
		if p.End != 0 {
			return nil
		}
		return []string{"Renew it where you bought it. If you don't, the website and its email stop, and somebody else can take the name."}
	}
	if p.End != 0 {
		end := time.Unix(p.End, 0).In(zone)
		from, to := fromTo(start, end, s.Look)
		if p.Kind == IsDown {
			out = append(out, fmt.Sprintf("It was down for %s, from %s to %s.", SpanWords(end.Sub(start)), from, to))
		} else if p.Kind != IsCert {
			out = append(out, fmt.Sprintf("It took %s, from %s to %s.", SpanWords(end.Sub(start)), from, to))
		}
	} else if p.Kind != IsCert {
		out = append(out, "Since "+clockWords(start, s.Look)+".")
	}
	if p.End == 0 && p.Kind == IsDown && p.Why != "" {
		out = append(out, p.Why)
	}
	if len(p.Drives) > 1 && p.End == 0 {
		out = append(out, p.Details...)
	}
	if p.Kind == IsGone && p.End == 0 {
		what := "this drive"
		if len(p.Drives) > 1 {
			what = "them"
		}
		out = append(out, "The server does not see "+what+" any more. Check the cables and the health.")
	}
	if p.Kind == IsSpace && p.End == 0 {
		out = append(out, "Without space it cannot remember anything new. Delete something there, or keep a shorter history.")
	}
	if p.Kind == IsSlow && p.End == 0 {
		out = append(out, fmt.Sprintf("It answers in %s, normally %s.", msWords(p.Value), msWords(p.Limit)))
	}
	if len(p.Members) > 0 {
		out = append(out, "Stopped with it: "+Names(p.Members)+".")
	}
	if p.Clue != "" {
		out = append(out, strings.Split(p.Clue, "\n")...)
	}
	return out
}

// Message is what we say, before it is made ready for Telegram, Discord, ntfy or email.
type Message struct {
	Title string
	Lines []string
	Note  string // the owner's own note
	Ready string // a finished text for Telegram, in place of the others
	State string // after somebody pressed a button, only in Telegram
	Keys  []Key  // the buttons, only in Telegram
}

// Words is one problem as a message.
func (p *Problem) Words(s Settings) Message {
	m := Message{Title: p.Title(s.Look), Lines: p.Lines(s)}
	if p.End == 0 {
		m.Note = p.Fix
	}
	return m
}

// Telegram refuses a message above 4096 letters, and then nothing arrives. A name can have 80
// and the note of the owner 1000, so there is room for both and for what a button adds.
const (
	mostLetters = 3800
	mostNames   = 1000 // in one line
)

// Names is a list for a message, like "a, b and 75 more".
func Names(all []string) string {
	long := 0
	for i, name := range all {
		if long += letters(name) + 2; long > mostNames && i > 0 && i < len(all)-1 {
			return strings.Join(all[:i], ", ") + fmt.Sprintf(" and %d more", len(all)-i)
		}
	}
	return strings.Join(all, ", ")
}

// letters counts the way Telegram does.
func letters(text string) int {
	n := 0
	for _, r := range text {
		n += utf16.RuneLen(r)
	}
	return n
}

// fits gives the lines that have room, and says how many do not.
func (m Message) fits(most int) []string {
	left := most - letters(m.Title) - letters(m.Note) - letters(m.State) - 40
	for i, line := range m.Lines {
		if left -= letters(line) + 1; left < 0 {
			return append(slices.Clone(m.Lines[:i]), fmt.Sprintf("And %d more.", len(m.Lines)-i))
		}
	}
	return m.Lines
}

// HTML is the message for Telegram.
func (m Message) HTML() string {
	lines := []string{m.Ready}
	if m.Ready == "" {
		lines[0] = "<b>" + html.EscapeString(m.Title) + "</b>"
	}
	for _, line := range m.fits(mostLetters) {
		lines = append(lines, html.EscapeString(line))
	}
	if m.Note != "" {
		lines = append(lines, "", "<i>Your note:</i> "+html.EscapeString(m.Note))
	}
	if m.State != "" {
		lines = append(lines, "", html.EscapeString(m.State))
	}
	return strings.Join(lines, "\n")
}

var plainMarks = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, "<", `\<`, ">", `\>`, "[", `\[`, "]", `\]`, "#", `\#`)

// Markdown is the message for Discord. Names from servers must not change how it looks.
func (m Message) Markdown() string {
	lines := []string{"**" + plainMarks.Replace(m.Title) + "**"}
	for _, line := range m.Lines {
		lines = append(lines, plainMarks.Replace(line))
	}
	if m.Note != "" {
		lines = append(lines, "", "*Your note:* "+plainMarks.Replace(m.Note))
	}
	return strings.Join(lines, "\n")
}

// Plain is everything under the title, for ntfy and email.
func (m Message) Plain() string {
	lines := m.Lines
	if m.Note != "" {
		lines = append(append([]string{}, lines...), "", "Your note: "+m.Note)
	}
	return strings.Join(lines, "\n")
}

// PastTitle is the title of a problem that is over.
func (p *Problem) PastTitle(look Look) string {
	open := *p
	open.End = 0
	text := strings.NewReplacer(" is ", " was ", " are ", " were ", " has no ", " had no ", " goes up", " went up", " cannot see ", " could not see ", " have no ", " had no ", " restarts ", " restarted ").Replace(open.Title(look))
	switch p.Kind {
	case IsHealth:
		return p.Name + map[string]string{Worn: " was almost worn out", Used: " used all of its planned life", Bad: " got broken places", Failing: " said that it is failing"}[p.Side]
	case IsWatch:
		return p.Name + " did not watch Porchlight"
	case IsBlind:
		text = "Porchlight could not reach your network"
	case IsDomain:
		return p.Name + " was almost over"
	case IsLost, IsCert, IsBackup, IsDisk, IsHeat, IsMemory:
		return text
	}
	return text + " for " + SpanWords(time.Duration(p.End-p.Start)*time.Second)
}
