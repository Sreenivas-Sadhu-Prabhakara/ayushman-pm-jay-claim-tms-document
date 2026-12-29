package claims

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Every time limit and percentage this tool uses is defined in this file and
// nowhere else. Each one names where it came from. None of them is applied as
// settled: the operator confirms each figure against their own State Health
// Agency's current rules, and until they do, every result that depends on it
// is stamped DRAFT and marked unconfirmed in the interface.
//
// The sourced defaults come from the Comptroller and Auditor General's
// performance audit of PM-JAY (Report No. 11 of 2023, Chapter V), which quotes
// the scheme's Claims Adjudication Manual. That is a 2023 description of the
// manual, not the manual itself; States contract their own turnaround times
// with their insurer or TPA, and the manual has been revised since.

// CAGReport is the source of the defaults below.
const CAGReport = "https://cag.gov.in/uploads/download_audit_report/2023/09_Chapter-V-064d22bab412c53.02505839.pdf"

// Units a figure can be in.
const (
	UnitWorkingHours = "working hours"
	UnitHours        = "hours"
	UnitDays         = "days"
	UnitBp           = "basis points"
	UnitClock        = "minutes after midnight"
)

// Parameter keys.
const (
	PPreauthTAT          = "preauth_tat"
	PWorkStart           = "work_start"
	PWorkEnd             = "work_end"
	PPreauthQueryReply   = "preauth_query_reply"
	PClaimDueDays        = "claim_due_days"
	PClaimLimitPrivate   = "claim_limit_private"
	PClaimLimitPublic    = "claim_limit_public"
	PLateReductionPerDay = "late_reduction_per_day"
	PClaimQueryReply     = "claim_query_reply"
	PClaimTATIntra       = "claim_tat_intra"
	PClaimTATPortability = "claim_tat_portability"
	PSurgeryFirst        = "surgery_first"
	PSurgerySecond       = "surgery_second"
	PSurgeryRest         = "surgery_rest"
	PIncentive           = "incentive"
)

// ParamDef is one figure: what it means, its shipped default (nil when no
// source gave one), and where that default came from.
type ParamDef struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Unit    string `json:"unit"`
	Default *int64 `json:"default"`
	Source  string `json:"source"`
	Basis   string `json:"basis"`
	Group   string `json:"group"`
	Max     int64  `json:"max"`
}

func v(n int64) *int64 { return &n }

