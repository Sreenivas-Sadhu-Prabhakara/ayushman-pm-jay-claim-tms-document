package claims

import "testing"

func TestParseRupeesAcceptsWellFormedAmounts(t *testing.T) {
	cases := map[string]int64{
		"12500":         1250000,
		"1,25,000.50":   12500050,
		"125,000":       12500000,
		"₹ 1,00,000":    10000000,
		"Rs. 500":       50000,
		"rs 500.5":      50050,
		"0.05":          5,
		"12,345":        1234500,
		"1,234,567.89":  123456789,
		"12,34,567":     123456700,
		"  9999999.99 ": 999999999,
	}
	for in, want := range cases {
		got, err := ParseRupees(in)
		if err != nil || got != want {
			t.Errorf("ParseRupees(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

// Trap 25: a comma that is not a thousands separator must be refused, never stripped.
func TestParseRupeesRefusesMisplacedCommasAndJunk(t *testing.T) {
	for _, in := range []string{"1,5", "1,00,00", "80,50", "12,3456", "1,2,3", ",500", "500,", "1.234", "-5", "", "₹", "abc", "1.2.3", "1.", "12e3", "99999999999999"} {
		if got, err := ParseRupees(in); err == nil {
			t.Errorf("ParseRupees(%q) = %d, want an error", in, got)
		}
	}
}

func TestFormatRupeesReadsBackThroughTheParser(t *testing.T) {
	for _, p := range []int64{0, 5, 99, 100, 99999, 100000, 12500050, 123456789, 999999999999} {
		s := FormatRupees(p)
		back, err := ParseRupees(s)
		if err != nil || back != p {
			t.Errorf("FormatRupees(%d) = %q reads back as %d, %v", p, s, back, err)
		}
	}
	if s := FormatRupees(12500050); s != "₹1,25,000.50" {
		t.Errorf("FormatRupees = %q", s)
	}
	if s := FormatRupees(123456789); s != "₹12,34,567.89" {
		t.Errorf("FormatRupees = %q", s)
	}
}

func TestApplyBpRoundsHalfUpToThePaisa(t *testing.T) {
	cases := []struct{ amount, bp, want int64 }{
		{33333, 5000, 16667},        // 16666.5 paise rounds up
		{33331, 5000, 16666},        // 16665.5 rounds up too
		{10000, 2500, 2500},         // exact
		{7425000, 30, 22275},        // 0.3% of ₹74,250 = ₹222.75
		{1, 10, 0},                  // 0.001 paise rounds to nothing
		{4999, 1, 0},                // 0.4999 paise
		{5000, 1, 1},                // 0.5 paise rounds up
		{0, 5000, 0},                // nothing of nothing
		{100000000, 10000, 1e8},     // 100%
		{-500, 5000, 0},             // never negative
		{123456789, 1234, 15234568}, // 15234567.76 paise rounds up
	}
	for _, c := range cases {
		if got := ApplyBp(c.amount, c.bp); got != c.want {
			t.Errorf("ApplyBp(%d, %d) = %d, want %d", c.amount, c.bp, got, c.want)
		}
	}
}

func TestFormatBp(t *testing.T) {
	for bp, want := range map[int64]string{5000: "50%", 10: "0.1%", 2500: "25%", 1: "0.01%", 10000: "100%", 30: "0.3%", 0: "0%"} {
		if got := FormatBp(bp); got != want {
			t.Errorf("FormatBp(%d) = %q, want %q", bp, got, want)
		}
	}
}

func TestApplyBpDoesNotOverflowOnTheLargestAcceptedAmount(t *testing.T) {
	top, err := ParseRupees("9999999999999.99")
	if err != nil {
		t.Fatal(err)
	}
	for bp, want := range map[int64]int64{10000: top, 5000: 500000000000000, 2500: 250000000000000, 10: 1000000000000} {
		if got := ApplyBp(top, bp); got != want {
			t.Errorf("ApplyBp(%d, %d) = %d, want %d", top, bp, got, want)
		}
	}
}
