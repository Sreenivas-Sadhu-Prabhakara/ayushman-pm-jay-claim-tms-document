package claims

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func markAll(t *testing.T, b *Book, id, stage string, now time.Time) {
	t.Helper()
	v, _ := b.View(id, now)
	r := v.Preauth
	if stage == StageClaim {
		r = v.Claim
	}
	for _, it := range r.Items {
		if err := b.MarkDoc(id, stage, it.Key, true, "file "+it.Label, now); err != nil {
			t.Fatal(err)
		}
	}
}

func flag(v CaseView, key string) Flag {
	for _, f := range v.Flags {
		if f.Key == key {
			return f
		}
	}
	return Flag{}
}

// ---------- checklists ----------

func TestTheChecklistJoinsGeneralPackageAndImplantItems(t *testing.T) {
	b, id, now := bookWithCase(t)
	v, _ := b.View(id, now)
	labels := func(r Readiness) string {
		var s []string
		for _, i := range r.Items {
			s = append(s, i.Label)
		}
		return strings.Join(s, "|")
	}
	if got := labels(v.Preauth); got != "Beneficiary identity: PM-JAY card and photo ID|Diagnosis: clinical notes and the reports that support it|Pre-op X-ray|Surgeon's note" {
		t.Errorf("pre-auth checklist = %s", got)
	}
	if got := labels(v.Claim); got != "Discharge summary|Outcome photographs|Post-op X-ray|Operation notes|Implant invoice" {
		t.Errorf("claim checklist = %s", got)
	}
	if v.Preauth.Verdict != VMissing || len(v.Preauth.Missing) != 4 {
		t.Errorf("unticked checklist judged %s", v.Preauth.Verdict)
	}
	markAll(t, b, id, StagePreauth, now)
	if v, _ := b.View(id, now); v.Preauth.Verdict != VReady {
		t.Errorf("fully ticked checklist judged %s: %v", v.Preauth.Verdict, v.Preauth.Warnings)
	}
	if err := b.MarkDoc(id, StagePreauth, "general:madeup", true, "", now); err == nil {
		t.Error("a document not on the checklist was marked")
	}
}

// Trap 21: a tick for one package's papers must not count for another's.
func TestChangingThePackageUnticksThePackagesOwnItems(t *testing.T) {
	b, id, now := bookWithCase(t)
	markAll(t, b, id, StagePreauth, now)
	// DEMO-S3 also asks for a "Pre-op X-ray", but it is a different operation's X-ray.
	if err := b.SetPackages(id, []string{"DEMO-S3"}, now); err != nil {
		t.Fatal(err)
	}
	v, _ := b.View(id, now)
	if v.Preauth.Verdict != VMissing || len(v.Preauth.Missing) != 1 || v.Preauth.Missing[0] != "Pre-op X-ray (package DEMO-S3)" {
		t.Errorf("after the package change: %s, missing %v", v.Preauth.Verdict, v.Preauth.Missing)
	}
	if len(v.Preauth.Leftover) != 2 {
		t.Errorf("leftover ticks not reported: %+v", v.Preauth.Leftover)
	}
	// The general items, which belong to the patient, stay ticked.
	if !v.Preauth.Items[0].Present || !v.Preauth.Items[1].Present {
		t.Error("general items were unticked by a package change")
	}
}

// A package whose row lists no documents must not read as "ready".
func TestAPackageWithNoListedDocumentsIsNeverPlainReady(t *testing.T) {
	b, id, now := bookWithCase(t)
	if err := b.SetPackages(id, []string{"DEMO-S2"}, now); err != nil {
		t.Fatal(err)
	}
	markAll(t, b, id, StagePreauth, now)
	v, _ := b.View(id, now)
	if v.Preauth.Verdict != VCheck || !strings.Contains(strings.Join(v.Preauth.Warnings, " "), "DEMO-S2") {
		t.Errorf("verdict %s, warnings %v", v.Preauth.Verdict, v.Preauth.Warnings)
	}
	b.SetLists(DocLists{})
	v, _ = b.View(id, now)
	if v.Preauth.Verdict == VReady {
		t.Error("an empty checklist read as ready")
	}
	b2 := New()
	c, _ := b2.Open(Patient{Ref: "1", Name: "x"}, now)
	if v, _ := b2.View(c.ID, now); v.Preauth.Verdict != VNoPackages {
		t.Errorf("no packages judged %s", v.Preauth.Verdict)
	}
}