var paramDefs = []ParamDef{
	{PPreauthTAT, "Pre-auth decision by the payer, counted in working hours while the case is with them", UnitWorkingHours, v(6), CAGReport,
		"CAG Report No. 11 of 2023, para 5.1.3: the Claim Adjudication and Payment Manual stipulates a turnaround time of six hours for pre-authorisation approval.", "sla", 240},
	{PWorkStart, "Working day starts", UnitClock, v(11 * 60), CAGReport,
		"CAG Report No. 11 of 2023, para 5.1.3, NHA's reply: working hours are defined as 11:00 AM to 06:00 PM. This tool counts every calendar day; it holds no holiday list.", "sla", 24 * 60},
	{PWorkEnd, "Working day ends", UnitClock, v(18 * 60), CAGReport,
		"CAG Report No. 11 of 2023, para 5.1.3 (as above).", "sla", 24 * 60},
	{PPreauthQueryReply, "Hospital's reply to a pre-auth query", UnitHours, v(6), CAGReport,
		"CAG Report No. 11 of 2023, para 5.1.3: where a query is raised with the hospital, another six hours is allotted for the hospital's response. The report does not say working hours, so this tool counts clock hours, which flags sooner.", "sla", 240},
	{PClaimDueDays, "Claim documents uploaded within this many days of discharge", UnitDays, v(7), CAGReport,
		"CAG Report No. 11 of 2023, para 5.5: claim documents to be uploaded not later than seven days post discharge.", "sla", 365},
	{PClaimLimitPrivate, "Private hospital: last day a late claim can still be admitted (days after discharge, with SHA CEO approval)", UnitDays, v(45), CAGReport,
		"CAG Report No. 11 of 2023, para 5.5: from October 2020, CEO SHA approval for upload between 21 and 45 days after discharge; after 45 days not admitted.", "sla", 3650},
	{PClaimLimitPublic, "Public hospital: claims uploaded later than this many days after discharge are not admissible", UnitDays, v(60), CAGReport,
		"CAG Report No. 11 of 2023, para 5.5: for public hospitals, claim documents uploaded after 60 days of discharge are not admissible.", "sla", 3650},
	{PLateReductionPerDay, "Reduction in the claim for each day of delay beyond the upload limit", UnitBp, v(10), CAGReport,
		"CAG Report No. 11 of 2023, para 5.5: reduction in claim payable amount by 0.1 per cent per day for each day of delay beyond seven days from discharge.", "sla", 10000},
	{PClaimQueryReply, "Hospital's reply to a claim query", UnitDays, nil, "",
		"No source found by this tool. Set your SHA's figure; until you do, an open claim query is shown with its age but cannot be judged late.", "sla", 365},
	{PClaimTATIntra, "Claim decision by the payer, own-State beneficiary (days the claim is with the payer)", UnitDays, v(15), CAGReport,
		"CAG Report No. 11 of 2023, para 5.1.2: action within 15 days of claim submission for claims within the State.", "sla", 365},
	{PClaimTATPortability, "Claim decision by the payer, portability case (days the claim is with the payer)", UnitDays, v(30), CAGReport,
		"CAG Report No. 11 of 2023, para 5.1.2: 30 days for claims from outside the State (portability cases).", "sla", 365},
	{PSurgeryFirst, "Multiple surgery in one OT session: highest-rate package paid at", UnitBp, v(10000), CAGReport,
		"CAG Report No. 11 of 2023, Chapter V, footnote 24: the procedure with the highest rate is reimbursed at 100 per cent.", "price", 10000},
	{PSurgerySecond, "Multiple surgery: second package paid at", UnitBp, v(5000), CAGReport,
		"CAG Report No. 11 of 2023, footnote 24: second at 50 per cent.", "price", 10000},
	{PSurgeryRest, "Multiple surgery: third and later packages paid at", UnitBp, v(2500), CAGReport,
		"CAG Report No. 11 of 2023, footnote 24: subsequent procedures at 25 per cent of package rate.", "price", 10000},
	{PIncentive, "Incentive on the package amount your SHA pays this hospital (e.g. for accreditation)", UnitBp, nil, "",
		"No source found by this tool, and it depends on the hospital. Check current rules and set your own; until set, the expected amount excludes any incentive.", "price", 10000},
}

// ParamDefs lists every figure in display order.
func ParamDefs() []ParamDef { return append([]ParamDef(nil), paramDefs...) }

// DefOf finds a figure's definition.
func DefOf(key string) (ParamDef, bool) {
	for _, d := range paramDefs {
		if d.Key == key {
			return d, true
		}
	}
	return ParamDef{}, false
}

// ParamValue is what the operator has done with one figure. Value nil with
// Cleared false means "use the shipped default"; Cleared means "no figure".
type ParamValue struct {
	Value       *int64    `json:"value,omitempty"`
	Cleared     bool      `json:"cleared,omitempty"`
	Confirmed   bool      `json:"confirmed,omitempty"`
	ConfirmedAt time.Time `json:"confirmedAt,omitempty"`
}

// Params holds the operator's figures by key.
type Params map[string]ParamValue

// Effective is one figure as the tool will apply it.
type Effective struct {
	ParamDef
	Value       int64     `json:"value"`
	Set         bool      `json:"set"`
	Custom      bool      `json:"custom"`
	Confirmed   bool      `json:"confirmed"`
	ConfirmedAt time.Time `json:"confirmedAt"`
}

// Get resolves a figure. An unknown key is a programming error and panics.
func (p Params) Get(key string) Effective {
	d, ok := DefOf(key)
	if !ok {
		panic("claims: unknown parameter " + key)
	}
	e := Effective{ParamDef: d}
	pv := p[key]
	switch {
	case pv.Cleared:
	case pv.Value != nil:
		e.Value, e.Set, e.Custom = *pv.Value, true, true
	case d.Default != nil:
		e.Value, e.Set = *d.Default, true
	}
	e.Confirmed = e.Set && pv.Confirmed
	if e.Confirmed {
		e.ConfirmedAt = pv.ConfirmedAt
	}
	return e
}

// All resolves every figure in display order.
func (p Params) All() []Effective {
	out := make([]Effective, 0, len(paramDefs))
	for _, d := range paramDefs {
		out = append(out, p.Get(d.Key))
	}
	return out
}

