package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/ayushman-pm-jay-claim-tms-document/internal/claims"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTestServer(t *testing.T) (*Server, *Store, *clock) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "book.json"))
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{time.Date(2026, 3, 2, 9, 0, 0, 0, claims.IST)}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	return NewServer(store, ui, c.now), store, c
}

func call(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Host = "127.0.0.1:20695"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func ok[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

const listCSV = "code,name,type,rate,implant,preauth_docs,claim_docs\n" +
	"DEMO-S1,Made-up surgery one,surgical,\"50,000\",yes,Pre-op X-ray,Operation notes\n" +
	"DEMO-S2,Made-up surgery two,surgical,30000,,Pre-op X-ray,Operation notes\n"

func TestAWholeCaseOverHTTP(t *testing.T) {
	srv, store, c := newTestServer(t)
	// A dry run saves nothing.
	dry := ok[loadListResponse](t, call(t, srv, "POST", "/api/packages", loadListRequest{Name: "Demo list", Version: "2026-04-01", CSV: listCSV, Dry: true}))
	if dry.Saved || dry.Count != 2 {
		t.Fatalf("dry run: %+v", dry)
	}
	if st := ok[stateResponse](t, call(t, srv, "GET", "/api/state", nil)); st.List != nil {
		t.Fatal("a dry run loaded the list")
	}
	ok[loadListResponse](t, call(t, srv, "POST", "/api/packages", loadListRequest{Name: "Demo list", Version: "2026-04-01", CSV: listCSV}))

	v := ok[claims.CaseView](t, call(t, srv, "POST", "/api/cases", claims.Patient{Ref: "IP-77", Name: "Test Patient"}))
	id := v.ID
	v = ok[claims.CaseView](t, call(t, srv, "POST", "/api/case/packages", setPackagesRequest{ID: id, Codes: []string{"demo s1", "DEMO-S2"}}))
	if v.Pricing.TotalPaise != 6500000 || !v.Pricing.Draft {
		t.Fatalf("50,000 + 50%% of 30,000 = 65,000 as a draft; got %+v", v.Pricing)
	}
	for _, it := range v.Preauth.Items {
		v = ok[claims.CaseView](t, call(t, srv, "POST", "/api/case/doc", docRequest{ID: id, Stage: "preauth", Key: it.Key, Present: true, Where: "pre-auth folder"}))
	}
	if v.Preauth.Verdict != claims.VReady {
		t.Fatalf("pre-auth verdict %s", v.Preauth.Verdict)
	}
	step := func(kind, at, note, amount string) claims.CaseView {
		t.Helper()
		return ok[claims.CaseView](t, call(t, srv, "POST", "/api/case/event", eventRequest{ID: id, Kind: kind, At: at, Note: note, Amount: amount}))
	}
	c.t = time.Date(2026, 3, 2, 12, 0, 0, 0, claims.IST)
	step(claims.KPreauthSubmitted, "2026-03-02T11:00", "", "")
	c.t = time.Date(2026, 3, 3, 15, 0, 0, 0, claims.IST)
	v = ok[claims.CaseView](t, call(t, srv, "GET", "/api/case?id="+id, nil))
	if v.Flags[0].Key != claims.PPreauthTAT || v.Flags[0].Status != claims.FBreached {
		t.Fatalf("11:00 to 18:00 then 11:00 to 15:00 is 11 working hours, past 6: %+v", v.Flags)
	}
	step(claims.KPreauthApproved, "", "", "")
	if r := call(t, srv, "POST", "/api/case/event", eventRequest{ID: id, Kind: claims.KClaimApproved, Amount: "1,00,00"}); r.Code != http.StatusBadRequest || !strings.Contains(r.Body.String(), "1,00,00") {
		t.Errorf("a misplaced comma in an amount: %d %s", r.Code, r.Body.String())
	}
	if r := call(t, srv, "POST", "/api/case/event", eventRequest{ID: id, Kind: claims.KDischarged, At: "2026-03-09T10:00"}); r.Code != http.StatusBadRequest {
		t.Errorf("a discharge six days in the future: %d", r.Code)
	}
	step(claims.KDischarged, "2026-03-03T15:00", "", "") // same minute as the approval: replayed after it, by recording order

	board := ok[boardResponse](t, call(t, srv, "GET", "/api/board", nil))
	if len(board.Rows) != 1 || board.Rows[0].ID != id || board.Counts.ToUpload != 1 {
		t.Fatalf("board: %+v", board)
	}
	csv := call(t, srv, "GET", "/api/cases.csv", nil)
	if !strings.Contains(csv.Header().Get("Content-Disposition"), "pmjay-cases.csv") || !strings.Contains(csv.Body.String(), "IP-77") {
		t.Errorf("csv: %s", csv.Body.String())
	}

	// The case survives a restart.
	again, err := OpenStore(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	srv2 := NewServer(again, fstest.MapFS{}, c.now)
	if v := ok[claims.CaseView](t, call(t, srv2, "GET", "/api/case?id="+id, nil)); v.State.Stage != claims.SDischarged {
		t.Errorf("after restart: %s", v.State.Stage)
	}
}

func TestFiguresAreSetAndConfirmedThroughTheirOwnFormat(t *testing.T) {
	srv, _, _ := newTestServer(t)
	st := ok[stateResponse](t, call(t, srv, "PUT", "/api/param", paramRequest{Key: claims.PLateReductionPerDay, Action: "set", Value: "0.15"}))
	var got paramView
	for _, p := range st.Params {
		if p.Key == claims.PLateReductionPerDay {
			got = p
		}
	}
	if got.Value != 15 || got.Display != "0.15" || got.Confirmed {
		t.Fatalf("0.15%% stored as %+v", got)
	}
	if r := call(t, srv, "PUT", "/api/param", paramRequest{Key: claims.PLateReductionPerDay, Action: "confirm", Seen: "0.1"}); r.Code != http.StatusBadRequest {
		t.Error("confirmed a value that is not the current one")
	}
	st = ok[stateResponse](t, call(t, srv, "PUT", "/api/param", paramRequest{Key: claims.PLateReductionPerDay, Action: "confirm", Seen: got.Display}))
	if st.Unconfirmed != len(claims.ParamDefs())-1 {
		t.Errorf("unconfirmed = %d", st.Unconfirmed)
	}
	if r := call(t, srv, "PUT", "/api/param", paramRequest{Key: claims.PWorkStart, Action: "set", Value: "9"}); r.Code != http.StatusBadRequest {
		t.Error("a time without minutes was accepted")
	}
	if r := call(t, srv, "PUT", "/api/settings", settingsRequest{Hospital: &claims.Hospital{Type: "charitable"}}); r.Code != http.StatusBadRequest {
		t.Error("an unknown hospital type was accepted")
	}
}

func TestCrossSiteRequestsAreRefused(t *testing.T) {
	srv, _, _ := newTestServer(t)
	// A form on another site can only send text/plain or form encoding.
	req := httptest.NewRequest("POST", "/api/cases", strings.NewReader(`{"ref":"x","name":"y"}`))
	req.Header.Set("Content-Type", "text/plain")
	req.Host = "127.0.0.1:20695"
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain post: %d", rec.Code)
	}
	// A rebinding name pointed at the loopback address.
	req = httptest.NewRequest("GET", "/api/board", nil)
	req.Host = "attacker.example:20695"
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("foreign Host: %d", rec.Code)
	}
	for _, h := range []string{"127.0.0.1:20695", "localhost:20695", "[::1]:20695"} {
		req = httptest.NewRequest("GET", "/api/board", nil)
		req.Host = h
		rec = httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("Host %s: %d", h, rec.Code)
		}
	}
	if r := call(t, srv, "POST", "/api/cases", map[string]string{"ref": "x", "name": "y", "extra": "z"}); r.Code != http.StatusBadRequest {
		t.Errorf("unknown field accepted: %d", r.Code)
	}
}

