// Command ayushman-pm-jay-claim-tms-document is a claim workspace for a small
// hospital empanelled under Ayushman Bharat PM-JAY. It picks each case's
// packages and rates from the State's own HBP 2022 list, builds the pre-auth
// and claim document checklists, follows the case from pre-auth to payment
// and flags every turnaround that has run out.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and keeps everything
// in a plain JSON file on the same machine. It makes no outbound network
// connection of any kind and never talks to TMS: the operator does the work
// on TMS and records here what happened.
//
// No document is uploaded or stored. Each checklist item carries a note, in
// the operator's own words, of where the paper or scan is kept.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./ayushman-pm-jay-claim-tms-document-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("ayushman-pm-jay-claim-tms-document: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}
	server := &http.Server{
		Handler:           NewServer(store, ui, time.Now),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	// Patient names and beneficiary IDs never go to the log: only where the file is.
	out := log.New(os.Stdout, "", 0)
	out.Printf("PM-JAY claim and TMS document packager")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
