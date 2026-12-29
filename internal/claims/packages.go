package claims

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// The package list is the operator's own: their State Health Agency's HBP
// 2022 list as it applies to them, with the State's rates. This tool ships no
// codes and no rates. A national rate is not necessarily what a State pays,
// and States add packages of their own.
//
// The CSV layout read here is THIS TOOL'S OWN import layout, not a format
// published by NHA or any SHA. ListColumns is the one place it is defined.

// Package types. Blank means the list does not say.
const (
	TypeSurgical = "surgical"
	TypeMedical  = "medical"
)

// Package is one row of the operator's list.
type Package struct {
	Code           string   `json:"code"`
	Name           string   `json:"name"`
	Specialty      string   `json:"specialty,omitempty"`
	Type           string   `json:"type,omitempty"`
	RatePaise      int64    `json:"ratePaise"`
	ReservedPublic bool     `json:"reservedPublic,omitempty"`
	Implant        bool     `json:"implant,omitempty"`
	PreauthDocs    []string `json:"preauthDocs,omitempty"`
	ClaimDocs      []string `json:"claimDocs,omitempty"`
}

// PackageList is the loaded list with the version it was loaded as.
type PackageList struct {
	Name     string    `json:"name"`
	Version  string    `json:"version"`
	LoadedAt time.Time `json:"loadedAt"`
	Packages []Package `json:"packages"`
}

// Column describes one column of the import layout.
type Column struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
	Meaning  string `json:"meaning"`
}

// ListColumns is the import layout, in order.
var ListColumns = []Column{
	{"code", true, "the package or procedure code exactly as your State's list prints it"},
	{"name", true, "the package name"},
	{"rate", true, "the rate your State pays, in rupees (1,25,000 or 125000.00)"},
	{"specialty", false, "the specialty the package sits under"},
	{"type", false, "surgical or medical; needed to apply the multiple-surgery rule"},
	{"reserved_public", false, "yes if the package is reserved for public hospitals"},
	{"implant", false, "yes if the package carries an implant (adds the implant invoice to the claim checklist)"},
	{"preauth_docs", false, "documents this package needs at pre-auth, separated by ;"},
	{"claim_docs", false, "documents this package needs at claim, separated by ;"},
}

// Norm reduces a code, a name or a document label to letters and digits in
// lower case, so "SG 039A", "sg039a" and "SG-039-A" are one thing.
func Norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var dateOnly = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// ParseList reads the import layout. Any bad row refuses the whole file, with
// every problem named by its row, so a half-read list is never loaded.
func ParseList(r io.Reader, name, version string) (PackageList, error) {
	name, version = strings.TrimSpace(name), strings.TrimSpace(version)
	if name == "" {
		return PackageList{}, errors.New("name the list: whose list it is and for which State, e.g. \"State SHA HBP 2022 list\"")
	}
	if !dateOnly.MatchString(version) {
		return PackageList{}, errors.New("give the date the list takes effect from, as YYYY-MM-DD: a rate is only right for a version")
	}
	if _, err := time.Parse("2006-01-02", version); err != nil {
		return PackageList{}, fmt.Errorf("%s is not a real date", version)
	}
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	rows, err := cr.ReadAll()
	if err != nil {
		return PackageList{}, fmt.Errorf("the file could not be read as CSV: %w", err)
	}
	if len(rows) == 0 {
		return PackageList{}, errors.New("the file is empty")
	}
	index := map[string]int{}
	for i, h := range rows[0] {
		h = strings.TrimPrefix(h, "\ufeff")
		key := Norm(h)
		found := false
		for _, c := range ListColumns {
			if Norm(c.Name) == key {
				if _, dup := index[c.Name]; dup {
					return PackageList{}, fmt.Errorf("the column %q appears twice", c.Name)
				}
				index[c.Name] = i
				found = true
			}
		}
		if !found && strings.TrimSpace(h) != "" {
			return PackageList{}, fmt.Errorf("the column %q is not one this tool reads; the columns are: %s", h, columnNames())
		}
	}
	for _, c := range ListColumns {
		if _, ok := index[c.Name]; c.Required && !ok {
			return PackageList{}, fmt.Errorf("the first row must name the columns, and %q is missing; the columns are: %s", c.Name, columnNames())
		}
	}
	cell := func(row []string, col string) string {
		i, ok := index[col]
		if !ok || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}

	var problems []string
	seen := map[string]int{}
	list := PackageList{Name: name, Version: version}
	for n, row := range rows[1:] {
		line := n + 2
		if strings.TrimSpace(strings.Join(row, "")) == "" {
			continue
		}
		p := Package{
			Code:      cell(row, "code"),
			Name:      cell(row, "name"),
			Specialty: cell(row, "specialty"),
		}
		bad := func(format string, a ...any) {
			problems = append(problems, fmt.Sprintf("row %d: ", line)+fmt.Sprintf(format, a...))
		}
		if Norm(p.Code) == "" {
			bad("no code")
		} else if first, dup := seen[Norm(p.Code)]; dup {
			bad("code %s is already on row %d (codes are compared without case, spaces or punctuation)", p.Code, first)
		} else {
			seen[Norm(p.Code)] = line
		}
		if p.Name == "" {
			bad("no name")
		}
		if rate, err := ParseRupees(cell(row, "rate")); err != nil {
			bad("rate: %v", err)
		} else if rate == 0 {
			bad("the rate is zero")
		} else {
			p.RatePaise = rate
		}
		switch t := strings.ToLower(cell(row, "type")); t {
		case "", TypeSurgical, TypeMedical:
			p.Type = t
		default:
			bad("type %q is not surgical, medical or blank", t)
		}
		var err error
		if p.ReservedPublic, err = yesNo(cell(row, "reserved_public")); err != nil {
			bad("reserved_public: %v", err)
		}
		if p.Implant, err = yesNo(cell(row, "implant")); err != nil {
			bad("implant: %v", err)
		}
		p.PreauthDocs = splitDocs(cell(row, "preauth_docs"))
		p.ClaimDocs = splitDocs(cell(row, "claim_docs"))
		list.Packages = append(list.Packages, p)
		if len(problems) >= 25 {
			problems = append(problems, "… and more; nothing was loaded")
			break
		}
	}
	if len(problems) > 0 {
		return PackageList{}, fmt.Errorf("the list was not loaded:\n%s", strings.Join(problems, "\n"))
	}
	if len(list.Packages) == 0 {
		return PackageList{}, errors.New("the file has a header row but no packages")
	}
	sort.SliceStable(list.Packages, func(i, j int) bool { return Norm(list.Packages[i].Code) < Norm(list.Packages[j].Code) })
	return list, nil
}

