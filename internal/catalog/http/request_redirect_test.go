// This file tests what http.request carries across a redirect.
package http_test

import (
	nethttp "net/http"
	"strings"
	"testing"
)

// TestRequest_ACustomHeaderDoesNotFollowARedirectToAnotherHost holds a header
// the task wrote to the host the task named. net/http drops Authorization
// when a redirect changes host and forwards every other header, so a secret in
// X-API-Key once reached whichever host the first one pointed at.
func TestRequest_ACustomHeaderDoesNotFollowARedirectToAnotherHost(t *testing.T) {
	var got []string
	other := requestServer(t, func(_ nethttp.ResponseWriter, r *nethttp.Request) {
		got = append(got, r.Header.Get("X-API-Key"))
	})
	var first string
	origin := requestServer(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
		first = r.Header.Get("X-API-Key")
		// localhost and 127.0.0.1 are two hosts to net/http, as two names are.
		nethttp.Redirect(w, r, strings.Replace(other.URL, "127.0.0.1", "localhost", 1), nethttp.StatusFound)
	})

	// Refusing the redirect and following it without the header both pass.
	_, err := requestRun(newRequestContext(), map[string]any{
		"url": origin.URL, "headers": map[string]any{"X-API-Key": "for-the-first-host"},
	})
	if first != "for-the-first-host" {
		t.Fatalf("the named host was sent X-API-Key %q (err %v), so this proves nothing", first, err)
	}
	for _, key := range got {
		if key != "" {
			t.Errorf("another host was sent X-API-Key %q, want none", key)
		}
	}
}
