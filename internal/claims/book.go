package claims

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// Book is everything the tool keeps: the hospital, its figures, its general
// document lists, the loaded package list and the cases. It is the whole of
// the data file.
type Book struct {
	Version  int          `json:"version"`
	Hospital Hospital     `json:"hospital"`
	Params   Params       `json:"params"`
	DocLists *DocLists    `json:"docLists,omitempty"`
	List     *PackageList `json:"packageList,omitempty"`
	Cases    []*Case      `json:"cases"`
	NextCase int          `json:"nextCase"`
}

// New starts an empty book.
func New() *Book {
	b := &Book{Version: 1}
	b.Normalise()
	return b
}

// Normalise fills what a freshly decoded file may leave nil.
func (b *Book) Normalise() {
	if b.Version == 0 {
		b.Version = 1
	}
	if b.Params == nil {
		b.Params = Params{}
	}
	if b.Cases == nil {
		b.Cases = []*Case{}
	}
	if b.NextCase < len(b.Cases) {
		b.NextCase = len(b.Cases)
	}
}

// Lists returns the general document lists in force.
func (b *Book) Lists() DocLists {
	if b.DocLists == nil {
		return DefaultDocLists()
	}
	return *b.DocLists
}

// SetLists replaces the general document lists, dropping blanks and repeats.
func (b *Book) SetLists(l DocLists) {
	clean := func(in []string) []string {
		out := []string{}
		seen := map[string]bool{}
		for _, s := range in {
			s = strings.TrimSpace(s)
			if Norm(s) == "" || seen[Norm(s)] {
				continue
			}
			seen[Norm(s)] = true
			out = append(out, s)
		}
		return out
	}
	b.DocLists = &DocLists{Preauth: clean(l.Preauth), Claim: clean(l.Claim)}
}

// Find returns a case by its ID.
func (b *Book) Find(id string) (*Case, error) {
	for _, c := range b.Cases {
		if c.ID == id {
			return c, nil
		}
	}
	return nil, fmt.Errorf("there is no case %q", id)
}

// Open starts a case. Two cases cannot share a hospital reference, compared
// without case, spaces or punctuation.
func (b *Book) Open(p Patient, now time.Time) (*Case, error) {
	for _, c := range b.Cases {
		if st, err := c.Replay(); err == nil && Norm(st.Patient.Ref) == Norm(p.Ref) {
			return nil, fmt.Errorf("case %s already has the reference %q: open that one", c.ID, st.Patient.Ref)
		}
	}
	c, err := NewCase(fmt.Sprintf("C-%04d", b.NextCase+1), p, now)
	if err != nil {
		return nil, err
	}
	b.NextCase++
	b.Cases = append(b.Cases, c)
	return c, nil
}

func (b *Book) state(id string) (*Case, State, error) {
	c, err := b.Find(id)
	if err != nil {
		return nil, State{}, err
	}
	st, err := c.Replay()
	if err != nil {
		return nil, State{}, fmt.Errorf("case %s cannot be read: %w", id, err)
	}
	return c, st, nil
}

// SetPackages chooses a case's packages from the loaded list, by code.
func (b *Book) SetPackages(id string, codes []string, now time.Time) error {
	c, st, err := b.state(id)
	if err != nil {
		return err
	}
	switch st.Stage {
	case SNew, SPreauthPending, SPreauthQuery, SPreauthApproved, SDischarged:
	default:
		return fmt.Errorf("the case is at \"%s\": the packages are what was claimed and are no longer changed here", StageLabel(st.Stage))
	}
	if b.List == nil || len(b.List.Packages) == 0 {
		return errors.New("no package list is loaded: load your State's list under Packages first")
	}
	var snaps []PackageSnap
	seen := map[string]bool{}
	for _, code := range codes {
		if Norm(code) == "" {
			continue
		}
		p, ok := b.List.Find(code)
		if !ok {
			msg := fmt.Sprintf("%q is not in your loaded list (%s, %s)", code, b.List.Name, b.List.Version)
			if like := b.List.LookAlikes(code); len(like) > 0 {
				msg += "; codes that start the same way: " + strings.Join(like, ", ")
			}
			return errors.New(msg)
		}
		if seen[Norm(p.Code)] {
			return fmt.Errorf("package %s is chosen twice", p.Code)
		}
		seen[Norm(p.Code)] = true
		snaps = append(snaps, PackageSnap{Package: p, ListName: b.List.Name, ListVersion: b.List.Version})
	}
	pricing := PricingFrom(b.Params)
	return c.Record(Event{Kind: KPackages, Packages: snaps, Pricing: &pricing}, now)
}

// MarkDoc records whether one checklist item is in hand, and where.
func (b *Book) MarkDoc(id, stage, key string, present bool, where string, now time.Time) error {
	c, st, err := b.state(id)
	if err != nil {
		return err
	}
	label := ""
	for _, q := range RequiredDocs(stage, st.Packages, b.Lists()) {
		if q.Key == key {
			label = q.Label
		}
	}
	if m, ok := st.Marks[stage+"|"+key]; ok && label == "" {
		label = m.Label // a leftover tick can still be taken off
	}
	if label == "" {
		return fmt.Errorf("that document is not on this case's %s checklist", stage)
	}
	return c.Record(Event{Kind: KDoc, Stage: stage, DocKey: key, DocLabel: label, Present: present, Where: strings.TrimSpace(where)}, now)
}

