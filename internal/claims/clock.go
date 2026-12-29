package claims

import (
	"fmt"
	"time"
)

// IST is India Standard Time. India keeps no daylight saving, so a fixed
// offset is exact and the binary needs no time-zone database.
var IST = time.FixedZone("IST", 5*3600+30*60)

func dayOf(t time.Time) time.Time {
	y, m, d := t.In(IST).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, IST)
}

// WorkingDuration is the part of [from, to) that falls inside the working
// window of each day, startMin to endMin minutes after midnight IST. Every
// calendar day counts: there is no holiday list.
func WorkingDuration(from, to time.Time, startMin, endMin int64) time.Duration {
	if !to.After(from) || startMin >= endMin {
		return 0
	}
	window := time.Duration(endMin-startMin) * time.Minute
	clip := func(day time.Time) time.Duration {
		ws, we := day.Add(time.Duration(startMin)*time.Minute), day.Add(time.Duration(endMin)*time.Minute)
		lo, hi := from, to
		if ws.After(lo) {
			lo = ws
		}
		if we.Before(hi) {
			hi = we
		}
		if hi.After(lo) {
			return hi.Sub(lo)
		}
		return 0
	}
	first, last := dayOf(from), dayOf(to)
	if first.Equal(last) {
		return clip(first)
	}
	middle := int64(last.Sub(first)/(24*time.Hour)) - 1
	return clip(first) + clip(last) + time.Duration(middle)*window
}

// DaysBetween counts calendar days in IST from the date of a to the date of b.
func DaysBetween(a, b time.Time) int {
	return int(dayOf(b).Sub(dayOf(a)) / (24 * time.Hour))
}

// FormatDuration writes a duration as "2 d 3 h 05 m" for people.
func FormatDuration(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	m := int64(d / time.Minute)
	days, hours, mins := m/(24*60), (m/60)%24, m%60
	switch {
	case days > 0:
		return fmt.Sprintf("%d d %d h %02d m", days, hours, mins)
	case hours > 0:
		return fmt.Sprintf("%d h %02d m", hours, mins)
	}
	return fmt.Sprintf("%d m", mins)
}