func TestAReservedPackageIsAProblemForAPrivateOrUnknownHospital(t *testing.T) {
	b, id, now := bookWithCase(t)
	if err := b.SetPackages(id, []string{"DEMO-R1"}, now); err != nil {
		t.Fatal(err)
	}
	markAll(t, b, id, StagePreauth, now)
	for typ, want := range map[string]string{"": VProblem, HospitalPrivate: VProblem, HospitalPublic: VReady} {
		b.Hospital.Type = typ
		if v, _ := b.View(id, now); v.Preauth.Verdict != want {
			t.Errorf("hospital %q: %s (%v)", typ, v.Preauth.Verdict, v.Preauth.Problems)
		}
	}
}

func TestASubmissionRemembersWhatWasMissing(t *testing.T) {
	b, id, now := bookWithCase(t)
	rec(t, b, id, KPreauthSubmitted, now, "", nil)
	c, _ := b.Find(id)
	e := c.Events[len(c.Events)-1]
	if e.SubmitVerdict != VMissing || len(e.MissingAtSubmit) != 4 {
		t.Errorf("submission kept %s / %v", e.SubmitVerdict, e.MissingAtSubmit)
	}
}

// ---------- pricing ----------

func TestPriceAppliesTheMultipleSurgeryRule(t *testing.T) {
	b, id, now := bookWithCase(t)
	if err := b.SetPackages(id, []string{"DEMO-S3", "DEMO-S1", "DEMO-S2"}, now); err != nil {
		t.Fatal(err)
	}
	v, _ := b.View(id, now)
	p := v.Pricing
	// By hand: 50,000 × 100% + 30,000 × 50% + 10,000 × 25% = 50,000 + 15,000 + 2,500 = 67,500.
	if !p.Known || p.TotalPaise != 6750000 || p.Lines[0].Code != "DEMO-S1" || p.Lines[1].AmountPaise != 1500000 || p.Lines[2].AmountPaise != 250000 {
		t.Fatalf("pricing = %+v", p)
	}
	if !p.Draft {
		t.Error("unconfirmed figures did not mark the amount DRAFT")
	}

	// With a 10% incentive: 67,500 + 6,750 = 74,250.
	ten := int64(1000)
	if err := b.Params.SetValue(PIncentive, &ten); err != nil {
		t.Fatal(err)
	}
	if v, _ := b.View(id, now); v.Pricing.TotalPaise != 6750000 {
		t.Error("a later change of incentive re-priced a case already priced")
	}
	if err := b.SetPackages(id, []string{"DEMO-S3", "DEMO-S1", "DEMO-S2"}, now); err != nil {
		t.Fatal(err)
	}
	if v, _ := b.View(id, now); v.Pricing.TotalPaise != 7425000 || v.Pricing.IncentivePaise != 675000 {
		t.Errorf("with incentive: %+v", v.Pricing)
	}

	// Confirming the same figures afterwards lifts the DRAFT stamp.
	for _, k := range []string{PSurgeryFirst, PSurgerySecond, PSurgeryRest, PIncentive} {
		if err := b.Params.Confirm(k, b.Params.Get(k).Value, now); err != nil {
			t.Fatal(err)
		}
	}
	if v, _ := b.View(id, now); v.Pricing.Draft {
		t.Error("still DRAFT after every pricing figure was confirmed")
	}
}

