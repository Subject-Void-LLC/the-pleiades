// This file builds the Controller's HTTP server and its timeouts.
package main

import (
	"crypto/tls"
	"net/http"
	"time"
)

const (
	// controllerReadHeaderTimeout bounds how long a client can trickle in
	// request headers before the server gives up, which is what prevents a
	// Slowloris-style attack from exhausting the connection pool with
	// connections that never finish sending their headers.
	controllerReadHeaderTimeout = 10 * time.Second

	// controllerReadTimeout bounds the whole request, headers and body. The
	// Controller's bodies are small (the API bounds them at 64 KiB, the UI at
	// 1 MiB), so this is generous for a slow link and short for a client
	// sending one byte a minute. It bounds reading only: a log stream or a
	// download outlives it (TestNewHTTPServer_AStreamOutlivesTheReadTimeout).
	controllerReadTimeout = 30 * time.Second

	// controllerIdleTimeout closes a kept-alive connection nobody sends on.
	controllerIdleTimeout = 2 * time.Minute
)

// newHTTPServer is the Controller's http.Server for handler on addr. It sets
// no WriteTimeout, which would cut off every log stream and job download
// that outlived it.
func newHTTPServer(addr string, handler http.Handler, serverTLS *tls.Config) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: controllerReadHeaderTimeout,
		ReadTimeout:       controllerReadTimeout,
		IdleTimeout:       controllerIdleTimeout,
		TLSConfig:         serverTLS,
	}
}
