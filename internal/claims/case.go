package claims

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// A case is an append-only list of events. Nothing in it is edited or
// deleted: a mistake is corrected by a void event that names the entry it
// cancels and says why, and both stay in the history. Where the case stands
// — its stage, who it is waiting on, the clocks behind every SLA flag — is
// worked out by replaying the events every time, never stored.
//
// Every milestone carries two times: when it happened on TMS (typed by the
// operator, or now) and when it was recorded here (always the machine's
// clock). Milestones are replayed in the order they happened, so a query
// recorded a day late gives exactly the clocks it would have given if it had
// been recorded on time.

// Event kinds.
const (
	KCreated          = "created"
	KPackages         = "packages_set"
	KDoc              = "doc_marked"
	KPreauthSubmitted = "preauth_submitted"
	KPreauthQuery     = "preauth_query_raised"
	KPreauthAnswer    = "preauth_query_answered"
	KPreauthApproved  = "preauth_approved"
	KPreauthRejected  = "preauth_rejected"
	KDischarged       = "discharged"
	KClaimSubmitted   = "claim_submitted"
	KClaimQuery       = "claim_query_raised"
	KClaimAnswer      = "claim_query_answered"
	KClaimApproved    = "claim_approved"
	KClaimRejected    = "claim_rejected"
	KPaid             = "paid"
	KClosed           = "closed"
	KVoid             = "void"
)

var kindLabels = map[string]string{
	KCreated:          "Case opened",
	KPackages:         "Packages chosen",
	KDoc:              "Document marked",
	KPreauthSubmitted: "Pre-auth submitted on TMS",
	KPreauthQuery:     "Pre-auth query raised by the payer",
	KPreauthAnswer:    "Pre-auth query answered",
	KPreauthApproved:  "Pre-auth approved",
	KPreauthRejected:  "Pre-auth rejected",
	KDischarged:       "Patient discharged",
	KClaimSubmitted:   "Claim submitted on TMS",
	KClaimQuery:       "Claim query raised by the payer",
	KClaimAnswer:      "Claim query answered",
	KClaimApproved:    "Claim approved",
	KClaimRejected:    "Claim rejected",
	KPaid:             "Payment received",
	KClosed:           "Case closed",
	KVoid:             "Entry voided",
}

// KindLabel names an event kind for people.
func KindLabel(kind string) string {
	if l, ok := kindLabels[kind]; ok {
		return l
	}
	return kind
}

// Stages, in order.
const (
	SNew             = "new"
	SPreauthPending  = "preauth_pending"
	SPreauthQuery    = "preauth_query"
	SPreauthApproved = "preauth_approved"
	SPreauthRejected = "preauth_rejected"
	SDischarged      = "discharged"
	SClaimPending    = "claim_pending"
	SClaimQuery      = "claim_query"
	SClaimApproved   = "claim_approved"
	SClaimRejected   = "claim_rejected"
	SPaid            = "paid"
	SClosed          = "closed"
)

var stageLabels = map[string]string{
	SNew:             "New: pre-auth not yet submitted",
	SPreauthPending:  "Pre-auth with the payer",
	SPreauthQuery:    "Pre-auth query: hospital to answer",
	SPreauthApproved: "Pre-auth approved: in treatment",
	SPreauthRejected: "Pre-auth rejected",
	SDischarged:      "Discharged: claim not yet submitted",
	SClaimPending:    "Claim with the payer",
	SClaimQuery:      "Claim query: hospital to answer",
	SClaimApproved:   "Claim approved: awaiting payment",
	SClaimRejected:   "Claim rejected",
	SPaid:            "Paid",
	SClosed:          "Closed",
}

// StageLabel names a stage for people.
func StageLabel(stage string) string { return stageLabels[stage] }

// Who the case is waiting on.
const (
	OnHospital = "hospital"
	OnPayer    = "payer"
	OnNobody   = ""
)

// WaitingOn says whose move it is.
func WaitingOn(stage string) string {
	switch stage {
	case SPreauthPending, SClaimPending, SClaimApproved:
		return OnPayer
	case SNew, SPreauthQuery, SPreauthApproved, SDischarged, SClaimQuery:
		return OnHospital
	}
	return OnNobody
}

