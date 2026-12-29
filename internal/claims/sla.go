package claims

import (
	"fmt"
	"time"
)

// Flag statuses.
const (
	FBreached = "breached" // a limit has passed and the move is still outstanding
	FOpen     = "open"     // outstanding, and no limit is set to judge it by
	FNotSet   = "not_set"  // the figure needed is not set
	FRunning  = "running"  // inside the limit
	FPaused   = "paused"   // the clock is stopped while the case is with the other side
	FLate     = "late"     // done, but after the limit
	FMet      = "met"      // done inside the limit
)

// Flag is one SLA clock on a case.
type Flag struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Party       string `json:"party"`
	Status      string `json:"status"`
	Elapsed     string `json:"elapsed"`
	Limit       string `json:"limit"`
	Detail      string `json:"detail"`
	Rule        string `json:"rule"`
	Unconfirmed bool   `json:"unconfirmed"`
}

// Severity orders flags and cases: the higher, the sooner to act.
func (f Flag) Severity() int {
	switch f.Status {
	case FBreached:
		return 3
	case FOpen, FNotSet:
		return 2
	case FRunning:
		return 1
	}
	return 0
}

func hoursMinutes(d time.Duration) string {
	m := int64(d / time.Minute)
	return fmt.Sprintf("%d h %02d m", m/60, m%60)
}

func unconfirmed(p Params, keys ...string) bool { return len(p.Unconfirmed(keys...)) > 0 }

