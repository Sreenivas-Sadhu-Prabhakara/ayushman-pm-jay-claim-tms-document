package claims

import (
	"strings"
	"testing"
	"time"
)

// Made-up codes and rates, shaped like a list and nothing more.
const sampleCSV = "\ufeffCode,Name,Specialty,Type,Rate,Reserved_Public,Implant,Preauth_Docs,Claim_Docs\n" +
	"DEMO-S1,Made-up surgery one,Demo surgery,surgical,\"50,000\",no,yes,Pre-op X-ray;Surgeon's note,Post-op X-ray;Operation notes\n" +
	"DEMO-S2,Made-up surgery two,Demo surgery,Surgical,30000,,,,\n" +
	"DEMO-S3,Made-up surgery three,Demo surgery,surgical,\"10,000.00\",,,Pre-op X-ray,Operation notes\n" +
	"DEMO-M1,Made-up medical stay,Demo medicine,medical,\"1,500\",,,Admission notes,Treatment chart\n" +
	"DEMO-R1,Made-up reserved package,Demo surgery,surgical,20000,yes,,Referral note,Operation notes\n" +
	"DEMO-U1,Made-up untyped package,Demo,,8000,,,Notes,Notes\n" +
	",,,,,,,,\n"

func sampleList(t *testing.T) PackageList {
	t.Helper()
	l, err := ParseList(strings.NewReader(sampleCSV), "Demo SHA list (made up)", "2026-04-01")
	if err != nil {
		t.Fatalf("ParseList: %v", err)
	}
	return l
}

func TestParseListReadsTheLayout(t *testing.T) {
	l := sampleList(t)
	if len(l.Packages) != 6 {
		t.Fatalf("got %d packages", len(l.Packages))
	}
	p, ok := l.Find("demo s1")
	if !ok || p.RatePaise != 5000000 || !p.Implant || p.Type != TypeSurgical || len(p.PreauthDocs) != 2 || len(p.ClaimDocs) != 2 {
		t.Fatalf("DEMO-S1 read as %+v", p)
	}
	if p, _ := l.Find("DEMO-S2"); p.Type != TypeSurgical {
		t.Errorf("type is not read case-blind: %+v", p)
	}
	if p, _ := l.Find("demo_r1"); !p.ReservedPublic {
		t.Errorf("reserved_public not read")
	}
	if p, _ := l.Find("DEMO-M1"); p.RatePaise != 150000 {
		t.Errorf("1,500 read as %d paise", p.RatePaise)
	}
}

// One bad row refuses the whole list and names every bad row.
func TestParseListRefusesAWholeFileForOneBadRow(t *testing.T) {
	bad := "code,name,rate,type\n" +
		"A1,Fine,1000,surgical\n" +
		"A2,Comma as decimal,\"80,50\",surgical\n" +
		"a-1,Duplicate of A1,2000,\n" +
		"A3,,3000,\n" +
		"A4,Zero rate,0,\n" +
		"A5,Bad type,100,daycare\n"
	_, err := ParseList(strings.NewReader(bad), "x", "2026-01-01")
	if err == nil {
		t.Fatal("a list with bad rows was loaded")
	}
	for _, want := range []string{"row 3", "80,50", "row 4", "already on row 2", "row 5: no name", "row 6: the rate is zero", "row 7", "daycare"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %q:\n%v", want, err)
		}
	}
}

func TestParseListRefusesWhatItCannotPlace(t *testing.T) {
	cases := map[string][3]string{
		"no name":         {"code,name,rate\nA,B,1\n", "", "2026-01-01"},
		"no version":      {"code,name,rate\nA,B,1\n", "x", ""},
		"bad version":     {"code,name,rate\nA,B,1\n", "x", "2026-02-30"},
		"empty file":      {"", "x", "2026-01-01"},
		"header only":     {"code,name,rate\n", "x", "2026-01-01"},
		"missing rate":    {"code,name\nA,B\n", "x", "2026-01-01"},
		"unknown column":  {"code,name,rate,price\nA,B,1,2\n", "x", "2026-01-01"},
		"repeated column": {"code,name,rate,Rate\nA,B,1,2\n", "x", "2026-01-01"},
		"bad yes/no":      {"code,name,rate,implant\nA,B,1,maybe\n", "x", "2026-01-01"},
	}
	for name, c := range cases {
		if _, err := ParseList(strings.NewReader(c[0]), c[1], c[2]); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

func TestSearchAndLookAlikes(t *testing.T) {
	l := sampleList(t)
	got, total := l.Search("surgery made", 2)
	if total != 4 || len(got) != 2 {
		t.Errorf("search matched %d, returned %d", total, len(got))
	}
	if _, total := l.Search("", 50); total != 6 {
		t.Errorf("empty search matched %d", total)
	}
	if _, ok := l.Find("DEMO-S9"); ok {
		t.Error("found a code that is not there")
	}
	if like := l.LookAlikes("DEMO-S9"); len(like) == 0 {
		t.Error("no look-alikes offered for DEMO-S9")
	}
}

// Trap 24: loading a new list names every open case it would price differently.
func TestImpactsNameOpenCasesBeforeANewListIsSaved(t *testing.T) {
	b := New()
	now := ist(2026, 5, 1, 10, 0)
	b.LoadList(sampleList(t), now)
	c, _ := b.Open(Patient{Ref: "IP-1", Name: "A"}, now)
	if err := b.SetPackages(c.ID, []string{"DEMO-S1", "DEMO-M1"}, now); err != nil {
		t.Fatal(err)
	}
	next, err := ParseList(strings.NewReader("code,name,rate,type,implant,preauth_docs,claim_docs\nDEMO-S1,Made-up surgery one,55000,surgical,yes,Pre-op X-ray;Surgeon's note,Post-op X-ray;Operation notes\n"), "Demo v2", "2026-06-01")
	if err != nil {
		t.Fatal(err)
	}
	imp := Impacts(b.Cases, next)
	if len(imp) != 2 {
		t.Fatalf("impacts = %+v", imp)
	}
	byCode := map[string]Impact{}
	for _, i := range imp {
		byCode[i.Code] = i
	}
	if i := byCode["DEMO-S1"]; i.OldPaise != 5000000 || i.NewPaise != 5500000 || i.CaseID != c.ID {
		t.Errorf("rate change not named: %+v", i)
	}
	if i := byCode["DEMO-M1"]; !i.Missing {
		t.Errorf("dropped package not named: %+v", i)
	}

	// After loading, the case keeps its old rate and says the list now differs.
	b.LoadList(next, now.Add(time.Hour))
	v, err := b.View(c.ID, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if v.Pricing.Lines[0].RatePaise != 5000000 {
		t.Errorf("a new list re-priced the case: %+v", v.Pricing.Lines)
	}
	if len(v.Drift) != 2 {
		t.Errorf("drift = %v", v.Drift)
	}
}
