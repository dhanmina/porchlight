package main

import (
	"fmt"
	"time"
)

func count(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// spanWords says how long something took, like "1 hour 5 minutes".
func spanWords(d time.Duration) string {
	minutes := int(d.Round(time.Minute).Minutes())
	switch {
	case d < time.Minute:
		return count(max(1, int(d.Seconds())), "second")
	case minutes < 60:
		return count(minutes, "minute")
	case minutes < 48*60:
		if minutes%60 == 0 {
			return count(minutes/60, "hour")
		}
		return count(minutes/60, "hour") + " " + count(minutes%60, "minute")
	}
	return count(minutes/1440, "day")
}

func clockWords(t time.Time, look Look) string {
	if look.Clock == "24" {
		return t.Format("15:04")
	}
	return t.Format("3:04 PM")
}

func dayWords(t time.Time, look Look) string { return t.Format("Jan 2") + ", " + clockWords(t, look) }

func heatWords(c float64, look Look) string {
	if look.Heat == "f" {
		return fmt.Sprintf("%.0f °F", c*9/5+32)
	}
	return fmt.Sprintf("%.0f °C", c)
}

func msWords(ms float64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.1f seconds", ms/1000)
	}
	return fmt.Sprintf("%.0f ms", ms)
}

func valueWords(what string, v float64, look Look) string {
	switch what {
	case "time":
		return msWords(v)
	case "heat":
		return heatWords(v, look)
	}
	return fmt.Sprintf("%.0f%%", v)
}
