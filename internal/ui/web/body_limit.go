// This file bounds every request body the UI reads.
package web

import "net/http"

// maxFormBodyBytes bounds a UI request body. The UI's forms carry a few
// fields, the largest a credential's PEM text or a survey, well under it.
const maxFormBodyBytes = 1 << 20

// boundBodies caps every request body at maxFormBodyBytes before any
// handler or guard reads it. A form is parsed in several places before the
// caller is known (the CSRF guards read the token from the body, a record's
// form route reads _method), and a multipart body parsed there writes what
// does not fit in memory to the temporary directory, so without a bound
// here any client could fill that directory.
func boundBodies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody {
			r.Body = http.MaxBytesReader(w, r.Body, maxFormBodyBytes)
		}
		next.ServeHTTP(w, r)
	})
}