// SetValue changes a figure. nil clears it to "no figure". Any change drops
// the confirmation: a figure is confirmed as a value, not as a key.
func (p Params) SetValue(key string, value *int64) error {
	d, ok := DefOf(key)
	if !ok {
		return fmt.Errorf("there is no figure called %q", key)
	}
	if value != nil && (*value < 0 || *value > d.Max) {
		return fmt.Errorf("%s: %d %s is outside 0 to %d", d.Label, *value, d.Unit, d.Max)
	}
	pv := ParamValue{}
	if value == nil {
		pv.Cleared = true
	} else {
		n := *value
		pv.Value = &n
	}
	p[key] = pv
	if err := p.checkWindow(); err != nil {
		return err
	}
	return nil
}

// Reset returns a figure to the shipped default, unconfirmed.
func (p Params) Reset(key string) error {
	if _, ok := DefOf(key); !ok {
		return fmt.Errorf("there is no figure called %q", key)
	}
	delete(p, key)
	return p.checkWindow()
}

// Confirm marks a figure as checked against the operator's current rules.
// seen is the value the operator was looking at: if the figure changed in
// between, the confirmation is refused rather than applied to a value they
// did not see.
func (p Params) Confirm(key string, seen int64, at time.Time) error {
	d, ok := DefOf(key)
	if !ok {
		return fmt.Errorf("there is no figure called %q", key)
	}
	e := p.Get(key)
	if !e.Set {
		return fmt.Errorf("%s has no figure to confirm: set one first", d.Label)
	}
	if e.Value != seen {
		return fmt.Errorf("%s is now %d, not the %d you confirmed: look again", d.Label, e.Value, seen)
	}
	pv := p[key]
	if pv.Value == nil {
		pv.Value = v(e.Value)
	}
	pv.Confirmed, pv.ConfirmedAt = true, at
	p[key] = pv
	return nil
}

func (p Params) checkWindow() error {
	s, e := p.Get(PWorkStart), p.Get(PWorkEnd)
	if s.Set && e.Set && s.Value >= e.Value {
		return fmt.Errorf("the working day must start before it ends")
	}
	return nil
}

// Unconfirmed lists the labels of the given figures that are not confirmed.
func (p Params) Unconfirmed(keys ...string) []string {
	var out []string
	for _, k := range keys {
		if e := p.Get(k); !e.Confirmed {
			out = append(out, e.Label)
		}
	}
	return out
}

// FormatParam writes a figure the way the settings form shows and reads it:
// a percentage for basis points, HH:MM for a time of day, a whole number
// otherwise. ParseParam reads every value it writes.
func FormatParam(unit string, value int64) string {
	switch unit {
	case UnitBp:
		return strings.TrimSuffix(FormatBp(value), "%")
	case UnitClock:
		return fmt.Sprintf("%02d:%02d", value/60, value%60)
	}
	return strconv.FormatInt(value, 10)
}

var (
	percentInput = regexp.MustCompile(`^(\d{1,3})(?:\.(\d{1,2}))?$`)
	clockInput   = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)
	wholeInput   = regexp.MustCompile(`^\d{1,5}$`)
)

// ParseParam reads a figure typed in the settings form.
func ParseParam(unit, raw string) (int64, error) {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	switch unit {
	case UnitBp:
		m := percentInput.FindStringSubmatch(s)
		if m == nil {
			return 0, fmt.Errorf("%q is not a percentage like 50 or 0.1 (at most two decimals, a dot not a comma)", raw)
		}
		whole, _ := strconv.ParseInt(m[1], 10, 64)
		frac := m[2] + strings.Repeat("0", 2-len(m[2]))
		f, _ := strconv.ParseInt(frac, 10, 64)
		return whole*100 + f, nil
	case UnitClock:
		m := clockInput.FindStringSubmatch(s)
		if m == nil {
			return 0, fmt.Errorf("%q is not a time like 11:00", raw)
		}
		h, _ := strconv.ParseInt(m[1], 10, 64)
		mm, _ := strconv.ParseInt(m[2], 10, 64)
		if h > 24 || mm > 59 || (h == 24 && mm > 0) {
			return 0, fmt.Errorf("%q is not a time of day", raw)
		}
		return h*60 + mm, nil
	}
	if !wholeInput.MatchString(s) {
		return 0, fmt.Errorf("%q is not a whole number of %s", raw, unit)
	}
	return strconv.ParseInt(s, 10, 64)
}