// transitions: for each milestone, the stages it may follow and the stage it leads to.
var transitions = map[string]struct {
	from []string
	to   string
}{
	KPreauthSubmitted: {[]string{SNew}, SPreauthPending},
	KPreauthQuery:     {[]string{SPreauthPending}, SPreauthQuery},
	KPreauthAnswer:    {[]string{SPreauthQuery}, SPreauthPending},
	KPreauthApproved:  {[]string{SPreauthPending}, SPreauthApproved},
	KPreauthRejected:  {[]string{SPreauthPending, SPreauthQuery}, SPreauthRejected},
	KDischarged:       {[]string{SPreauthApproved}, SDischarged},
	KClaimSubmitted:   {[]string{SDischarged}, SClaimPending},
	KClaimQuery:       {[]string{SClaimPending}, SClaimQuery},
	KClaimAnswer:      {[]string{SClaimQuery}, SClaimPending},
	KClaimApproved:    {[]string{SClaimPending}, SClaimApproved},
	KClaimRejected:    {[]string{SClaimPending, SClaimQuery}, SClaimRejected},
	KPaid:             {[]string{SClaimApproved}, SPaid},
}

// IsMilestone reports whether a kind moves the case along.
func IsMilestone(kind string) bool {
	_, ok := transitions[kind]
	return ok || kind == KClosed
}

// NextKinds lists the milestones that can be recorded from a stage.
func NextKinds(stage string) []string {
	var out []string
	for _, k := range milestoneOrder {
		if k == KClosed {
			if stage != SClosed {
				out = append(out, k)
			}
			continue
		}
		for _, f := range transitions[k].from {
			if f == stage {
				out = append(out, k)
			}
		}
	}
	return out
}

var milestoneOrder = []string{KPreauthSubmitted, KPreauthQuery, KPreauthAnswer, KPreauthApproved, KPreauthRejected,
	KDischarged, KClaimSubmitted, KClaimQuery, KClaimAnswer, KClaimApproved, KClaimRejected, KPaid, KClosed}

// Patient is what the case is about. The beneficiary ID is optional; the
// hospital's own reference (IP or registration number) is required.
type Patient struct {
	Ref           string `json:"ref"`
	Name          string `json:"name"`
	BeneficiaryID string `json:"beneficiaryId,omitempty"`
	Portability   bool   `json:"portability,omitempty"`
	Admitted      string `json:"admitted,omitempty"`
}

// PackageSnap is a package as it stood in the list it was chosen from. The
// case keeps this copy, so loading a new list never re-prices it behind the
// operator's back.
type PackageSnap struct {
	Package
	ListName    string `json:"listName"`
	ListVersion string `json:"listVersion"`
}

// PricingSnap is the pricing rule in force when the packages were chosen.
type PricingSnap struct {
	FirstBp      int64    `json:"firstBp"`
	SecondBp     int64    `json:"secondBp"`
	RestBp       int64    `json:"restBp"`
	IncentiveBp  int64    `json:"incentiveBp"`
	IncentiveSet bool     `json:"incentiveSet"`
	Unconfirmed  []string `json:"unconfirmed,omitempty"`
}

// Event is one entry in a case's history.
type Event struct {
	Seq        int       `json:"seq"`
	Kind       string    `json:"kind"`
	At         time.Time `json:"at"`
	RecordedAt time.Time `json:"recordedAt"`
	Note       string    `json:"note,omitempty"`

	Patient     *Patient      `json:"patient,omitempty"`
	Packages    []PackageSnap `json:"packages,omitempty"`
	Pricing     *PricingSnap  `json:"pricing,omitempty"`
	AmountPaise *int64        `json:"amountPaise,omitempty"`
	Ref         string        `json:"ref,omitempty"`

	Stage    string `json:"stage,omitempty"`
	DocKey   string `json:"docKey,omitempty"`
	DocLabel string `json:"docLabel,omitempty"`
	Present  bool   `json:"present,omitempty"`
	Where    string `json:"where,omitempty"`

	Target int `json:"target,omitempty"`

	// Set on a submission: what this tool's checklist showed at that moment.
	SubmitVerdict   string   `json:"submitVerdict,omitempty"`
	MissingAtSubmit []string `json:"missingAtSubmit,omitempty"`
}

