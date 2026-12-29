package model

import (
	"fmt"
	"time"
)

func Count(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// SpanWords says how long something took, like "1 hour 5 minutes".
func SpanWords(d time.Duration) string {
	minutes := int(d.Round(time.Minute).Minutes())
	switch {
	case d < time.Minute:
		return Count(max(1, int(d.Seconds())), "second")
	case minutes < 60:
		return Count(minutes, "minute")
	case minutes < 48*60:
		if minutes%60 == 0 {
			return Count(minutes/60, "hour")
		}
		return Count(minutes/60, "hour") + " " + Count(minutes%60, "minute")
	}
	return Count(minutes/1440, "day")
}

// ClockWords is the time of the day, the way the owner likes it.
func ClockWords(t time.Time, look Look) string { return clockWords(t, look) }

func clockWords(t time.Time, look Look) string {
	if look.Clock == "24" {
		return t.Format("15:04")
	}
	return t.Format("3:04 PM")
}

// shortClock is like "9 AM", without zeros that nobody needs.
func shortClock(t time.Time, look Look) string {
	if look.Clock != "24" && t.Minute() == 0 {
		return t.Format("3 PM")
	}
	return clockWords(t, look)
}

// fromTo also says the day when it was not the same one.
func fromTo(from, to time.Time, look Look) (string, string) {
	switch days := dayNumber(to) - dayNumber(from); {
	case days == 0:
		return clockWords(from, look), clockWords(to, look)
	case days < 6:
		return from.Format("Monday ") + clockWords(from, look), to.Format("Monday ") + clockWords(to, look)
	}
	return DayWords(from, look), DayWords(to, look)
}

func DayWords(t time.Time, look Look) string { return t.Format("Jan 2") + ", " + clockWords(t, look) }

func HeatWords(c float64, look Look) string {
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

func ValueWords(what string, v float64, look Look) string {
	switch what {
	case "time":
		return msWords(v)
	case "heat":
		return HeatWords(v, look)
	}
	return fmt.Sprintf("%.0f%%", v)
}

// ByteWords is a size that people know from the shop, like "6 GB".
func ByteWords(n int64) string {
	v := float64(n) / (1 << 30)
	switch {
	case v >= 1024:
		return fmt.Sprintf("%.1f TB", v/1024)
	case v >= 1:
		return fmt.Sprintf("%.0f GB", v)
	}
	return fmt.Sprintf("%.0f MB", v*1024)
}
