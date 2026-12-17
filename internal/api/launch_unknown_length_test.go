// Package api_test: a launch body whose length the client did not declare.
package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Subject-Void-LLC/the-pleiades/internal/launch"
)

// TestLaunchRoute_ABodyOfUnknownLengthIsRead holds the launch route to its
// body however the client framed it. A chunked request carries no
// Content-Length, and the route once read that as "no body": a check limited
// to one device became a real run on the template's whole scope, with a 202 and
// nothing in ignored_fields. It goes over a real connection, since the framing
// is the subject.
func TestLaunchRoute_ABodyOfUnknownLengthIsRead(t *testing.T) {
	f := newTemplateFixture(t)
	tmpl := f.createTemplate(t, f.gateTemplateBody("patch"))
	srv := httptest.NewServer(f.router)
	t.Cleanup(srv.Close)

	for name, chunked := range map[string]bool{"declared length": false, "chunked": true} {
		t.Run(name, func(t *testing.T) {
			var body io.Reader = strings.NewReader(`{"overrides":{"limit":"edge-07","mode":"check"}}`)
			if chunked {
				// Hiding the reader's type is what makes net/http send it chunked.
				body = io.NopCloser(body)
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+launchPath(tmpl.ID), body)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusAccepted {
				t.Fatalf("status = %d, want 202", resp.StatusCode)
			}
			var launched decodedLaunch
			if err := json.NewDecoder(resp.Body).Decode(&launched); err != nil {
				t.Fatalf("decoding: %v", err)
			}
			job, _, err := f.jobs.Get(context.Background(), launched.JobID)
			if err != nil {
				t.Fatalf("reading the job: %v", err)
			}
			if mode := job.Fields.String(launch.ModeField); mode != "check" {
				t.Errorf("the job's mode is %q, want check: the body was not read", mode)
			}
			if limit := job.Fields.String("limit"); limit != "edge-07" {
				t.Errorf("the job's limit is %q, want edge-07: the body was not read", limit)
			}
		})
	}
}
