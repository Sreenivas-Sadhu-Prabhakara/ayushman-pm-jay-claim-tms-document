package claims

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func amt(rupees int64) *int64 { p := rupees * 100; return &p }

// bookWithCase opens a case on 2 March 2026 with DEMO-S1 chosen.
func bookWithCase(t *testing.T) (*Book, string, time.Time) {
	t.Helper()
	b := New()
	now := ist(2026, 3, 2, 9, 0)
	b.LoadList(sampleList(t), now)
	c, err := b.Open(Patient{Ref: "IP/2026/101", Name: "Test Patient"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.SetPackages(c.ID, []string{"DEMO-S1"}, now); err != nil {
		t.Fatal(err)
	}
	return b, c.ID, now
}

func rec(t *testing.T, b *Book, id, kind string, at time.Time, note string, amount *int64) {
	t.Helper()
	if err := b.Record(id, Event{Kind: kind, At: at, Note: note, AmountPaise: amount}, at.Add(time.Minute)); err != nil {
		t.Fatalf("%s: %v", kind, err)
	}
}

func TestAFullCaseReachesPaid(t *testing.T) {
	b, id, _ := bookWithCase(t)
	rec(t, b, id, KPreauthSubmitted, ist(2026, 3, 2, 11, 0), "", nil)
	rec(t, b, id, KPreauthQuery, ist(2026, 3, 2, 13, 0), "Send the pre-op X-ray", nil)
	rec(t, b, id, KPreauthAnswer, ist(2026, 3, 2, 15, 0), "Uploaded", nil)
	rec(t, b, id, KPreauthApproved, ist(2026, 3, 2, 17, 0), "", nil)
	rec(t, b, id, KDischarged, ist(2026, 3, 5, 10, 0), "", nil)
	rec(t, b, id, KClaimSubmitted, ist(2026, 3, 6, 10, 0), "", nil)
	rec(t, b, id, KClaimApproved, ist(2026, 3, 12, 10, 0), "", amt(48000))
	if err := b.Record(id, Event{Kind: KPaid, At: ist(2026, 3, 20, 10, 0), AmountPaise: amt(48000), Ref: "UTR123"}, ist(2026, 3, 20, 11, 0)); err != nil {
		t.Fatal(err)
	}
	c, _ := b.Find(id)
	st, err := c.Replay()
	if err != nil {
		t.Fatal(err)
	}
	if st.Stage != SPaid || *st.PaidPaise != 4800000 || st.PaidRef != "UTR123" || !st.Terminal() {
		t.Fatalf("state = %+v", st)
	}
	if len(st.PreauthPayer) != 2 || st.PreauthPayer[0].To != ist(2026, 3, 2, 13, 0) || st.PreauthPayer[1].Open {
		t.Errorf("pre-auth payer intervals = %+v", st.PreauthPayer)
	}
	if len(st.Queries) != 1 || st.Queries[0].Open || st.Queries[0].Answer != "Uploaded" {
		t.Errorf("queries = %+v", st.Queries)
	}
}

func TestImpossibleStepsAreRefusedAndChangeNothing(t *testing.T) {
	b, id, now := bookWithCase(t)
	c, _ := b.Find(id)
	before := len(c.Events)
	for _, e := range []Event{
		{Kind: KPreauthApproved, At: now},
		{Kind: KDischarged, At: now},
		{Kind: KPaid, At: now, AmountPaise: amt(1)},
		{Kind: KClaimQuery, At: now, Note: "q"},
		{Kind: "made_up", At: now},
	} {
		if err := b.Record(id, e, now); err == nil {
			t.Errorf("%s from a new case was accepted", e.Kind)
		}
	}
	rec(t, b, id, KPreauthSubmitted, now, "", nil)
	if err := b.Record(id, Event{Kind: KPreauthQuery, At: now.Add(time.Minute)}, now.Add(2*time.Minute)); err == nil {
		t.Error("a query with no text was accepted")
	}
	if err := b.Record(id, Event{Kind: KPreauthRejected, At: now.Add(time.Minute)}, now.Add(2*time.Minute)); err == nil {
		t.Error("a rejection with no reason was accepted")
	}
	if err := b.Record(id, Event{Kind: KPreauthApproved, At: now.Add(48 * time.Hour)}, now.Add(time.Hour)); err == nil {
		t.Error("an approval two days in the future was accepted")
	}
	if len(c.Events) != before+1 {
		t.Errorf("refused entries were kept: %d events", len(c.Events))
	}
}

// Trap 16: the order things are recorded in must not change the answer.
func TestRecordingOrderDoesNotChangeTheClocks(t *testing.T) {
	inOrder, a, _ := bookWithCase(t)
	rec(t, inOrder, a, KPreauthSubmitted, ist(2026, 3, 2, 11, 0), "", nil)
	rec(t, inOrder, a, KPreauthQuery, ist(2026, 3, 2, 12, 0), "Need X-ray", nil)
	rec(t, inOrder, a, KPreauthAnswer, ist(2026, 3, 2, 14, 0), "Sent", nil)
	rec(t, inOrder, a, KPreauthApproved, ist(2026, 3, 2, 18, 0), "", nil)

	late, b, _ := bookWithCase(t)
	rec(t, late, b, KPreauthSubmitted, ist(2026, 3, 2, 11, 0), "", nil)
	rec(t, late, b, KPreauthApproved, ist(2026, 3, 2, 18, 0), "", nil)
	// The query turns up later: void the approval, record the query and answer
	// at the times they happened, record the approval again.
	if err := late.Void(b, 4, "query was missed out", ist(2026, 3, 3, 9, 0)); err != nil {
		t.Fatal(err)
	}
	rec(t, late, b, KPreauthQuery, ist(2026, 3, 2, 12, 0), "Need X-ray", nil)
	rec(t, late, b, KPreauthAnswer, ist(2026, 3, 2, 14, 0), "Sent", nil)
	rec(t, late, b, KPreauthApproved, ist(2026, 3, 2, 18, 0), "", nil)

	now := ist(2026, 3, 4, 12, 0)
	va, _ := inOrder.View(a, now)
	vb, _ := late.View(b, now)
	ja, _ := json.Marshal(va.Flags)
	jb, _ := json.Marshal(vb.Flags)
	if string(ja) != string(jb) {
		t.Fatalf("flags differ by recording order:\n%s\n%s", ja, jb)
	}
	if va.State.Stage != vb.State.Stage || len(va.State.PreauthPayer) != len(vb.State.PreauthPayer) {
		t.Fatalf("states differ: %v / %v", va.State.Stage, vb.State.Stage)
	}
	// 11–12 and 14–18 with the payer: 5 working hours, inside 6.
	if f := va.Flags[0]; f.Status != FMet || f.Elapsed != "5 h 00 m working" {
		t.Errorf("pre-auth flag = %+v", f)
	}

	// The same four milestones stored in a scrambled recording order replay
	// to the same history, because replay goes by when each happened.
	c, _ := inOrder.Find(a)
	scrambled := &Case{ID: "X", Events: append([]Event{}, c.Events[:2]...)}
	for i, k := range []int{5, 2, 4, 3} {
		e := c.Events[k]
		e.Seq = i + 3
		scrambled.Events = append(scrambled.Events, e)
	}
	got, err := scrambled.Replay()
	if err != nil {
		t.Fatal(err)
	}
	want, _ := c.Replay()
	jg, _ := json.Marshal(got.PreauthPayer)
	jw, _ := json.Marshal(want.PreauthPayer)
	if got.Stage != want.Stage || string(jg) != string(jw) {
		t.Errorf("scrambled order replays differently:\n%s\n%s", jg, jw)
	}
}

// A query typed in a day late is aged from when it was raised, not recorded.
func TestALateRecordedQueryIsAgedFromWhenItWasRaised(t *testing.T) {
	b, id, _ := bookWithCase(t)
	rec(t, b, id, KPreauthSubmitted, ist(2026, 3, 2, 11, 0), "", nil)
	raised := ist(2026, 3, 2, 12, 0)
	if err := b.Record(id, Event{Kind: KPreauthQuery, At: raised, Note: "Need X-ray"}, ist(2026, 3, 3, 10, 0)); err != nil {
		t.Fatal(err)
	}
	v, _ := b.View(id, ist(2026, 3, 3, 10, 0))
	var q Flag
	for _, f := range v.Flags {
		if f.Key == PPreauthQueryReply {
			q = f
		}
	}
	if q.Status != FBreached || q.Elapsed != "22 h 00 m" {
		t.Errorf("query flag = %+v", q)
	}
}

func TestVoidsAreCorrectionsNotDeletions(t *testing.T) {
	b, id, now := bookWithCase(t)
	rec(t, b, id, KPreauthSubmitted, now, "", nil)
	rec(t, b, id, KPreauthApproved, now.Add(time.Hour), "", nil)
	c, _ := b.Find(id)

	if err := b.Void(id, 3, "", now.Add(2*time.Hour)); err == nil {
		t.Error("a void with no reason was accepted")
	}
	if err := b.Void(id, 3, "submitted by mistake", now.Add(2*time.Hour)); err == nil {
		t.Error("voiding the submission under a later approval was accepted")
	}
	if err := b.Void(id, 1, "wrong patient", now.Add(2*time.Hour)); err == nil {
		t.Error("the opening entry was voided")
	}
	if err := b.Void(id, 99, "x", now.Add(2*time.Hour)); err == nil {
		t.Error("a void of nothing was accepted")
	}
	if err := b.Void(id, 4, "approval was for another case", now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := b.Void(id, 4, "again", now.Add(3*time.Hour)); err == nil {
		t.Error("an entry was voided twice")
	}
	if err := b.Void(id, 5, "undo", now.Add(3*time.Hour)); err == nil {
		t.Error("a void was voided")
	}
	st, _ := c.Replay()
	if st.Stage != SPreauthPending || st.Voided[4] != 5 || len(c.Events) != 5 {
		t.Errorf("after void: stage %s, voided %v, %d events", st.Stage, st.Voided, len(c.Events))
	}
}

func TestAClosedCaseTakesNoMoreMilestones(t *testing.T) {
	b, id, now := bookWithCase(t)
	if err := b.Record(id, Event{Kind: KClosed, At: now}, now); err == nil {
		t.Error("closed without a reason")
	}
	rec(t, b, id, KClosed, now, "patient went elsewhere", nil)
	if err := b.Record(id, Event{Kind: KPreauthSubmitted, At: now.Add(time.Minute)}, now.Add(time.Minute)); err == nil {
		t.Error("a milestone after closing was accepted")
	}
	v, _ := b.View(id, now)
	if len(v.Flags) != 0 || v.State.CloseReason != "patient went elsewhere" {
		t.Errorf("closed case: %+v", v.Flags)
	}
}

// Trap 20: one reference typed two ways is one case.
func TestTheSameReferenceTypedTwoWaysIsRefused(t *testing.T) {
	b, _, now := bookWithCase(t)
	if _, err := b.Open(Patient{Ref: "ip 2026 101", Name: "Someone"}, now); err == nil || !strings.Contains(err.Error(), "C-0001") {
		t.Errorf("duplicate reference: %v", err)
	}
	if _, err := b.Open(Patient{Ref: " - ", Name: "x"}, now); err == nil {
		t.Error("a blank reference was accepted")
	}
	if _, err := b.Open(Patient{Ref: "IP-2", Name: "x", Admitted: "2027-01-01"}, now); err == nil {
		t.Error("a future admission date was accepted")
	}
}

func TestPackagesCannotChangeOnceTheClaimIsIn(t *testing.T) {
	b, id, now := bookWithCase(t)
	if err := b.SetPackages(id, []string{"DEMO-S9"}, now); err == nil || !strings.Contains(err.Error(), "DEMO-S1") {
		t.Errorf("unknown code: %v", err)
	}
	if err := b.SetPackages(id, []string{"DEMO-S1", "demo s1"}, now); err == nil {
		t.Error("one package chosen twice was accepted")
	}
	rec(t, b, id, KPreauthSubmitted, now, "", nil)
	rec(t, b, id, KPreauthApproved, now.Add(time.Hour), "", nil)
	rec(t, b, id, KDischarged, now.Add(2*time.Hour), "", nil)
	rec(t, b, id, KClaimSubmitted, now.Add(3*time.Hour), "", nil)
	if err := b.SetPackages(id, []string{"DEMO-S2"}, now.Add(4*time.Hour)); err == nil {
		t.Error("packages changed after the claim went in")
	}
}

func TestAShortPaymentDoesNotReadAsSettled(t *testing.T) {
	b, id, _ := bookWithCase(t)
	rec(t, b, id, KPreauthSubmitted, ist(2026, 3, 2, 11, 0), "", nil)
	rec(t, b, id, KPreauthApproved, ist(2026, 3, 2, 12, 0), "", nil)
	rec(t, b, id, KDischarged, ist(2026, 3, 5, 10, 0), "", nil)
	rec(t, b, id, KClaimSubmitted, ist(2026, 3, 6, 10, 0), "", nil)
	rec(t, b, id, KClaimApproved, ist(2026, 3, 12, 10, 0), "", amt(48000))
	short := int64(4775309) // ₹47,753.09 against ₹48,000.00 approved: ₹246.91 short
	if err := b.Record(id, Event{Kind: KPaid, At: ist(2026, 3, 20, 10, 0), AmountPaise: &short}, ist(2026, 3, 20, 11, 0)); err != nil {
		t.Fatal(err)
	}
	now := ist(2026, 3, 21, 10, 0)
	v, _ := b.View(id, now)
	if f := flag(v, "shortfall"); f.Status != FOpen || !strings.Contains(f.Detail, "₹246.91 short") {
		t.Errorf("short payment flag = %+v", f)
	}
	rows, n := b.Board(now)
	if rows[0].Terminal || n.Open != 1 || rows[0].Worst == nil || rows[0].Worst.Key != "shortfall" {
		t.Errorf("a short-paid case left the open cases: %+v %+v", rows[0], n)
	}
	// Closing it with a reason (TDS, an accepted deduction) is how the operator settles it.
	rec(t, b, id, KClosed, ist(2026, 3, 21, 10, 0), "difference is TDS", nil)
	if rows, n = b.Board(now.Add(time.Hour)); !rows[0].Terminal || n.Open != 0 {
		t.Errorf("a closed case stayed open: %+v %+v", rows[0], n)
	}
	// Paid in full: no flag.
	b2, id2, _ := bookWithCase(t)
	rec(t, b2, id2, KPreauthSubmitted, ist(2026, 3, 2, 11, 0), "", nil)
	rec(t, b2, id2, KPreauthApproved, ist(2026, 3, 2, 12, 0), "", nil)
	rec(t, b2, id2, KDischarged, ist(2026, 3, 5, 10, 0), "", nil)
	rec(t, b2, id2, KClaimSubmitted, ist(2026, 3, 6, 10, 0), "", nil)
	rec(t, b2, id2, KClaimApproved, ist(2026, 3, 12, 10, 0), "", amt(48000))
	rec(t, b2, id2, KPaid, ist(2026, 3, 20, 10, 0), "", amt(48000))
	if v, _ := b2.View(id2, now); flag(v, "shortfall").Key != "" {
		t.Error("a full payment was flagged short")
	}
}
