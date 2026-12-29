package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/ayushman-pm-jay-claim-tms-document/internal/claims"
)

// maxBodyBytes caps every request body; a State's package list of a few
// thousand rows fits well inside it.
const maxBodyBytes = 8 << 20

// Server wires the local interface and the JSON API over one Store. The
// interface is served from the binary and talks to /api on the same origin.
type Server struct {
	store *Store
	ui    fs.FS
	now   func() time.Time
	mux   *http.ServeMux
}

// NewServer builds the router. now is the clock every "today" and every SLA
// is read from, taken fresh on each request.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, ui: ui, now: now, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	// A web page elsewhere can point a name of its own at 127.0.0.1 and read
	// the patient list through it. Only an IP address or localhost is answered.
	host := r.Host
	if h, _, err := net.SplitHostPort(r.Host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host != "localhost" && net.ParseIP(host) == nil {
		writeError(w, http.StatusForbidden, errors.New("open the tool by its address, such as http://127.0.0.1:8080"))
		return
	}
	// Every change is JSON, so a form on another site cannot post one here.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, errors.New("changes are sent as JSON"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/cases.csv", s.handleCSV)
	s.mux.HandleFunc("GET /api/case", s.handleCase)
	s.mux.HandleFunc("GET /api/packages", s.handlePackages)

	s.mux.HandleFunc("POST /api/packages", s.handleLoadList)
	s.mux.HandleFunc("POST /api/cases", s.handleOpen)
	s.mux.HandleFunc("POST /api/case/packages", s.handleSetPackages)
	s.mux.HandleFunc("POST /api/case/doc", s.handleDoc)
	s.mux.HandleFunc("POST /api/case/event", s.handleEvent)
	s.mux.HandleFunc("POST /api/case/void", s.handleVoid)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	s.mux.HandleFunc("PUT /api/param", s.handleParam)
}

// ---------- reads ----------

type paramView struct {
	claims.Effective
	Display string `json:"display"`
}

type listMeta struct {
	Name     string    `json:"name"`
	Version  string    `json:"version"`
	LoadedAt time.Time `json:"loadedAt"`
	Count    int       `json:"count"`
}

type stateResponse struct {
	Now         time.Time         `json:"now"`
	DataFile    string            `json:"dataFile"`
	Hospital    claims.Hospital   `json:"hospital"`
	Params      []paramView       `json:"params"`
	Unconfirmed int               `json:"unconfirmed"`
	DocLists    claims.DocLists   `json:"docLists"`
	List        *listMeta         `json:"list"`
	Columns     []claims.Column   `json:"columns"`
	Cases       []caseOption      `json:"cases"`
	Kinds       map[string]string `json:"kinds"`
}

type caseOption struct {
	ID   string `json:"id"`
	Ref  string `json:"ref"`
	Name string `json:"name"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{Now: s.now(), DataFile: s.store.Path(), Columns: claims.ListColumns, Cases: []caseOption{}, Kinds: map[string]string{}}
	s.store.Read(func(b *claims.Book) {
		out.Hospital, out.DocLists = b.Hospital, b.Lists()
		for _, e := range b.Params.All() {
			pv := paramView{Effective: e}
			if e.Set {
				pv.Display = claims.FormatParam(e.Unit, e.Value)
			}
			if !e.Confirmed {
				out.Unconfirmed++
			}
			out.Params = append(out.Params, pv)
		}
		if b.List != nil {
			out.List = &listMeta{b.List.Name, b.List.Version, b.List.LoadedAt, len(b.List.Packages)}
		}
		for _, c := range b.Cases {
			opt := caseOption{ID: c.ID}
			if st, err := c.Replay(); err == nil {
				opt.Ref, opt.Name = st.Patient.Ref, st.Patient.Name
			}
			out.Cases = append(out.Cases, opt)
		}
	})
	for _, k := range []string{claims.KCreated, claims.KPackages, claims.KDoc, claims.KVoid} {
		out.Kinds[k] = claims.KindLabel(k)
	}
	writeJSON(w, http.StatusOK, out)
}

type boardResponse struct {
	AsOf   time.Time         `json:"asOf"`
	Rows   []claims.BoardRow `json:"rows"`
	Counts claims.Counts     `json:"counts"`
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	out := boardResponse{AsOf: s.now()}
	s.store.Read(func(b *claims.Book) { out.Rows, out.Counts = b.Board(out.AsOf) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="pmjay-cases.csv"`)
	s.store.Read(func(b *claims.Book) { _ = b.WriteCSV(w, s.now()) })
}

func (s *Server) handleCase(w http.ResponseWriter, r *http.Request) {
	var v claims.CaseView
	var err error
	s.store.Read(func(b *claims.Book) { v, err = b.View(r.URL.Query().Get("id"), s.now()) })
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

type packagesResponse struct {
	List     *listMeta        `json:"list"`
	Packages []claims.Package `json:"packages"`
	Total    int              `json:"total"`
}

func (s *Server) handlePackages(w http.ResponseWriter, r *http.Request) {
	out := packagesResponse{Packages: []claims.Package{}}
	s.store.Read(func(b *claims.Book) {
		if b.List == nil {
			return
		}
		out.List = &listMeta{b.List.Name, b.List.Version, b.List.LoadedAt, len(b.List.Packages)}
		out.Packages, out.Total = b.List.Search(r.URL.Query().Get("q"), 50)
		if out.Packages == nil {
			out.Packages = []claims.Package{}
		}
	})
	writeJSON(w, http.StatusOK, out)
}

// ---------- writes ----------

type loadListRequest struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	CSV     string `json:"csv"`
	Dry     bool   `json:"dry"`
}

