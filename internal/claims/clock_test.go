package claims

import (
	"testing"
	"time"
)

func ist(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, IST) }

func TestWorkingDurationCountsOnlyTheWorkingWindow(t *testing.T) {
	const start, end = 11 * 60, 18 * 60
	cases := []struct {
		name     string
		from, to time.Time
		want     time.Duration
	}{
		{"inside one day", ist(2026, 3, 2, 12, 0), ist(2026, 3, 2, 15, 30), 3*time.Hour + 30*time.Minute},
		{"before the window opens", ist(2026, 3, 2, 8, 0), ist(2026, 3, 2, 10, 59), 0},
		{"after it closes", ist(2026, 3, 2, 19, 0), ist(2026, 3, 2, 23, 0), 0},
		{"overnight: 16:00 to 13:00 next day", ist(2026, 3, 2, 16, 0), ist(2026, 3, 3, 13, 0), 4 * time.Hour},
		{"three days: 17:00 to 12:00", ist(2026, 3, 2, 17, 0), ist(2026, 3, 4, 12, 0), 9 * time.Hour},
		{"evening submit counts from next morning", ist(2026, 3, 2, 20, 0), ist(2026, 3, 3, 17, 0), 6 * time.Hour},
		{"a full week", ist(2026, 3, 2, 0, 0), ist(2026, 3, 9, 0, 0), 49 * time.Hour},
		{"backwards", ist(2026, 3, 3, 12, 0), ist(2026, 3, 2, 12, 0), 0},
		{"month end", ist(2026, 2, 28, 17, 0), ist(2026, 3, 1, 12, 0), 2 * time.Hour},
	}
	for _, c := range cases {
		if got := WorkingDuration(c.from, c.to, start, end); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	// The same instants given in UTC give the same answer: the window is IST's.
	from, to := ist(2026, 3, 2, 16, 0).UTC(), ist(2026, 3, 3, 13, 0).UTC()
	if got := WorkingDuration(from, to, start, end); got != 4*time.Hour {
		t.Errorf("UTC inputs: got %v", got)
	}
	if got := WorkingDuration(from, to, end, start); got != 0 {
		t.Errorf("an inverted window counted %v", got)
	}
}

func TestDaysBetweenUsesIndianDates(t *testing.T) {
	// 23:30 IST on the 1st is 18:00 UTC; 00:30 IST on the 2nd is 19:00 UTC on the 1st.
	a := ist(2026, 3, 1, 23, 30).UTC()
	b := ist(2026, 3, 2, 0, 30).UTC()
	if d := DaysBetween(a, b); d != 1 {
		t.Errorf("DaysBetween across IST midnight = %d, want 1", d)
	}
	if d := DaysBetween(ist(2026, 3, 1, 9, 0), ist(2026, 3, 8, 22, 0)); d != 7 {
		t.Errorf("DaysBetween = %d, want 7", d)
	}
}

func TestFormatDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		5 * time.Minute:                 "5 m",
		90 * time.Minute:                "1 h 30 m",
		26*time.Hour + 3*time.Minute:    "1 d 2 h 03 m",
		-(2*time.Hour + 5*time.Minute):  "2 h 05 m",
		15*24*time.Hour + 1*time.Minute: "15 d 0 h 01 m",
	} {
		if got := FormatDuration(d); got != want {
			t.Errorf("FormatDuration(%v) = %q, want %q", d, got, want)
		}
	}
}