func TestPriceRoundsEachLineHalfUp(t *testing.T) {
	pk := func(code string, rate int64) PackageSnap {
		return PackageSnap{Package: Package{Code: code, Type: TypeSurgical, RatePaise: rate}}
	}
	snap := &PricingSnap{FirstBp: 10000, SecondBp: 5000, RestBp: 2500}
	p := Price([]PackageSnap{pk("A", 100000), pk("B", 33333)}, snap)
	if p.Lines[1].AmountPaise != 16667 || p.TotalPaise != 116667 {
		t.Errorf("rounding: %+v", p)
	}
}

func TestPriceStatesNoTotalItCannotWorkOut(t *testing.T) {
	b, id, now := bookWithCase(t)
	if err := b.SetPackages(id, []string{"DEMO-S1", "DEMO-U1"}, now); err != nil {
		t.Fatal(err)
	}
	v, _ := b.View(id, now)
	if v.Pricing.Known || v.Pricing.TotalPaise != 0 {
		t.Errorf("an untyped package pair gave a total: %+v", v.Pricing)
	}
	if err := b.SetPackages(id, []string{"DEMO-S1", "DEMO-M1"}, now); err != nil {
		t.Fatal(err)
	}
	v, _ = b.View(id, now)
	// The manual, as CAG para 5.2 describes it, does not allow the two booked together: no total, and a Problem.
	if v.Pricing.Known || v.Pricing.TotalPaise != 0 || !strings.Contains(strings.Join(v.Pricing.Notes, " "), "para 5.2") {
		t.Errorf("medical with surgical gave a total: %+v", v.Pricing)
	}
	if v.Preauth.Verdict != VProblem || v.Claim.Verdict != VProblem || !strings.Contains(v.Preauth.Summary, "para 5.2") {
		t.Errorf("medical with surgical was not a problem: %s / %s", v.Preauth.Verdict, v.Preauth.Summary)
	}
	if err := b.SetPackages(id, []string{"DEMO-S1", "DEMO-S2"}, now); err != nil {
		t.Fatal(err)
	}
	if v, _ = b.View(id, now); !v.Pricing.Known || v.Preauth.Verdict == VProblem {
		t.Errorf("two surgical packages lost their total or became a problem: %+v %s", v.Pricing, v.Preauth.Verdict)
	}
	if !strings.Contains(strings.Join(v.Pricing.Notes, " "), "excludes any incentive") {
		t.Error("an unset incentive was not mentioned")
	}
}

func TestLateReduction(t *testing.T) {
	if got := LateReduction(7425000, 3, 10); got != 22275 {
		t.Errorf("3 days at 0.1%% of 74,250 = %d paise, want 22275", got)
	}
	if got := LateReduction(7425000, 0, 10); got != 0 {
		t.Errorf("on time reduced by %d", got)
	}
	if got := LateReduction(7425000, 2000, 10); got != 7425000 {
		t.Errorf("reduction exceeded the claim: %d", got)
	}
}

// ---------- SLA clocks ----------

func TestPreauthClockCountsWorkingHoursAndPausesForQueries(t *testing.T) {
	b, id, _ := bookWithCase(t)
	rec(t, b, id, KPreauthSubmitted, ist(2026, 3, 2, 16, 0), "", nil)
	// 16:00–18:00 = 2 working hours by 08:00 next day.
	if f := flag(must(b.View(id, ist(2026, 3, 3, 8, 0))), PPreauthTAT); f.Status != FRunning || f.Elapsed != "2 h 00 m working" {
		t.Errorf("overnight: %+v", f)
	}
	// By 16:30 next day: 2 + 5.5 = 7.5 working hours, past 6.
	if f := flag(must(b.View(id, ist(2026, 3, 3, 16, 30))), PPreauthTAT); f.Status != FBreached || !f.Unconfirmed {
		t.Errorf("breach: %+v", f)
	}
	rec(t, b, id, KPreauthQuery, ist(2026, 3, 3, 12, 0), "Need X-ray", nil)
	// The query at 12:00 stops the clock at 2 + 1 = 3 hours, however long the hospital takes.
	v := must(b.View(id, ist(2026, 3, 5, 12, 0)))
	if f := flag(v, PPreauthTAT); f.Status != FPaused || f.Elapsed != "3 h 00 m working" {
		t.Errorf("paused: %+v", f)
	}
	if f := flag(v, PPreauthQueryReply); f.Status != FBreached || f.Party != OnHospital {
		t.Errorf("query reply: %+v", f)
	}
	if w, _ := Worst(v.Flags); w.Key != PPreauthQueryReply {
		t.Errorf("worst = %+v", w)
	}
}