// Record appends a milestone or a close. A submission keeps what the
// checklist showed at that moment, so the history says whether it went in
// complete.
func (b *Book) Record(id string, e Event, now time.Time) error {
	c, st, err := b.state(id)
	if err != nil {
		return err
	}
	if !IsMilestone(e.Kind) {
		return fmt.Errorf("%q is not something that happens to a case", e.Kind)
	}
	stage := ""
	switch e.Kind {
	case KPreauthSubmitted:
		stage = StagePreauth
	case KClaimSubmitted:
		stage = StageClaim
	}
	if stage != "" {
		r := Judge(stage, st, b.Lists(), b.Hospital)
		e.SubmitVerdict = r.Verdict
		e.MissingAtSubmit = append(append([]string{}, r.Problems...), r.Missing...)
	}
	return c.Record(e, now)
}

// Void cancels an earlier entry, with a reason. The entry stays in the history.
func (b *Book) Void(id string, target int, reason string, now time.Time) error {
	c, err := b.Find(id)
	if err != nil {
		return err
	}
	return c.Record(Event{Kind: KVoid, Target: target, Note: reason}, now)
}

// LoadList replaces the package list. Cases keep the packages they were
// priced at; the impacts say which open cases differ from the new list.
func (b *Book) LoadList(l PackageList, now time.Time) []Impact {
	imp := Impacts(b.Cases, l)
	l.LoadedAt = now
	b.List = &l
	return imp
}

// EventView is a history entry with what has happened to it since.
type EventView struct {
	Event
	Label    string `json:"label"`
	VoidedBy int    `json:"voidedBy,omitempty"`
}

// KindOption is a milestone that can be recorded next.
type KindOption struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

// CaseView is one case worked out for the screen.
type CaseView struct {
	ID         string       `json:"id"`
	State      State        `json:"state"`
	StageLabel string       `json:"stageLabel"`
	WaitingOn  string       `json:"waitingOn"`
	Next       []KindOption `json:"next"`
	Flags      []Flag       `json:"flags"`
	Preauth    Readiness    `json:"preauth"`
	Claim      Readiness    `json:"claim"`
	Pricing    Pricing      `json:"pricing"`
	Drift      []string     `json:"drift"`
	Events     []EventView  `json:"events"`
	AsOf       time.Time    `json:"asOf"`
}

// View works a case out at the moment now.
func (b *Book) View(id string, now time.Time) (CaseView, error) {
	c, st, err := b.state(id)
	if err != nil {
		return CaseView{}, err
	}
	v := CaseView{ID: c.ID, State: st, StageLabel: StageLabel(st.Stage), WaitingOn: WaitingOn(st.Stage), AsOf: now,
		Next: []KindOption{}, Drift: []string{}, Events: []EventView{}}
	for _, k := range NextKinds(st.Stage) {
		v.Next = append(v.Next, KindOption{k, KindLabel(k)})
	}
	v.Pricing = b.price(st)
	var amount *int64
	if v.Pricing.Known {
		amount = &v.Pricing.TotalPaise
	}
	v.Flags = Flags(st, b.Params, b.Hospital, now, amount)
	sort.SliceStable(v.Flags, func(i, j int) bool { return v.Flags[i].Severity() > v.Flags[j].Severity() })
	v.Preauth = Judge(StagePreauth, st, b.Lists(), b.Hospital)
	v.Claim = Judge(StageClaim, st, b.Lists(), b.Hospital)
	for _, p := range st.Packages {
		if b.List == nil {
			continue
		}
		np, ok := b.List.Find(p.Code)
		switch {
		case !ok:
			v.Drift = append(v.Drift, fmt.Sprintf("%s is not in the list loaded now (%s, %s); this case is priced from %s, %s", p.Code, b.List.Name, b.List.Version, p.ListName, p.ListVersion))
		case np.RatePaise != p.RatePaise:
			v.Drift = append(v.Drift, fmt.Sprintf("%s: this case is priced at %s from %s; the list loaded now (%s) says %s. Choose the packages again to take the new rate", p.Code, FormatRupees(p.RatePaise), p.ListVersion, b.List.Version, FormatRupees(np.RatePaise)))
		}
	}
	for _, e := range c.Events {
		v.Events = append(v.Events, EventView{Event: e, Label: KindLabel(e.Kind), VoidedBy: st.Voided[e.Seq]})
	}
	return v, nil
}

