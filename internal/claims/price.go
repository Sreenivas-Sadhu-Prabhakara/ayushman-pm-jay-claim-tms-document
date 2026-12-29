package claims

import (
	"fmt"
	"sort"
)

// PricingFrom takes the pricing figures in force now, to be kept with a
// package choice so a later change of figure does not re-price the case.
func PricingFrom(p Params) PricingSnap {
	inc := p.Get(PIncentive)
	return PricingSnap{
		FirstBp:      p.Get(PSurgeryFirst).Value,
		SecondBp:     p.Get(PSurgerySecond).Value,
		RestBp:       p.Get(PSurgeryRest).Value,
		IncentiveBp:  inc.Value,
		IncentiveSet: inc.Set,
		Unconfirmed:  p.Unconfirmed(PSurgeryFirst, PSurgerySecond, PSurgeryRest, PIncentive),
	}
}

// PriceLine is one package's share of the expected amount.
type PriceLine struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	RatePaise   int64  `json:"ratePaise"`
	Bp          int64  `json:"bp"`
	AmountPaise int64  `json:"amountPaise"`
	Why         string `json:"why"`
}

// Pricing is the amount the hospital can expect for a case's packages, before
// any deduction the payer makes. Known is false when this tool cannot state
// a total; the lines are still shown at their full rate.
type Pricing struct {
	Lines          []PriceLine `json:"lines"`
	SubtotalPaise  int64       `json:"subtotalPaise"`
	IncentiveBp    int64       `json:"incentiveBp"`
	IncentivePaise int64       `json:"incentivePaise"`
	TotalPaise     int64       `json:"totalPaise"`
	Known          bool        `json:"known"`
	Draft          bool        `json:"draft"`
	Notes          []string    `json:"notes"`
	Rounding       string      `json:"rounding"`
}

// Price works out the expected amount. Surgical packages in one case are
// taken as one OT session: the highest rate is paid at the first share, the
// next at the second, the rest at the third. Each line is rounded half up to
// the paisa, then the incentive is worked on the subtotal and rounded the
// same way.
func Price(pkgs []PackageSnap, snap *PricingSnap) Pricing {
	out := Pricing{Lines: []PriceLine{}, Notes: []string{}, Known: true,
		Rounding: "each line, and the incentive, rounded half up to the paisa"}
	if len(pkgs) == 0 {
		out.Known = false
		out.Notes = append(out.Notes, "no package chosen")
		return out
	}
	if snap == nil {
		out.Known, out.Draft = false, true
		out.Notes = append(out.Notes, "the pricing rule was not kept with this choice: choose the packages again")
		return out
	}
	var surgical, other []PackageSnap
	unknownType := false
	for _, p := range pkgs {
		switch p.Type {
		case TypeSurgical:
			surgical = append(surgical, p)
		case TypeMedical:
			other = append(other, p)
		default:
			unknownType = true
			other = append(other, p)
		}
	}
	sort.SliceStable(surgical, func(i, j int) bool {
		if surgical[i].RatePaise != surgical[j].RatePaise {
			return surgical[i].RatePaise > surgical[j].RatePaise
		}
		return Norm(surgical[i].Code) < Norm(surgical[j].Code)
	})
	for i, p := range surgical {
		bp, why := snap.FirstBp, "highest-rate surgical package"
		switch {
		case len(surgical) == 1:
			why = "single surgical package"
		case i == 1:
			bp, why = snap.SecondBp, "second surgical package in the session"
		case i > 1:
			bp, why = snap.RestBp, "third or later surgical package in the session"
		}
		out.Lines = append(out.Lines, PriceLine{p.Code, p.Name, p.RatePaise, bp, ApplyBp(p.RatePaise, bp), why})
	}
	for _, p := range other {
		why := "medical package, full rate"
		if p.Type == "" {
			why = "type not given in your list, full rate"
		}
		out.Lines = append(out.Lines, PriceLine{p.Code, p.Name, p.RatePaise, 10000, p.RatePaise, why})
	}
	for _, l := range out.Lines {
		out.SubtotalPaise += l.AmountPaise
	}
	if len(pkgs) > 1 && unknownType {
		out.Known = false
		out.Notes = append(out.Notes, "more than one package, and your list does not say whether each is surgical or medical: the multiple-surgery rule cannot be applied, so no total is stated")
	}
	if len(surgical) > 0 && hasType(other, TypeMedical) {
		out.Known = false
		out.Notes = append(out.Notes, MedicalWithSurgical+", so no total is stated")
	}
	if len(surgical) > 1 {
		out.Notes = append(out.Notes, "all surgical packages are taken as one OT session; if they were in separate sessions, the reduction may not apply")
	}
	if snap.IncentiveSet {
		out.IncentiveBp = snap.IncentiveBp
		out.IncentivePaise = ApplyBp(out.SubtotalPaise, snap.IncentiveBp)
	} else {
		out.Notes = append(out.Notes, "no incentive figure is set: the amount excludes any incentive your SHA pays")
	}
	out.TotalPaise = out.SubtotalPaise + out.IncentivePaise
	if !out.Known {
		out.TotalPaise = 0
	}
	if len(snap.Unconfirmed) > 0 {
		out.Draft = true
		out.Notes = append(out.Notes, fmt.Sprintf("DRAFT: %d pricing figure(s) not confirmed when the packages were chosen", len(snap.Unconfirmed)))
	}
	return out
}

// MedicalWithSurgical is the rule a case breaks when it books both kinds.
const MedicalWithSurgical = "surgical and medical packages are booked together: the Claim Adjudication Manual, as CAG Report No. 11 of 2023 (para 5.2) describes it, does not allow booking them at the same time; check your SHA's current rule"

func hasType(pkgs []PackageSnap, typ string) bool {
	for _, p := range pkgs {
		if p.Type == typ {
			return true
		}
	}
	return false
}

// LateReduction is the reduction for a claim uploaded after the due day, on
// the amount given, rounded half up to the paisa and never more than it.
func LateReduction(amount int64, daysLate int, bpPerDay int64) int64 {
	if daysLate <= 0 {
		return 0
	}
	bp := int64(daysLate) * bpPerDay
	if bp >= 10000 {
		return amount
	}
	return ApplyBp(amount, bp)
}