// Case is one patient's PM-JAY claim, from pre-auth to payment.
type Case struct {
	ID     string  `json:"id"`
	Events []Event `json:"events"`
}

// Interval is a stretch of time the case spent with the payer.
type Interval struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	Open bool      `json:"open"`
}

// Query is one query from the payer and the hospital's answer.
type Query struct {
	Stage      string    `json:"stage"`
	RaisedAt   time.Time `json:"raisedAt"`
	Text       string    `json:"text"`
	AnsweredAt time.Time `json:"answeredAt,omitempty"`
	Answer     string    `json:"answer,omitempty"`
	Open       bool      `json:"open"`
}

// DocMark is the last word recorded on one checklist item.
type DocMark struct {
	Stage   string    `json:"stage"`
	Key     string    `json:"key"`
	Label   string    `json:"label"`
	Present bool      `json:"present"`
	Where   string    `json:"where,omitempty"`
	At      time.Time `json:"at"`
}

// State is a case replayed.
type State struct {
	Patient     Patient            `json:"patient"`
	OpenedAt    time.Time          `json:"openedAt"`
	Stage       string             `json:"stage"`
	Packages    []PackageSnap      `json:"packages"`
	Pricing     *PricingSnap       `json:"pricing,omitempty"`
	Marks       map[string]DocMark `json:"marks"`
	CloseReason string             `json:"closeReason,omitempty"`

	PreauthPayer []Interval `json:"preauthPayer"`
	ClaimPayer   []Interval `json:"claimPayer"`
	Queries      []Query    `json:"queries"`

	PreauthSubmittedAt time.Time `json:"preauthSubmittedAt,omitempty"`
	PreauthDecidedAt   time.Time `json:"preauthDecidedAt,omitempty"`
	DischargedAt       time.Time `json:"dischargedAt,omitempty"`
	ClaimSubmittedAt   time.Time `json:"claimSubmittedAt,omitempty"`
	ClaimDecidedAt     time.Time `json:"claimDecidedAt,omitempty"`
	PaidAt             time.Time `json:"paidAt,omitempty"`

	PreauthApprovedPaise *int64 `json:"preauthApprovedPaise,omitempty"`
	ClaimApprovedPaise   *int64 `json:"claimApprovedPaise,omitempty"`
	PaidPaise            *int64 `json:"paidPaise,omitempty"`
	PaidRef              string `json:"paidRef,omitempty"`

	Voided map[int]int `json:"voided"`
}

// Terminal reports whether nothing more is expected on the case.
func (s State) Terminal() bool {
	switch s.Stage {
	case SPreauthRejected, SClaimRejected, SPaid, SClosed:
		return true
	}
	return false
}

// OpenQuery returns the query the hospital still has to answer, if any.
func (s State) OpenQuery() (Query, bool) {
	for i := len(s.Queries) - 1; i >= 0; i-- {
		if s.Queries[i].Open {
			return s.Queries[i], true
		}
	}
	return Query{}, false
}