func TestClaimUploadClockPricesTheDelay(t *testing.T) {
	b, id, _ := bookWithCase(t)
	ten := int64(1000)
	_ = b.Params.SetValue(PIncentive, &ten)
	if err := b.SetPackages(id, []string{"DEMO-S1", "DEMO-S2", "DEMO-S3"}, ist(2026, 3, 2, 9, 0)); err != nil {
		t.Fatal(err)
	}
	rec(t, b, id, KPreauthSubmitted, ist(2026, 3, 2, 11, 0), "", nil)
	rec(t, b, id, KPreauthApproved, ist(2026, 3, 2, 12, 0), "", nil)
	rec(t, b, id, KDischarged, ist(2026, 3, 5, 20, 0), "", nil)

	// Upload day = 5 March + 7 = 12 March. On 12 March it is still on time.
	if f := flag(must(b.View(id, ist(2026, 3, 12, 23, 0))), PClaimDueDays); f.Status != FRunning || !strings.Contains(f.Limit, "12 Mar 2026") {
		t.Errorf("due day: %+v", f)
	}
	// On 15 March, 3 days late: 0.3% of 74,250 = 222.75. Hospital type unset: last day unknown.
	f := flag(must(b.View(id, ist(2026, 3, 15, 9, 0))), PClaimDueDays)
	if f.Status != FBreached || !strings.Contains(f.Detail, "0.3% of ₹74,250.00 = ₹222.75") || !strings.Contains(f.Detail, "not known") {
		t.Errorf("late: %+v", f)
	}
	b.Hospital.Type = HospitalPrivate
	f = flag(must(b.View(id, ist(2026, 4, 25, 9, 0))), PClaimDueDays) // 51 days after discharge
	if !strings.Contains(f.Detail, "not admitted") {
		t.Errorf("past 45 days: %+v", f)
	}
	b.Hospital.Type = HospitalPublic
	if f := flag(must(b.View(id, ist(2026, 4, 25, 9, 0))), PClaimDueDays); strings.Contains(f.Detail, "not admitted") {
		t.Errorf("a public hospital at 51 days: %+v", f)
	}
	rec(t, b, id, KClaimSubmitted, ist(2026, 3, 14, 10, 0), "", nil)
	if f := flag(must(b.View(id, ist(2026, 3, 20, 9, 0))), PClaimDueDays); f.Status != FLate || !strings.Contains(f.Detail, "2 day(s)") {
		t.Errorf("uploaded late: %+v", f)
	}
}