type loadListResponse struct {
	Saved   bool            `json:"saved"`
	Count   int             `json:"count"`
	Impacts []claims.Impact `json:"impacts"`
	Name    string          `json:"name"`
	Version string          `json:"version"`
}

// handleLoadList reads a package list. With dry set it only says what the
// list would change — which open cases are priced differently — and saves
// nothing; the interface shows that before the operator loads it.
func (s *Server) handleLoadList(w http.ResponseWriter, r *http.Request) {
	var in loadListRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	list, err := claims.ParseList(strings.NewReader(in.CSV), in.Name, in.Version)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := loadListResponse{Count: len(list.Packages), Name: list.Name, Version: list.Version}
	if in.Dry {
		s.store.Read(func(b *claims.Book) { out.Impacts = claims.Impacts(b.Cases, list) })
	} else if err := s.store.Write(func(b *claims.Book) error { out.Impacts = b.LoadList(list, s.now()); return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	} else {
		out.Saved = true
	}
	if out.Impacts == nil {
		out.Impacts = []claims.Impact{}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleOpen(w http.ResponseWriter, r *http.Request) {
	var in claims.Patient
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var id string
	if err := s.store.Write(func(b *claims.Book) error {
		c, err := b.Open(in, s.now())
		if err == nil {
			id = c.ID
		}
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.viewAfter(w, id)
}

type setPackagesRequest struct {
	ID    string   `json:"id"`
	Codes []string `json:"codes"`
}

func (s *Server) handleSetPackages(w http.ResponseWriter, r *http.Request) {
	var in setPackagesRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.change(w, in.ID, func(b *claims.Book, now time.Time) error { return b.SetPackages(in.ID, in.Codes, now) })
}

type docRequest struct {
	ID      string `json:"id"`
	Stage   string `json:"stage"`
	Key     string `json:"key"`
	Present bool   `json:"present"`
	Where   string `json:"where"`
}

func (s *Server) handleDoc(w http.ResponseWriter, r *http.Request) {
	var in docRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.change(w, in.ID, func(b *claims.Book, now time.Time) error {
		return b.MarkDoc(in.ID, in.Stage, in.Key, in.Present, in.Where, now)
	})
}

type eventRequest struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	At     string `json:"at"`
	Note   string `json:"note"`
	Amount string `json:"amount"`
	Ref    string `json:"ref"`
}

func (s *Server) handleEvent(w http.ResponseWriter, r *http.Request) {
	var in eventRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	e := claims.Event{Kind: in.Kind, Note: in.Note, Ref: strings.TrimSpace(in.Ref)}
	if strings.TrimSpace(in.At) != "" {
		at, err := time.ParseInLocation("2006-01-02T15:04", strings.TrimSpace(in.At), claims.IST)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a date and time (IST)", in.At))
			return
		}
		e.At = at
	}
	if strings.TrimSpace(in.Amount) != "" {
		p, err := claims.ParseRupees(in.Amount)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("amount: %w", err))
			return
		}
		e.AmountPaise = &p
	}
	s.change(w, in.ID, func(b *claims.Book, now time.Time) error { return b.Record(in.ID, e, now) })
}

type voidRequest struct {
	ID     string `json:"id"`
	Target int    `json:"target"`
	Reason string `json:"reason"`
}

func (s *Server) handleVoid(w http.ResponseWriter, r *http.Request) {
	var in voidRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.change(w, in.ID, func(b *claims.Book, now time.Time) error { return b.Void(in.ID, in.Target, in.Reason, now) })
}

type settingsRequest struct {
	Hospital *claims.Hospital `json:"hospital"`
	DocLists *claims.DocLists `json:"docLists"`
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *claims.Book) error {
		if in.Hospital != nil {
			switch in.Hospital.Type {
			case "", claims.HospitalPublic, claims.HospitalPrivate:
			default:
				return fmt.Errorf("hospital type %q is not public or private", in.Hospital.Type)
			}
			b.Hospital = claims.Hospital{Name: strings.TrimSpace(in.Hospital.Name), Type: in.Hospital.Type}
		}
		if in.DocLists != nil {
			b.SetLists(*in.DocLists)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

type paramRequest struct {
	Key    string `json:"key"`
	Action string `json:"action"`
	Value  string `json:"value"`
	Seen   string `json:"seen"`
}

func (s *Server) handleParam(w http.ResponseWriter, r *http.Request) {
	var in paramRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	def, ok := claims.DefOf(in.Key)
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Errorf("there is no figure called %q", in.Key))
		return
	}
	if err := s.store.Write(func(b *claims.Book) error {
		switch in.Action {
		case "set":
			v, err := claims.ParseParam(def.Unit, in.Value)
			if err != nil {
				return fmt.Errorf("%s: %w", def.Label, err)
			}
			return b.Params.SetValue(in.Key, &v)
		case "clear":
			return b.Params.SetValue(in.Key, nil)
		case "reset":
			return b.Params.Reset(in.Key)
		case "confirm":
			seen, err := claims.ParseParam(def.Unit, in.Seen)
			if err != nil {
				return fmt.Errorf("%s: %w", def.Label, err)
			}
			return b.Params.Confirm(in.Key, seen, s.now())
		}
		return fmt.Errorf("%q is not set, clear, reset or confirm", in.Action)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

// change runs one edit to a case and answers with the case as it now stands.
func (s *Server) change(w http.ResponseWriter, id string, fn func(b *claims.Book, now time.Time) error) {
	if err := s.store.Write(func(b *claims.Book) error { return fn(b, s.now()) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.viewAfter(w, id)
}

func (s *Server) viewAfter(w http.ResponseWriter, id string) {
	var v claims.CaseView
	var err error
	s.store.Read(func(b *claims.Book) { v, err = b.View(id, s.now()) })
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