// Replay works out where the case stands from its events. An error means the
// events do not make a possible history; Record never saves such a case.
func (c *Case) Replay() (State, error) {
	st := State{Marks: map[string]DocMark{}, Voided: map[int]int{}, Stage: SNew,
		PreauthPayer: []Interval{}, ClaimPayer: []Interval{}, Queries: []Query{}, Packages: []PackageSnap{}}
	if len(c.Events) == 0 || c.Events[0].Kind != KCreated || c.Events[0].Patient == nil {
		return st, errors.New("the case has no opening entry")
	}
	bySeq := map[int]Event{}
	for i, e := range c.Events {
		if e.Seq != i+1 {
			return st, fmt.Errorf("entry %d is numbered %d: the history is out of order", i+1, e.Seq)
		}
		bySeq[e.Seq] = e
		if e.Kind != KVoid {
			continue
		}
		t, ok := bySeq[e.Target]
		switch {
		case !ok || e.Target >= e.Seq:
			return st, fmt.Errorf("entry %d voids entry %d, which does not come before it", e.Seq, e.Target)
		case t.Kind == KVoid:
			return st, fmt.Errorf("entry %d voids a void: record the original again instead", e.Seq)
		case t.Kind == KCreated:
			return st, errors.New("the opening entry cannot be voided: close the case instead")
		}
		if by, dup := st.Voided[e.Target]; dup {
			return st, fmt.Errorf("entry %d is already voided by entry %d", e.Target, by)
		}
		st.Voided[e.Target] = e.Seq
	}
	st.Patient, st.OpenedAt = *c.Events[0].Patient, c.Events[0].At

	var milestones []Event
	for _, e := range c.Events[1:] {
		if _, gone := st.Voided[e.Seq]; gone || e.Kind == KVoid {
			continue
		}
		switch e.Kind {
		case KPackages:
			st.Packages, st.Pricing = append([]PackageSnap{}, e.Packages...), e.Pricing
		case KDoc:
			st.Marks[e.Stage+"|"+e.DocKey] = DocMark{Stage: e.Stage, Key: e.DocKey, Label: e.DocLabel, Present: e.Present, Where: e.Where, At: e.RecordedAt}
		default:
			if !IsMilestone(e.Kind) {
				return st, fmt.Errorf("entry %d is of an unknown kind %q", e.Seq, e.Kind)
			}
			milestones = append(milestones, e)
		}
	}
	sort.SliceStable(milestones, func(i, j int) bool {
		if !milestones[i].At.Equal(milestones[j].At) {
			return milestones[i].At.Before(milestones[j].At)
		}
		return milestones[i].Seq < milestones[j].Seq
	})

	closePayer := func(list []Interval, at time.Time) {
		if n := len(list); n > 0 && list[n-1].Open {
			list[n-1].To, list[n-1].Open = at, false
		}
	}
	for _, e := range milestones {
		if st.Stage == SClosed {
			return st, fmt.Errorf("%s (%s) comes after the case was closed", KindLabel(e.Kind), e.At.In(IST).Format("2 Jan 2006 15:04"))
		}
		if e.Kind == KClosed {
			closePayer(st.PreauthPayer, e.At)
			closePayer(st.ClaimPayer, e.At)
			st.Stage, st.CloseReason = SClosed, e.Note
			continue
		}
		tr := transitions[e.Kind]
		ok := false
		for _, f := range tr.from {
			ok = ok || f == st.Stage
		}
		if !ok {
			return st, fmt.Errorf("%s at %s cannot follow \"%s\": record or void the entries in between first",
				KindLabel(e.Kind), e.At.In(IST).Format("2 Jan 2006 15:04"), StageLabel(st.Stage))
		}
		switch e.Kind {
		case KPreauthSubmitted:
			st.PreauthSubmittedAt = e.At
			st.PreauthPayer = append(st.PreauthPayer, Interval{From: e.At, Open: true})
		case KPreauthAnswer, KClaimAnswer:
			n := len(st.Queries) - 1
			st.Queries[n].AnsweredAt, st.Queries[n].Answer, st.Queries[n].Open = e.At, e.Note, false
			if e.Kind == KPreauthAnswer {
				st.PreauthPayer = append(st.PreauthPayer, Interval{From: e.At, Open: true})
			} else {
				st.ClaimPayer = append(st.ClaimPayer, Interval{From: e.At, Open: true})
			}
		case KPreauthQuery:
			closePayer(st.PreauthPayer, e.At)
			st.Queries = append(st.Queries, Query{Stage: "preauth", RaisedAt: e.At, Text: e.Note, Open: true})
		case KClaimQuery:
			closePayer(st.ClaimPayer, e.At)
			st.Queries = append(st.Queries, Query{Stage: "claim", RaisedAt: e.At, Text: e.Note, Open: true})
		case KPreauthApproved, KPreauthRejected:
			closePayer(st.PreauthPayer, e.At)
			if n := len(st.Queries) - 1; n >= 0 && st.Queries[n].Open {
				st.Queries[n].Open = false // a rejection closes the query with it
			}
			st.PreauthDecidedAt = e.At
			if e.Kind == KPreauthApproved {
				st.PreauthApprovedPaise = e.AmountPaise
			}
		case KDischarged:
			st.DischargedAt = e.At
		case KClaimSubmitted:
			st.ClaimSubmittedAt = e.At
			st.ClaimPayer = append(st.ClaimPayer, Interval{From: e.At, Open: true})
		case KClaimApproved, KClaimRejected:
			closePayer(st.ClaimPayer, e.At)
			if n := len(st.Queries) - 1; n >= 0 && st.Queries[n].Open {
				st.Queries[n].Open = false
			}
			st.ClaimDecidedAt = e.At
			if e.Kind == KClaimApproved {
				st.ClaimApprovedPaise = e.AmountPaise
			}
		case KPaid:
			st.PaidAt, st.PaidPaise, st.PaidRef = e.At, e.AmountPaise, e.Ref
		}
		st.Stage = tr.to
	}
	return st, nil
}