func TestClaimClocksAndAnUnsetFigureAreNeverSilent(t *testing.T) {
	b, id, _ := bookWithCase(t)
	rec(t, b, id, KPreauthSubmitted, ist(2026, 3, 2, 11, 0), "", nil)
	rec(t, b, id, KPreauthApproved, ist(2026, 3, 2, 12, 0), "", nil)
	rec(t, b, id, KDischarged, ist(2026, 3, 4, 10, 0), "", nil)
	rec(t, b, id, KClaimSubmitted, ist(2026, 3, 5, 10, 0), "", nil)
	if f := flag(must(b.View(id, ist(2026, 3, 21, 10, 0))), PClaimTATIntra); f.Status != FBreached {
		t.Errorf("16 days with the payer: %+v", f)
	}
	rec(t, b, id, KClaimQuery, ist(2026, 3, 10, 10, 0), "Send the implant invoice", nil)
	v := must(b.View(id, ist(2026, 3, 30, 10, 0)))
	if f := flag(v, PClaimQueryReply); f.Status != FOpen || !strings.Contains(f.Detail, "20 d") {
		t.Errorf("claim query with no reply limit: %+v", f)
	}
	if f := flag(v, PClaimTATIntra); f.Status != FPaused || f.Elapsed != "5 d 0 h 00 m with the payer" {
		t.Errorf("claim clock during query: %+v", f)
	}
	// Clearing a figure makes its clock say so, not go quiet.
	if err := b.Params.SetValue(PClaimTATIntra, nil); err != nil {
		t.Fatal(err)
	}
	if f := flag(must(b.View(id, ist(2026, 3, 30, 10, 0))), PClaimTATIntra); f.Status != FNotSet {
		t.Errorf("cleared figure: %+v", f)
	}
	rec(t, b, id, KClaimAnswer, ist(2026, 3, 30, 11, 0), "Sent", nil)
	rec(t, b, id, KClaimApproved, ist(2026, 3, 31, 11, 0), "", amt(40000))
	if f := flag(must(b.View(id, ist(2026, 4, 10, 10, 0))), "payment"); f.Status != FOpen {
		t.Errorf("approved but unpaid: %+v", f)
	}
}

func TestPortabilityUsesItsOwnTurnaround(t *testing.T) {
	b := New()
	now := ist(2026, 3, 1, 9, 0)
	b.LoadList(sampleList(t), now)
	c, _ := b.Open(Patient{Ref: "P1", Name: "x", Portability: true}, now)
	_ = b.SetPackages(c.ID, []string{"DEMO-M1"}, now)
	rec(t, b, c.ID, KPreauthSubmitted, ist(2026, 3, 1, 11, 0), "", nil)
	rec(t, b, c.ID, KPreauthApproved, ist(2026, 3, 1, 12, 0), "", nil)
	rec(t, b, c.ID, KDischarged, ist(2026, 3, 2, 10, 0), "", nil)
	rec(t, b, c.ID, KClaimSubmitted, ist(2026, 3, 3, 10, 0), "", nil)
	if f := flag(must(b.View(c.ID, ist(2026, 3, 23, 10, 0))), PClaimTATPortability); f.Status != FRunning || f.Limit != "30 days" {
		t.Errorf("portability at 20 days: %+v", f)
	}
}

// ---------- figures ----------

func TestFiguresAreConfirmedAsValues(t *testing.T) {
	p := Params{}
	now := ist(2026, 3, 1, 9, 0)
	if e := p.Get(PPreauthTAT); !e.Set || e.Value != 6 || e.Confirmed || e.Source == "" {
		t.Errorf("default = %+v", e)
	}
	if e := p.Get(PClaimQueryReply); e.Set {
		t.Errorf("an unsourced figure has a default: %+v", e)
	}
	if err := p.Confirm(PPreauthTAT, 8, now); err == nil {
		t.Error("confirmed a value the operator was not shown")
	}
	if err := p.Confirm(PPreauthTAT, 6, now); err != nil || !p.Get(PPreauthTAT).Confirmed {
		t.Fatalf("confirm: %v", err)
	}
	eight := int64(8)
	_ = p.SetValue(PPreauthTAT, &eight)
	if p.Get(PPreauthTAT).Confirmed {
		t.Error("a changed figure kept its confirmation")
	}
	if err := p.Confirm(PClaimQueryReply, 0, now); err == nil {
		t.Error("confirmed a figure that is not set")
	}
	big := int64(100000)
	if err := p.SetValue(PSurgerySecond, &big); err == nil {
		t.Error("a share over 100% was accepted")
	}
	late := int64(10 * 60)
	if err := p.SetValue(PWorkEnd, &late); err == nil {
		t.Error("a working day ending before it starts was accepted")
	}
	if err := p.SetValue("nope", nil); err == nil {
		t.Error("an unknown figure was set")
	}
}