// ---------- the data file ----------

func TestADamagedDataFileIsRefusedNotOpenedEmpty(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"empty": "", "cut off": `{"version":1,"cases":[{"id":"C-0001","ev`, "not ours": `{"hello":1}`,
		// Hand damage that used to open: a null case crashed every board request, and a repeated number hid a case.
		"null case":       `{"version":1,"cases":[null]}`,
		"repeated case":   `{"version":1,"cases":[{"id":"C-0001","events":[]},{"id":"C-0001","events":[]}]}`,
		"unnumbered case": `{"version":1,"cases":[{"events":[]}]}`} {
		path := filepath.Join(dir, strings.ReplaceAll(name, " ", "")+".json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s data file opened", name)
		}
		if raw, _ := os.ReadFile(path); string(raw) != content {
			t.Errorf("%s data file was changed", name)
		}
	}
}

func TestAFailedSaveChangesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := OpenStore(filepath.Join(dir, "book.json"))
	if err != nil {
		t.Fatal(err)
	}
	name := func() (n string) { s.Read(func(b *claims.Book) { n = b.Hospital.Name }); return }
	rename := func(to string, fail error) error {
		return s.Write(func(b *claims.Book) error { b.Hospital.Name = to; return fail })
	}
	if err := rename("Good", nil); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(filepath.Join(dir, "book.json")); info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v", info.Mode().Perm())
	}
	if err := rename("Rejected", errors.New("no")); err == nil || name() != "Good" {
		t.Fatalf("a rejected edit left %q", name())
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rename("Unsaved", nil); err == nil || name() != "Good" {
		t.Fatalf("a failed save left %q", name())
	}
}
