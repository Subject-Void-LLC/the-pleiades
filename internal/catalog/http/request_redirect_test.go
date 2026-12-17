// This file tests what http.request carries across a redirect.
package http_test

import (
	"io"
	nethttp "net/http"
	"strings"
	"testing"
)

// TestRequest_ACustomHeaderDoesNotFollowARedirectToAnotherHost holds a header
// the task wrote to the host the task named. net/http drops Authorization
// when a redirect changes host and forwards every other header, so a secret in
// X-API-Key once reached whichever host the first one pointed at. The two
// servers listen on different ports, so they are two origins.
func TestRequest_ACustomHeaderDoesNotFollowARedirectToAnotherHost(t *testing.T) {
	var got, referers []string
	other := requestServer(t, func(_ nethttp.ResponseWriter, r *nethttp.Request) {
		got = append(got, r.Header.Get("X-API-Key"))
		referers = append(referers, r.Header.Get("Referer"))
	})
	var first string
	origin := requestServer(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
		first = r.Header.Get("X-API-Key")
		nethttp.Redirect(w, r, other.URL, nethttp.StatusFound)
	})

	_, err := requestRun(newRequestContext(), map[string]any{
		"url": origin.URL + "/?api_key=in-the-query", "headers": map[string]any{"X-API-Key": "for-the-first-host"},
	})
	if first != "for-the-first-host" {
		t.Fatalf("the named host was sent X-API-Key %q (err %v), so this proves nothing", first, err)
	}
	if len(got) == 0 {
		t.Fatalf("the redirect never reached the other host (err %v), so this proves nothing", err)
	}
	for _, key := range got {
		if key != "" {
			t.Errorf("another host was sent X-API-Key %q, want none", key)
		}
	}
	for _, ref := range referers {
		if ref != "" {
			t.Errorf("another host was sent Referer %q, want none", ref)
		}
	}
}

// TestRequest_ABodyIsNeverSentToAnotherOriginByARedirect: a 307 or 308 makes
// net/http send the body again, so a token in the body would reach the host a
// redirect named. The hop is refused instead.
func TestRequest_ABodyIsNeverSentToAnotherOriginByARedirect(t *testing.T) {
	var bodies []string
	other := requestServer(t, func(_ nethttp.ResponseWriter, r *nethttp.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
	})
	origin := requestServer(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
		nethttp.Redirect(w, r, other.URL, nethttp.StatusTemporaryRedirect)
	})
	_, err := requestRun(newRequestContext(), map[string]any{
		"url": origin.URL, "method": "POST", "body": "token=for-the-first-host",
	})
	if err == nil || !strings.Contains(err.Error(), "request body to another origin") {
		t.Errorf("err = %v, want the cross-origin hop with a body refused", err)
	}
	if len(bodies) != 0 {
		t.Errorf("another host was sent %q", bodies)
	}
}

// TestRequest_ARedirectWithinTheOriginKeepsTheHeaders: the header rule is for
// another origin only, and a loop is cut off after ten hops.
func TestRequest_ARedirectWithinTheOriginKeepsTheHeaders(t *testing.T) {
	var keys []string
	var srvURL string
	srv := requestServer(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
		keys = append(keys, r.Header.Get("X-API-Key"))
		if r.URL.Path == "/" {
			nethttp.Redirect(w, r, srvURL+"/next", nethttp.StatusFound)
		}
	})
	srvURL = srv.URL
	if _, err := requestRun(newRequestContext(), map[string]any{
		"url": srv.URL + "/", "headers": map[string]any{"X-API-Key": "k"},
	}); err != nil {
		t.Fatalf("request: %v", err)
	}
	if len(keys) != 2 || keys[1] != "k" {
		t.Errorf("headers seen %q, want the key on both hops", keys)
	}

	loop := requestServer(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
		nethttp.Redirect(w, r, r.URL.Path, nethttp.StatusFound)
	})
	if _, err := requestRun(newRequestContext(), map[string]any{"url": loop.URL + "/"}); err == nil || !strings.Contains(err.Error(), "10 redirects") {
		t.Errorf("err = %v, want the loop stopped after 10 redirects", err)
	}
}
