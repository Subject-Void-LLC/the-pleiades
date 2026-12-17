// This file tests that a UI session ends when the credential it came from does.
package web

import (
	"net/http"
	"testing"
	"time"

	"github.com/Subject-Void-LLC/the-pleiades/internal/auth"
	"github.com/Subject-Void-LLC/the-pleiades/internal/ui/session"
)

// TestLogin_ASessionEndsWithItsToken holds a session made from a pasted token
// to that token's exp. Every session was once given the default eight hours,
// so a five minute token made a session that kept its role for eight hours.
func TestLogin_ASessionEndsWithItsToken(t *testing.T) {
	p := newLoginProbe(t)
	expires := time.Now().Add(5 * time.Minute)
	token := p.issuer.TokenUntil(t, &auth.Identity{Subject: "operator@example.com", Role: auth.RoleAdmin}, expires)

	rec := p.postForm("/ui/login", "token="+token)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303: %s", rec.Code, rec.Body.String())
	}
	if len(p.store.rows) != 1 {
		t.Fatalf("%d sessions were made, want 1", len(p.store.rows))
	}
	for _, row := range p.store.rows {
		// exp is whole seconds, so the session may end up to a second before.
		if row.AbsoluteExpiresAt.After(expires) || row.AbsoluteExpiresAt.Before(expires.Add(-2*time.Second)) {
			t.Errorf("the session ends at %v, want with the token at %v", row.AbsoluteExpiresAt, expires)
		}
	}
}

// TestSessionLifetime covers the rule on its own: the default when the
// credential has no end, the time left when that is sooner, and no session
// at all for a credential already past its end.
func TestSessionLifetime(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name    string
		expires time.Time
		want    time.Duration
		ok      bool
	}{
		{"no end of its own", time.Time{}, session.DefaultAbsoluteTimeout, true},
		{"ends after the default", now.Add(session.DefaultAbsoluteTimeout + time.Hour), session.DefaultAbsoluteTimeout, true},
		{"ends sooner", now.Add(5 * time.Minute), 5 * time.Minute, true},
		{"already ended", now.Add(-time.Second), 0, false},
		{"ends now", now, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := sessionLifetime(&auth.Identity{ExpiresAt: tc.expires}, now)
			if got != tc.want || ok != tc.ok {
				t.Errorf("sessionLifetime = %v, %v, want %v, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}
