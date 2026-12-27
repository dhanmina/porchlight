package main

import (
	"fmt"
	"html"
	"strings"
	"time"
)

// title is the first line of the message, and the sentence on the main page.
func (p *Problem) title(look Look) string {
	is := " is "
	if len(p.Drives) > 1 {
		is = " are "
	}
	if p.End != 0 {
		switch {
		case p.Removed:
			return p.Name + is + "not watched any more"
		case p.Paused:
			return p.Name + is + "paused"
		case p.Allowed:
			return p.Name + is + "okay to be off"
		case p.Kind == isDown:
			return p.Name + is + "working again"
		case p.Kind == isGone:
			return p.Name + is + "back"
		case p.Kind == isBackup:
			return "The backups are fine again"
		case p.Kind == isSpace:
			return "The disk of Porchlight has space again"
		case p.Kind == isBlind:
			return "Porchlight can see your network again"
		case p.Kind == isSlow:
			return p.Name + is + "as fast as usual again"
		case p.Kind == isCert:
			return p.Name + " has a good certificate again"
		}
		return p.Name + is + "fine again"
	}
	value := fmt.Sprintf("%.0f%%", p.Value)
	if p.Kind == isBackup {
		if len(p.Members) == 1 {
			return p.Members[0] + " has no fresh backup"
		}
		return count(len(p.Members), "server") + " have no fresh backup"
	}
	switch p.Kind {
	case isDown:
		return p.Name + is + "down"
	case isBlind:
		return "Porchlight cannot reach your network"
	case isSpace:
		return "The disk of Porchlight is almost full"
	case isDisk:
		return p.Name + is + "almost full (" + value + ")"
	case isMemory:
		return p.Name + is + "low on memory (" + value + " used)"
	case isGone:
		return p.Name + is + "gone"
	case isHeat:
		return p.Name + is + "hot (" + heatWords(p.Value, look) + ")"
	case isCPU:
		return p.Name + is + "very busy"
	case isSlow:
		return p.Name + is + "slower than usual"
	case isCert:
		return p.Name + "'s certificate stops working in " + count(int(p.Value), "day")
	case isGraph:
		what := map[string]string{"cpu": "CPU", "memory": "memory", "disk": "disk", "heat": "temperature", "time": "answer time"}[p.Why]
		side := "above"
		if p.Side == "below" {
			side = "below"
		}
		return fmt.Sprintf("%s: %s is %s %s", p.Name, what, side, valueWords(p.Why, p.Limit, look))
	}
	return p.Name
}

// lines are the details under the title.
func (p *Problem) lines(s Settings) []string {
	var out []string
	zone := s.location()
	start := time.Unix(p.Start, 0).In(zone)
	if p.Paused {
		return []string{"You are working on it, so there are no messages until the pause is over."}
	}
	if p.Allowed {
		return []string{"You will not hear about it when it is off."}
	}
	if p.Kind == isBackup {
		if p.End != 0 {
			return nil
		}
		return p.Details
	}
	if p.End != 0 {
		end := time.Unix(p.End, 0).In(zone)
		if p.Kind == isDown {
			out = append(out, fmt.Sprintf("It was down for %s, from %s to %s.", spanWords(end.Sub(start)), clockWords(start, s.Look), clockWords(end, s.Look)))
		} else if p.Kind != isCert {
			out = append(out, fmt.Sprintf("It took %s, from %s to %s.", spanWords(end.Sub(start)), clockWords(start, s.Look), clockWords(end, s.Look)))
		}
	} else if p.Kind != isCert {
		out = append(out, "Since "+clockWords(start, s.Look)+".")
	}
	if p.End == 0 && p.Kind == isDown && p.Why != "" {
		out = append(out, p.Why)
	}
	if len(p.Drives) > 1 && p.End == 0 {
		out = append(out, p.Details...)
	}
	if p.Kind == isGone && p.End == 0 {
		what := "this drive"
		if len(p.Drives) > 1 {
			what = "them"
		}
		out = append(out, "The server does not see "+what+" any more. Check the cables and the health.")
	}
	if p.Kind == isSpace && p.End == 0 {
		out = append(out, "Without space it cannot remember anything new. Delete something there, or keep a shorter history.")
	}
	if p.Kind == isSlow && p.End == 0 {
		out = append(out, fmt.Sprintf("It answers in %s, normally %s.", msWords(p.Value), msWords(p.Limit)))
	}
	if len(p.Members) > 0 {
		out = append(out, "Stopped with it: "+strings.Join(p.Members, ", ")+".")
	}
	if p.Clue != "" {
		out = append(out, p.Clue)
	}
	return out
}

// messageText is one problem as a Telegram message.
func (p *Problem) messageText(s Settings) string {
	lines := []string{"<b>" + html.EscapeString(p.title(s.Look)) + "</b>"}
	for _, line := range p.lines(s) {
		lines = append(lines, html.EscapeString(line))
	}
	if p.Fix != "" && p.End == 0 {
		lines = append(lines, "", "<i>Your note:</i> "+html.EscapeString(p.Fix))
	}
	return strings.Join(lines, "\n")
}