// ---------- export ----------

func TestTheCSVCarriesNoBeneficiaryIDAndNoFormulas(t *testing.T) {
	b := New()
	now := ist(2026, 3, 1, 9, 0)
	if _, err := b.Open(Patient{Ref: "=HYPERLINK(1)", Name: "+Patient", BeneficiaryID: "PMJAY-SECRET-123"}, now); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := b.WriteCSV(&out, now); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if strings.Contains(s, "SECRET") || !strings.Contains(s, "'=HYPERLINK") || !strings.Contains(s, "'+Patient") {
		t.Errorf("csv:\n%s", s)
	}
}

func must(v CaseView, err error) CaseView {
	if err != nil {
		panic(err)
	}
	return v
}

// ---------- board ----------

func TestTheBoardPutsBreachesFirstAndShowsUnreadableCases(t *testing.T) {
	b, quiet, _ := bookWithCase(t)
	late, _ := b.Open(Patient{Ref: "IP-2", Name: "Second"}, ist(2026, 3, 2, 9, 0))
	_ = b.SetPackages(late.ID, []string{"DEMO-S1"}, ist(2026, 3, 2, 9, 0))
	rec(t, b, late.ID, KPreauthSubmitted, ist(2026, 3, 2, 11, 0), "", nil)
	rec(t, b, late.ID, KPreauthQuery, ist(2026, 3, 2, 12, 0), "Need X-ray", nil)
	done, _ := b.Open(Patient{Ref: "IP-3", Name: "Third"}, ist(2026, 3, 2, 9, 0))
	rec(t, b, done.ID, KClosed, ist(2026, 3, 2, 10, 0), "duplicate", nil)
	broken, _ := b.Open(Patient{Ref: "IP-4", Name: "Fourth"}, ist(2026, 3, 2, 9, 0))
	broken.Events = append(broken.Events, Event{Seq: 2, Kind: KPaid, At: ist(2026, 3, 2, 9, 30)}) // hand-edited file

	rows, n := b.Board(ist(2026, 3, 3, 12, 0))
	order := []string{}
	for _, r := range rows {
		order = append(order, r.ID)
	}
	if strings.Join(order, ",") != broken.ID+","+late.ID+","+quiet+","+done.ID {
		t.Errorf("board order = %v", order)
	}
	if rows[0].Error == "" || n.Unreadable != 1 {
		t.Errorf("an impossible history was not shown as unreadable: %+v", rows[0])
	}
	if n.Open != 2 || n.Breached != 1 || n.OpenQueries != 1 {
		t.Errorf("counts = %+v", n)
	}
}

func TestFigureInputReadsBackWhatItWrites(t *testing.T) {
	for _, d := range ParamDefs() {
		for _, v := range []int64{0, 1, 10, 660, 1080, 2500, 5000, 10000} {
			if v > d.Max {
				continue
			}
			s := FormatParam(d.Unit, v)
			back, err := ParseParam(d.Unit, s)
			if err != nil || back != v {
				t.Errorf("%s: %d written as %q reads back as %d, %v", d.Key, v, s, back, err)
			}
		}
	}
	for unit, bad := range map[string][]string{
		UnitBp:    {"0,1", "1.234", "-5", "", "abc", "50 %x"},
		UnitClock: {"11", "25:00", "11:60", "11.00", ""},
		UnitDays:  {"7.5", "-1", "1,5", "", "seven"},
	} {
		for _, s := range bad {
			if v, err := ParseParam(unit, s); err == nil {
				t.Errorf("%s: %q read as %d", unit, s, v)
			}
		}
	}
	if v, _ := ParseParam(UnitBp, "0.1%"); v != 10 {
		t.Errorf("0.1%% = %d bp", v)
	}
}
