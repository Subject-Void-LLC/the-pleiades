// This file tests what a controller reached over plain http is told.
package catalyst_test

import (
	"strings"
	"testing"

	"github.com/Subject-Void-LLC/the-pleiades/internal/inventory/record"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/capability"
	pkginv "github.com/Subject-Void-LLC/the-pleiades/pkg/inventory"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/sdk"
)

// TestMethods_SignInOverHTTPOnlyWhenTheRecordAllowsIt holds every
// net.catalyst.* method to TLS unless the controller's record allows the
// login in the clear, and to a warning on each run that does.
func TestMethods_SignInOverHTTPOnlyWhenTheRecordAllowsIt(t *testing.T) {
	url := answeringController(t, map[string]string{"/dna/intent/api/v1/network-device": `{"response":[]}`})
	ctor, ok := record.LookupType("catalyst_center")
	if !ok {
		t.Fatal("catalyst_center device type is not registered")
	}
	unflagged, err := ctor(record.Record{
		ID: "controller-2", Name: "plain-controller", Type: "catalyst_center",
		Properties:   map[string]pkginv.PropertyValue{"catalyst_base_url": url},
		Capabilities: []capability.Name{capability.NameCatalystAPI},
		State:        pkginv.StateActive,
	})
	if err != nil {
		t.Fatal(err)
	}

	rc := newFakeContext(validSecrets())
	if _, err := invoke(t, "net.catalyst.device_facts", rc, unflagged, nil); err == nil || !strings.Contains(err.Error(), "use https") {
		t.Errorf("an http controller whose record allows nothing: err = %v, want a refusal naming https", err)
	}

	rc = newFakeContext(validSecrets())
	if _, err := invoke(t, "net.catalyst.device_facts", rc, newController(t, url), nil); err != nil {
		t.Fatalf("an http controller whose record allows it: %v", err)
	}
	warnings, _ := rc.stats[sdk.StatWarnings].([]string)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "http_allow_plaintext_credentials") {
		t.Errorf("warnings = %q, want one naming http_allow_plaintext_credentials", warnings)
	}

	if _, err := ctor(record.Record{
		ID: "controller-3", Name: "odd-controller", Type: "catalyst_center",
		Properties: map[string]pkginv.PropertyValue{"catalyst_base_url": url, "http_allow_plaintext_credentials": "yes"},
	}); err == nil {
		t.Error("a record whose http_allow_plaintext_credentials is not true or false was built")
	}
}