// price works out a case's expected amount. A choice made while the pricing
// figures were unconfirmed stops being a draft once the operator has
// confirmed the same figures since.
func (b *Book) price(st State) Pricing {
	snap := st.Pricing
	if snap != nil && len(snap.Unconfirmed) > 0 {
		now := PricingFrom(b.Params)
		if len(now.Unconfirmed) == 0 && now.FirstBp == snap.FirstBp && now.SecondBp == snap.SecondBp &&
			now.RestBp == snap.RestBp && now.IncentiveSet == snap.IncentiveSet && now.IncentiveBp == snap.IncentiveBp {
			confirmed := *snap
			confirmed.Unconfirmed = nil
			snap = &confirmed
		}
	}
	return Price(st.Packages, snap)
}

// BoardRow is one case on the board.
type BoardRow struct {
	ID            string `json:"id"`
	Ref           string `json:"ref"`
	Name          string `json:"name"`
	Stage         string `json:"stage"`
	StageLabel    string `json:"stageLabel"`
	WaitingOn     string `json:"waitingOn"`
	Worst         *Flag  `json:"worst,omitempty"`
	Severity      int    `json:"severity"`
	Preauth       string `json:"preauth"`
	Claim         string `json:"claim"`
	ExpectedPaise *int64 `json:"expectedPaise,omitempty"`
	Draft         bool   `json:"draft"`
	ApprovedPaise *int64 `json:"approvedPaise,omitempty"`
	PaidPaise     *int64 `json:"paidPaise,omitempty"`
	Terminal      bool   `json:"terminal"`
	Error         string `json:"error,omitempty"`
}

// Counts summarise the board.
type Counts struct {
	Open          int `json:"open"`
	Breached      int `json:"breached"`
	OpenQueries   int `json:"openQueries"`
	ToUpload      int `json:"toUpload"`
	WithPayer     int `json:"withPayer"`
	AwaitingMoney int `json:"awaitingMoney"`
	Unreadable    int `json:"unreadable"`
}

// Board lists every case, most urgent first, and counts them.
func (b *Book) Board(now time.Time) ([]BoardRow, Counts) {
	rows := []BoardRow{}
	var n Counts
	for _, c := range b.Cases {
		v, err := b.View(c.ID, now)
		if err != nil {
			n.Unreadable++
			rows = append(rows, BoardRow{ID: c.ID, Severity: 4, Error: err.Error()})
			continue
		}
		st := v.State
		r := BoardRow{ID: c.ID, Ref: st.Patient.Ref, Name: st.Patient.Name, Stage: st.Stage, StageLabel: v.StageLabel,
			WaitingOn: v.WaitingOn, Preauth: v.Preauth.Verdict, Claim: v.Claim.Verdict, Draft: v.Pricing.Draft,
			ApprovedPaise: st.ClaimApprovedPaise, PaidPaise: st.PaidPaise, Terminal: st.Terminal()}
		if v.Pricing.Known {
			t := v.Pricing.TotalPaise
			r.ExpectedPaise = &t
		}
		if w, ok := Worst(v.Flags); ok {
			r.Worst, r.Severity = &w, w.Severity()
		}
		r.Terminal = r.Terminal && r.Severity == 0 // a short payment keeps a paid case among the open ones
		if !r.Terminal {
			n.Open++
			if r.Severity == 3 {
				n.Breached++
			}
			if _, ok := st.OpenQuery(); ok {
				n.OpenQueries++
			}
			switch st.Stage {
			case SDischarged:
				n.ToUpload++
			case SPreauthPending, SClaimPending:
				n.WithPayer++
			case SClaimApproved:
				n.AwaitingMoney++
			}
		}
		rows = append(rows, r)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Terminal != rows[j].Terminal {
			return !rows[i].Terminal
		}
		if rows[i].Severity != rows[j].Severity {
			return rows[i].Severity > rows[j].Severity
		}
		return rows[i].ID < rows[j].ID
	})
	return rows, n
}

// csvSafe stops a spreadsheet from reading a typed name as a formula.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func rupeesOrBlank(p *int64) string {
	if p == nil {
		return ""
	}
	return fmt.Sprintf("%d.%02d", *p/100, *p%100)
}

// WriteCSV writes the board. It carries no beneficiary ID.
func (b *Book) WriteCSV(w io.Writer, now time.Time) error {
	rows, _ := b.Board(now)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"case", "hospital_ref", "patient", "stage", "waiting_on", "most_urgent", "status", "preauth_checklist", "claim_checklist", "expected_rupees", "expected_is_draft", "approved_rupees", "paid_rupees", "as_of"})
	for _, r := range rows {
		urgent, status := "", ""
		if r.Worst != nil {
			urgent, status = r.Worst.Label, r.Worst.Status
		}
		if r.Error != "" {
			urgent, status = r.Error, "unreadable"
		}
		_ = cw.Write([]string{r.ID, csvSafe(r.Ref), csvSafe(r.Name), r.StageLabel, r.WaitingOn, urgent, status, r.Preauth, r.Claim,
			rupeesOrBlank(r.ExpectedPaise), fmt.Sprint(r.Draft), rupeesOrBlank(r.ApprovedPaise), rupeesOrBlank(r.PaidPaise), now.In(IST).Format("2006-01-02 15:04")})
	}
	cw.Flush()
	return cw.Error()
}