// Flags works out every SLA clock on a case at the moment now. amount is the
// expected total, used to price a late-upload reduction; nil when unknown.
func Flags(st State, p Params, h Hospital, now time.Time, amount *int64) []Flag {
	out := []Flag{}
	if st.Stage == SClosed {
		return out
	}

	// 1. Pre-auth decision, payer side, in working hours while with the payer.
	if !st.PreauthSubmittedAt.IsZero() {
		tat, ws, we := p.Get(PPreauthTAT), p.Get(PWorkStart), p.Get(PWorkEnd)
		f := Flag{Key: PPreauthTAT, Label: "Pre-auth decision", Party: OnPayer, Rule: tat.Basis,
			Unconfirmed: unconfirmed(p, PPreauthTAT, PWorkStart, PWorkEnd)}
		if !tat.Set || !ws.Set || !we.Set {
			f.Status, f.Detail = FNotSet, "the pre-auth turnaround or the working day is not set: this clock cannot be judged"
		} else {
			var used time.Duration
			for _, iv := range st.PreauthPayer {
				to := iv.To
				if iv.Open {
					to = now
				}
				used += WorkingDuration(iv.From, to, ws.Value, we.Value)
			}
			limit := time.Duration(tat.Value) * time.Hour
			f.Elapsed, f.Limit = hoursMinutes(used)+" working", hoursMinutes(limit)+" working"
			switch {
			case !st.PreauthDecidedAt.IsZero() && used > limit:
				f.Status, f.Detail = FLate, "decided after the turnaround time"
			case !st.PreauthDecidedAt.IsZero():
				f.Status, f.Detail = FMet, "decided inside the turnaround time"
			case st.Stage == SPreauthQuery:
				f.Status, f.Detail = FPaused, "the clock is stopped while the query is with the hospital"
			case used > limit:
				f.Status, f.Detail = FBreached, "past the turnaround time and still undecided; the manual, as CAG describes it, auto-approves a pre-auth once its working hours are used up: check the case on TMS and escalate to the SHA if it has not moved"
			default:
				f.Status, f.Detail = FRunning, hoursMinutes(limit-used)+" working left"
			}
		}
		out = append(out, f)
	}

	// 2 and 4. Open queries, hospital side.
	if q, ok := st.OpenQuery(); ok {
		key, label, unit := PPreauthQueryReply, "Answer the pre-auth query", time.Hour
		if q.Stage == StageClaim {
			key, label, unit = PClaimQueryReply, "Answer the claim query", 24*time.Hour
		}
		lim := p.Get(key)
		age := now.Sub(q.RaisedAt)
		f := Flag{Key: key, Label: label, Party: OnHospital, Rule: lim.Basis, Elapsed: FormatDuration(age),
			Unconfirmed: unconfirmed(p, key)}
		f.Detail = "query: " + q.Text
		if !lim.Set {
			f.Status = FOpen
			f.Detail = "open for " + FormatDuration(age) + " with no reply limit set to judge it by (set one under Settings). " + f.Detail
		} else {
			limit := time.Duration(lim.Value) * unit
			f.Limit = FormatDuration(limit)
			if age > limit {
				f.Status, f.Detail = FBreached, "past the reply limit by "+FormatDuration(age-limit)+". "+f.Detail
			} else {
				f.Status, f.Detail = FRunning, FormatDuration(limit-age)+" left to reply. "+f.Detail
			}
		}
		out = append(out, f)
	}

	// 3. Claim upload after discharge, hospital side, in calendar days.
	if !st.DischargedAt.IsZero() {
		due := p.Get(PClaimDueDays)
		f := Flag{Key: PClaimDueDays, Label: "Upload the claim after discharge", Party: OnHospital, Rule: due.Basis,
			Unconfirmed: unconfirmed(p, PClaimDueDays, PLateReductionPerDay, PClaimLimitPrivate, PClaimLimitPublic)}
		end := now
		submitted := !st.ClaimSubmittedAt.IsZero()
		if submitted {
			end = st.ClaimSubmittedAt
		}
		days := DaysBetween(st.DischargedAt, end)
		f.Elapsed = fmt.Sprintf("%d days after discharge", days)
		switch {
		case !due.Set:
			f.Status, f.Detail = FNotSet, "the upload limit is not set: this clock cannot be judged"
		case !submitted && st.Terminal():
			f.Status, f.Detail = FMet, "no claim expected on this case"
		default:
			dueDay := dayOf(st.DischargedAt).AddDate(0, 0, int(due.Value))
			f.Limit = fmt.Sprintf("%d days: by %s", due.Value, dueDay.Format("2 Jan 2006"))
			late := days - int(due.Value)
			red := lateText(p, late, amount)
			hard := hardLimit(p, h)
			switch {
			case submitted && late > 0:
				f.Status, f.Detail = FLate, fmt.Sprintf("uploaded %d day(s) after the upload day. %s", late, red)
			case submitted:
				f.Status, f.Detail = FMet, "uploaded inside the limit"
			case late > 0:
				f.Status, f.Detail = FBreached, fmt.Sprintf("%d day(s) past the upload day. %s %s", late, red, hardText(hard, days))
			default:
				f.Status, f.Detail = FRunning, fmt.Sprintf("%d day(s) left. %s", -late, hardText(hard, days))
			}
		}
		out = append(out, f)
	}

	// 5. Claim decision, payer side, in days while with the payer.
	if !st.ClaimSubmittedAt.IsZero() {
		key := PClaimTATIntra
		if st.Patient.Portability {
			key = PClaimTATPortability
		}
		lim := p.Get(key)
		f := Flag{Key: key, Label: "Claim decision", Party: OnPayer, Rule: lim.Basis, Unconfirmed: unconfirmed(p, key)}
		var used time.Duration
		for _, iv := range st.ClaimPayer {
			to := iv.To
			if iv.Open {
				to = now
			}
			used += to.Sub(iv.From)
		}
		f.Elapsed = FormatDuration(used) + " with the payer"
		if !lim.Set {
			f.Status, f.Detail = FNotSet, "the claim turnaround is not set: this clock cannot be judged"
		} else {
			limit := time.Duration(lim.Value) * 24 * time.Hour
			f.Limit = fmt.Sprintf("%d days", lim.Value)
			switch {
			case !st.ClaimDecidedAt.IsZero() && used > limit:
				f.Status, f.Detail = FLate, "decided after the turnaround time"
			case !st.ClaimDecidedAt.IsZero():
				f.Status, f.Detail = FMet, "decided inside the turnaround time"
			case st.Stage == SClaimQuery:
				f.Status, f.Detail = FPaused, "the clock is stopped while the query is with the hospital"
			case used > limit:
				f.Status, f.Detail = FBreached, "past the turnaround time and still undecided: escalate to the SHA"
			default:
				f.Status, f.Detail = FRunning, FormatDuration(limit-used)+" left"
			}
		}
		out = append(out, f)
	}

	// 6. Payment after approval: no figure, but never silent.
	if st.Stage == SClaimApproved {
		age := now.Sub(st.ClaimDecidedAt)
		out = append(out, Flag{Key: "payment", Label: "Payment after approval", Party: OnPayer, Status: FOpen,
			Elapsed: FormatDuration(age), Detail: "approved " + FormatDuration(age) + " ago and not yet recorded as paid; this tool holds no payment limit",
			Rule: "No source found by this tool for a payment limit after approval."})
	}

	// 7. Paid less than approved: a short payment must not read as settled.
	if st.Stage == SPaid && st.PaidPaise != nil && st.ClaimApprovedPaise != nil && *st.PaidPaise < *st.ClaimApprovedPaise {
		out = append(out, Flag{Key: "shortfall", Label: "Paid less than approved", Party: OnPayer, Status: FOpen,
			Elapsed: FormatRupees(*st.ClaimApprovedPaise-*st.PaidPaise) + " short",
			Detail: fmt.Sprintf("received %s against %s approved: %s short. Take it up with the SHA; if the difference is tax deducted at source or a deduction you accept, close the case with that reason.",
				FormatRupees(*st.PaidPaise), FormatRupees(*st.ClaimApprovedPaise), FormatRupees(*st.ClaimApprovedPaise-*st.PaidPaise)),
			Rule: "The claim's approved amount as recorded on this case. This tool holds no rule for deductions at payment."})
	}
	return out
}

