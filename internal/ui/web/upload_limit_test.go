// This file tests that the UI bounds a form's body before spooling it.
package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// TestUpdate_AnOversizedUploadIsNeverSpooled holds a record's form route to a
// bounded body. It read _method with FormValue, which parses a multipart body
// and writes what does not fit in memory to the temporary directory, before it
// asked who the caller was or whether the page exists, so any signed-in account
// could fill that directory.
func TestUpdate_AnOversizedUploadIsNeverSpooled(t *testing.T) {
	p := newRecordProbe(t)
	for _, target := range []string{"/ui/nosuchresource/alpha", "/ui/" + gadgetView + "/alpha"} {
		t.Run(target, func(t *testing.T) {
			dir := t.TempDir()
			// os.TempDir reads TMPDIR on Unix and TMP or TEMP on Windows.
			t.Setenv("TMPDIR", dir)
			t.Setenv("TMP", dir)
			t.Setenv("TEMP", dir)

			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			part, err := form.CreateFormFile("upload", "upload.bin")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write(make([]byte, 60<<20)); err != nil {
				t.Fatal(err)
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodPost, target, &body)
			r.Header.Set("Content-Type", form.FormDataContentType())
			r.Header.Set(session_CSRFHeader, p.csrf(t))
			w := p.serve(p.authed(r))

			// net/http's server removes these when a request ends and the
			// recorder does not, so what was spooled is still here to see.
			spooled, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(spooled) != 0 {
				t.Errorf("a 60 MiB upload was spooled to %d temporary file(s), status %d, want it refused first", len(spooled), w.Code)
			}
		})
	}
}