func columnNames() string {
	names := make([]string, len(ListColumns))
	for i, c := range ListColumns {
		names[i] = c.Name
	}
	return strings.Join(names, ", ")
}

func yesNo(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "", "no", "n", "false", "0":
		return false, nil
	case "yes", "y", "true", "1":
		return true, nil
	}
	return false, fmt.Errorf("%q is not yes or no", s)
}

func splitDocs(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range strings.Split(s, ";") {
		d = strings.TrimSpace(d)
		if Norm(d) == "" || seen[Norm(d)] {
			continue
		}
		seen[Norm(d)] = true
		out = append(out, d)
	}
	return out
}

// Find looks a code up after normalising it.
func (l PackageList) Find(code string) (Package, bool) {
	key := Norm(code)
	for _, p := range l.Packages {
		if Norm(p.Code) == key {
			return p, true
		}
	}
	return Package{}, false
}

// Search matches every word of the query against code, name and specialty.
// It returns at most limit packages and the total that matched.
func (l PackageList) Search(query string, limit int) ([]Package, int) {
	var words []string
	for _, w := range strings.Fields(query) {
		if n := Norm(w); n != "" {
			words = append(words, n)
		}
	}
	var out []Package
	total := 0
	for _, p := range l.Packages {
		hay := Norm(p.Code) + " " + Norm(p.Name) + " " + Norm(p.Specialty)
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if ok {
			total++
			if len(out) < limit {
				out = append(out, p)
			}
		}
	}
	return out, total
}

// LookAlikes returns codes in the list that share the first letters of a
// code that was not found, to show beside the "not in your list" message.
func (l PackageList) LookAlikes(code string) []string {
	key := Norm(code)
	if len(key) > 4 {
		key = key[:4]
	}
	var out []string
	for _, p := range l.Packages {
		if key != "" && strings.HasPrefix(Norm(p.Code), key) {
			out = append(out, p.Code)
			if len(out) == 5 {
				break
			}
		}
	}
	return out
}

// Impact is one open case whose priced package differs in a new list.
type Impact struct {
	CaseID   string `json:"caseId"`
	Ref      string `json:"ref"`
	Code     string `json:"code"`
	OldPaise int64  `json:"oldPaise"`
	NewPaise int64  `json:"newPaise"`
	Missing  bool   `json:"missing"`
	Changed  string `json:"changed"`
}

// Impacts names every open case priced against a package that the new list
// prices differently, drops, or describes differently. Those cases keep the
// rate they were priced at until the operator sets their packages again; this
// list is shown before the new list is saved so that nothing changes silently.
func Impacts(cases []*Case, next PackageList) []Impact {
	var out []Impact
	for _, c := range cases {
		st, err := c.Replay()
		if err != nil || st.Terminal() {
			continue
		}
		for _, snap := range st.Packages {
			np, ok := next.Find(snap.Code)
			imp := Impact{CaseID: c.ID, Ref: st.Patient.Ref, Code: snap.Code, OldPaise: snap.RatePaise}
			switch {
			case !ok:
				imp.Missing, imp.Changed = true, "not in the new list"
			case np.RatePaise != snap.RatePaise:
				imp.NewPaise, imp.Changed = np.RatePaise, "rate changes"
			case np.ReservedPublic != snap.ReservedPublic || np.Implant != snap.Implant || np.Type != snap.Type ||
				strings.Join(np.PreauthDocs, ";") != strings.Join(snap.PreauthDocs, ";") || strings.Join(np.ClaimDocs, ";") != strings.Join(snap.ClaimDocs, ";"):
				imp.NewPaise, imp.Changed = np.RatePaise, "type, reservation, implant or documents change"
			default:
				continue
			}
			out = append(out, imp)
		}
	}
	return out
}