func hardLimit(p Params, h Hospital) *Effective {
	var e Effective
	switch h.Type {
	case HospitalPrivate:
		e = p.Get(PClaimLimitPrivate)
	case HospitalPublic:
		e = p.Get(PClaimLimitPublic)
	default:
		return nil
	}
	if !e.Set {
		return nil
	}
	return &e
}

func hardText(hard *Effective, days int) string {
	if hard == nil {
		return "The last admissible day is not known: set the hospital's type (public or private) and the limit under Settings."
	}
	if int64(days) > hard.Value {
		return fmt.Sprintf("Past the last admissible day (%d days after discharge): the manual, as CAG describes it, says such a claim is not admitted.", hard.Value)
	}
	return fmt.Sprintf("The last admissible day is %d days after discharge (%d left); late uploads need the SHA's approval.", hard.Value, hard.Value-int64(days))
}

func lateText(p Params, late int, amount *int64) string {
	if late <= 0 {
		return ""
	}
	bp := p.Get(PLateReductionPerDay)
	if !bp.Set {
		return "The per-day reduction is not set, so the cost of the delay is not shown."
	}
	share := FormatBp(min(int64(late)*bp.Value, 10000))
	if amount == nil {
		return fmt.Sprintf("Reduction so far: %s of the claim (the expected amount is not known, so no rupee figure).", share)
	}
	return fmt.Sprintf("Reduction so far: %s of %s = %s, at %s a day.", share, FormatRupees(*amount), FormatRupees(LateReduction(*amount, late, bp.Value)), FormatBp(bp.Value))
}

// Worst returns the most urgent flag on a case.
func Worst(flags []Flag) (Flag, bool) {
	best, ok := Flag{}, false
	for _, f := range flags {
		if !ok || f.Severity() > best.Severity() {
			best, ok = f, true
		}
	}
	return best, ok
}
