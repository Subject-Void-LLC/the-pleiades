// Package catalystcenter_test: the login and a controller reached over http.
package catalystcenter_test

import (
	"strings"
	"testing"

	"github.com/Subject-Void-LLC/the-pleiades/pkg/catalystcenter"
)

// TestNew_RefusesPlaintextUnlessAsked holds the controller's login to TLS. The
// client signs in with HTTP basic, and New once took an http URL with no flag
// and no warning, so one mistyped endpoint sent the password readable and
// stored that URL for every later task.
func TestNew_RefusesPlaintextUnlessAsked(t *testing.T) {
	_, err := catalystcenter.New("http://controller.example.test", "user", "pass")
	if err == nil {
		t.Fatal("New() took an http URL with nothing asking for plaintext, want a refusal")
	}
	if !strings.Contains(err.Error(), "https") {
		t.Errorf("New() = %v, want the refusal to name https", err)
	}
	if _, err := catalystcenter.New("http://controller.example.test", "user", "pass", catalystcenter.WithPlaintextCredentials(true)); err != nil {
		t.Errorf("New() with plaintext allowed = %v, want the http URL taken", err)
	}
	if _, err := catalystcenter.New("https://controller.example.test", "user", "pass"); err != nil {
		t.Errorf("New() over https = %v", err)
	}
}
