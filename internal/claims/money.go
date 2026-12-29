package claims

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Money is held as whole paise in an int64, never as a float. A package rate,
// an approved amount and a payment are all paise.

var (
	// Indian grouping: 1,00,000 and 12,34,567. International: 100,000 and 1,234,567.
	indianGroups = regexp.MustCompile(`^[0-9]{1,2}(,[0-9]{2})*,[0-9]{3}$`)
	intlGroups   = regexp.MustCompile(`^[0-9]{1,3}(,[0-9]{3})+$`)
	digitsOnly   = regexp.MustCompile(`^[0-9]+$`)
)

// maxRupeeDigits keeps any amount far inside int64 paise.
const maxRupeeDigits = 13

// ParseRupees reads an amount typed in rupees ("12500", "1,25,000.50",
// "₹ 125,000") into paise. A comma is accepted only as a well-formed
// thousands separator, in Indian or international grouping: "1,5" or
// "1,00,00" is refused rather than read as 15 or 10,000.
func ParseRupees(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₹")
	if l := strings.ToLower(s); strings.HasPrefix(l, "rs.") {
		s = s[3:]
	} else if strings.HasPrefix(l, "rs") {
		s = s[2:]
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("no amount was typed")
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q is negative: an amount here cannot be", raw)
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if strings.Contains(frac, ".") {
		return 0, fmt.Errorf("%q has more than one decimal point", raw)
	}
	if strings.Contains(whole, ",") {
		if !indianGroups.MatchString(whole) && !intlGroups.MatchString(whole) {
			return 0, fmt.Errorf("%q: a comma is only read as a thousands separator (1,00,000 or 100,000); for paise use a dot, as in 1500.50", raw)
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if !digitsOnly.MatchString(whole) {
		return 0, fmt.Errorf("%q is not an amount in rupees", raw)
	}
	if len(strings.TrimLeft(whole, "0")) > maxRupeeDigits {
		return 0, fmt.Errorf("%q is too large to be an amount here", raw)
	}
	if hasDot {
		if frac == "" || len(frac) > 2 || !digitsOnly.MatchString(frac) {
			return 0, fmt.Errorf("%q: give paise as one or two digits after the dot", raw)
		}
		if len(frac) == 1 {
			frac += "0"
		}
	} else {
		frac = "00"
	}
	rupees, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount in rupees", raw)
	}
	paise, _ := strconv.ParseInt(frac, 10, 64)
	return rupees*100 + paise, nil
}

// FormatRupees writes paise as "₹1,25,000.50" in Indian grouping. The output
// reads back through ParseRupees unchanged.
func FormatRupees(paise int64) string {
	sign := ""
	if paise < 0 {
		sign, paise = "-", -paise
	}
	whole := strconv.FormatInt(paise/100, 10)
	if len(whole) > 3 {
		head, tail := whole[:len(whole)-3], whole[len(whole)-3:]
		var groups []string
		for len(head) > 2 {
			groups = append([]string{head[len(head)-2:]}, groups...)
			head = head[:len(head)-2]
		}
		groups = append([]string{head}, groups...)
		whole = strings.Join(groups, ",") + "," + tail
	}
	return fmt.Sprintf("%s₹%s.%02d", sign, whole, paise%100)
}

// ApplyBp returns amount × bp / 10,000, rounded half up to the paisa. A basis
// point is a hundredth of a per cent: 5000 bp is 50%, 10 bp is 0.1%.
func ApplyBp(amount, bp int64) int64 {
	if amount <= 0 || bp <= 0 {
		return 0
	}
	// Split so amount × bp never overflows int64 for any amount ParseRupees accepts.
	return amount/10000*bp + (amount%10000*bp+5000)/10000
}

// FormatBp writes basis points as a per cent: 5000 → "50%", 10 → "0.1%".
func FormatBp(bp int64) string {
	s := strconv.FormatInt(bp/100, 10)
	if r := bp % 100; r != 0 {
		s += strings.TrimRight(fmt.Sprintf(".%02d", r), "0")
	}
	return s + "%"
}
