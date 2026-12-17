// This file tests that the routes read before a caller is known stop reading at the bound.
package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// countingReader is an endless form body that counts what was read of it.
type countingReader struct{ n int64 }

func (c *countingReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	c.n += int64(len(p))
	if c.n > 64<<20 {
		return len(p), io.EOF
	}
	return len(p), nil
}

// TestBoundBodies_TheSignedOutFormsStopReadingAtTheBound holds the sign-in
// and preference routes, which parse a form before anyone is signed in, to
// maxFormBodyBytes: an endless body is cut off there rather than read whole.
func TestBoundBodies_TheSignedOutFormsStopReadingAtTheBound(t *testing.T) {
	p := newLoginProbe(t)
	for _, target := range []string{"/ui/login", "/ui/theme", "/ui/skin", "/ui/a11y"} {
		t.Run(target, func(t *testing.T) {
			body := &countingReader{}
			r := httptest.NewRequest(http.MethodPost, target, io.MultiReader(strings.NewReader("x="), body))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			p.serve(r)
			if body.n > 2*maxFormBodyBytes {
				t.Errorf("%s read %d bytes of the body, want it stopped near %d", target, body.n, maxFormBodyBytes)
			}
		})
	}
}
