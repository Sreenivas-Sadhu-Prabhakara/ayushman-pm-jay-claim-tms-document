package claims

import (
	"fmt"
	"sort"
	"strings"
)

// Hospital types.
const (
	HospitalPublic  = "public"
	HospitalPrivate = "private"
)

// Hospital is the operator's own hospital.
type Hospital struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// DocLists are the general documents asked for on every case, at each stage,
// on top of what each package's own row in the list asks for.
type DocLists struct {
	Preauth []string `json:"preauth"`
	Claim   []string `json:"claim"`
}

// DefaultDocLists is this tool's starting list, taken from the items the
// catalog entry names. It is not NHA's list: edit it to match your SHA's.
func DefaultDocLists() DocLists {
	return DocLists{
		Preauth: []string{"Beneficiary identity: PM-JAY card and photo ID", "Diagnosis: clinical notes and the reports that support it"},
		Claim:   []string{"Discharge summary", "Outcome photographs"},
	}
}

// ImplantInvoice is added to the claim checklist for a package marked implant.
const ImplantInvoice = "Implant invoice"

// Stages of the checklist.
const (
	StagePreauth = "preauth"
	StageClaim   = "claim"
)

// DocReq is one item on a checklist.
type DocReq struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Source string `json:"source"`
}

// RequiredDocs builds a stage's checklist. A package's own items are keyed to
// its code, so changing the package leaves them unticked instead of carrying
// a tick for a different operation's papers.
func RequiredDocs(stage string, pkgs []PackageSnap, lists DocLists) []DocReq {
	var out []DocReq
	seen := map[string]bool{}
	add := func(scope, label, source string) {
		key := scope + ":" + Norm(label)
		if Norm(label) == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, DocReq{Key: key, Label: label, Source: source})
	}
	general := lists.Preauth
	if stage == StageClaim {
		general = lists.Claim
	}
	for _, d := range general {
		add("general", d, "your general list")
	}
	for _, p := range pkgs {
		docs := p.PreauthDocs
		if stage == StageClaim {
			docs = p.ClaimDocs
		}
		scope := Norm(p.Code)
		for _, d := range docs {
			add(scope, d, "package "+p.Code)
		}
		if stage == StageClaim && p.Implant {
			add(scope, ImplantInvoice, "package "+p.Code+" carries an implant")
		}
	}
	return out
}

// Verdicts, worst first.
const (
	VProblem    = "problem"
	VNoPackages = "no_packages"
	VMissing    = "missing"
	VCheck      = "check"
	VReady      = "ready"
)

// Readiness is a stage's checklist judged.
type Readiness struct {
	Stage    string    `json:"stage"`
	Verdict  string    `json:"verdict"`
	Summary  string    `json:"summary"`
	Items    []DocItem `json:"items"`
	Missing  []string  `json:"missing"`
	Problems []string  `json:"problems"`
	Warnings []string  `json:"warnings"`
	Leftover []DocMark `json:"leftover"`
}

// DocItem is a checklist item and what has been recorded against it.
type DocItem struct {
	DocReq
	Present bool   `json:"present"`
	Where   string `json:"where,omitempty"`
}

// Judge checks one stage of a case. "Ready" means every item on this tool's
// checklist is marked present; it never means TMS or the payer will accept it.
func Judge(stage string, st State, lists DocLists, h Hospital) Readiness {
	r := Readiness{Stage: stage, Items: []DocItem{}, Missing: []string{}, Problems: []string{}, Warnings: []string{}, Leftover: []DocMark{}}
	reqs := RequiredDocs(stage, st.Packages, lists)
	wanted := map[string]bool{}
	for _, q := range reqs {
		wanted[stage+"|"+q.Key] = true
		m, ok := st.Marks[stage+"|"+q.Key]
		item := DocItem{DocReq: q}
		if ok && m.Present {
			item.Present, item.Where = true, m.Where
		} else if strings.HasPrefix(q.Key, "general:") {
			r.Missing = append(r.Missing, q.Label)
		} else {
			r.Missing = append(r.Missing, q.Label+" ("+q.Source+")")
		}
		r.Items = append(r.Items, item)
	}
	for k, m := range st.Marks {
		if m.Stage == stage && m.Present && !wanted[k] {
			r.Leftover = append(r.Leftover, m)
		}
	}
	sort.Slice(r.Leftover, func(i, j int) bool { return r.Leftover[i].Label < r.Leftover[j].Label })
	if len(r.Leftover) > 0 {
		r.Warnings = append(r.Warnings, fmt.Sprintf("%d document(s) marked earlier are no longer on this checklist, because the packages or your general list changed; they are not counted", len(r.Leftover)))
	}

	general := lists.Preauth
	if stage == StageClaim {
		general = lists.Claim
	}
	if len(general) == 0 {
		r.Warnings = append(r.Warnings, "your general list for this stage is empty")
	}
	for _, p := range st.Packages {
		docs := p.PreauthDocs
		if stage == StageClaim {
			docs = p.ClaimDocs
		}
		if len(docs) == 0 {
			r.Warnings = append(r.Warnings, fmt.Sprintf("your loaded list gives package %s no documents of its own for this stage, so only the general items were checked: confirm the package's mandatory documents on TMS", p.Code))
		}
		if p.ReservedPublic {
			switch h.Type {
			case HospitalPrivate:
				r.Problems = append(r.Problems, fmt.Sprintf("package %s is marked reserved for public hospitals in %s (%s), and this hospital is set as private: expect rejection unless your SHA has opened it to private hospitals in writing", p.Code, p.ListName, p.ListVersion))
			case HospitalPublic:
			default:
				r.Problems = append(r.Problems, fmt.Sprintf("package %s is reserved for public hospitals, and this hospital's type is not set: set it under Settings", p.Code))
			}
		}
	}

	if hasType(st.Packages, TypeSurgical) && hasType(st.Packages, TypeMedical) {
		r.Problems = append(r.Problems, MedicalWithSurgical)
	}

	switch {
	case len(r.Problems) > 0:
		r.Verdict = VProblem
		r.Summary = "Problem: " + strings.Join(r.Problems, "; ")
	case len(st.Packages) == 0:
		r.Verdict = VNoPackages
		r.Summary = "No package chosen yet: the checklist cannot be built"
	case len(r.Missing) > 0:
		r.Verdict = VMissing
		r.Summary = fmt.Sprintf("Not ready: %d of %d documents not marked present", len(r.Missing), len(reqs))
	case len(r.Warnings) > 0:
		r.Verdict = VCheck
		r.Summary = "Every item on this checklist is marked present, but read the warnings: the checklist itself may be short"
	default:
		r.Verdict = VReady
		r.Summary = fmt.Sprintf("All %d documents on this checklist are marked present", len(reqs))
	}
	return r
}