// FutureSlack is how far ahead of the machine's clock an event time may be,
// to forgive a phone and a PC that disagree by a minute or two.
const FutureSlack = 5 * time.Minute

// Record appends an event after checking it, and refuses it if the history
// it would make is impossible. The case is unchanged on any error.
func (c *Case) Record(e Event, now time.Time) error {
	e.Seq = len(c.Events) + 1
	e.RecordedAt = now
	e.Note = strings.TrimSpace(e.Note)
	if e.Kind == KCreated {
		return errors.New("a case is opened once")
	}
	if IsMilestone(e.Kind) {
		if e.At.IsZero() {
			e.At = now
		}
		if e.At.After(now.Add(FutureSlack)) {
			return fmt.Errorf("%s is in the future: give the time it happened on TMS", e.At.In(IST).Format("2 Jan 2006 15:04"))
		}
		if e.At.Before(c.Events[0].At.AddDate(-1, 0, 0)) {
			return fmt.Errorf("%s is more than a year before the case was opened: check the date", e.At.In(IST).Format("2 Jan 2006"))
		}
	} else {
		e.At = now
	}
	switch e.Kind {
	case KPreauthQuery, KClaimQuery:
		if e.Note == "" {
			return errors.New("write down what the query asks, so it can be answered")
		}
	case KPreauthRejected, KClaimRejected, KClosed, KVoid:
		if e.Note == "" {
			return fmt.Errorf("%s needs a reason", strings.ToLower(KindLabel(e.Kind)))
		}
	case KClaimApproved, KPaid:
		if e.AmountPaise == nil {
			return fmt.Errorf("%s needs the amount", strings.ToLower(KindLabel(e.Kind)))
		}
	case KPackages:
		if len(e.Packages) == 0 {
			return errors.New("choose at least one package")
		}
	case KDoc:
		if e.Stage != "preauth" && e.Stage != "claim" {
			return fmt.Errorf("checklist %q is not preauth or claim", e.Stage)
		}
		if e.DocKey == "" || e.DocLabel == "" {
			return errors.New("which document?")
		}
	}
	next := &Case{ID: c.ID, Events: append(append([]Event{}, c.Events...), e)}
	if _, err := next.Replay(); err != nil {
		return err
	}
	c.Events = next.Events
	return nil
}

// NewCase opens a case.
func NewCase(id string, p Patient, now time.Time) (*Case, error) {
	p.Ref, p.Name = strings.TrimSpace(p.Ref), strings.TrimSpace(p.Name)
	p.BeneficiaryID, p.Admitted = strings.TrimSpace(p.BeneficiaryID), strings.TrimSpace(p.Admitted)
	if Norm(p.Ref) == "" {
		return nil, errors.New("give the hospital's own reference for the case (IP or registration number)")
	}
	if p.Name == "" {
		return nil, errors.New("give the patient's name")
	}
	if p.Admitted != "" {
		d, err := time.ParseInLocation("2006-01-02", p.Admitted, IST)
		if err != nil {
			return nil, fmt.Errorf("admission date %q is not a date (YYYY-MM-DD)", p.Admitted)
		}
		if d.After(now) {
			return nil, errors.New("the admission date is in the future")
		}
	}
	return &Case{ID: id, Events: []Event{{Seq: 1, Kind: KCreated, At: now, RecordedAt: now, Patient: &p}}}, nil
}
