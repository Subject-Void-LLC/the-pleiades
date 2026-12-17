// This file tests the Controller's HTTP server timeouts.
package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

// serve starts srv on a loopback listener for the test's life.
func serve(t *testing.T, srv *http.Server) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return ln.Addr().String()
}

// TestNewHTTPServer_BoundsHeadersBodiesAndIdleConnections holds the server
// the Controller listens with to its three bounds. It once set only the
// header timeout, so a client could hold a connection and a handler open by
// sending a body one byte a minute, or a connection by never sending again.
func TestNewHTTPServer_BoundsHeadersBodiesAndIdleConnections(t *testing.T) {
	srv := newHTTPServer("127.0.0.1:0", http.NotFoundHandler(), nil)
	if srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= 0 || srv.IdleTimeout <= 0 {
		t.Errorf("ReadHeaderTimeout %v, ReadTimeout %v, IdleTimeout %v, want all three set", srv.ReadHeaderTimeout, srv.ReadTimeout, srv.IdleTimeout)
	}
	if srv.WriteTimeout != 0 {
		t.Errorf("WriteTimeout = %v, want none: it would cut off every stream that outlived it", srv.WriteTimeout)
	}

	// A body that stops arriving is cut off, shown at a short timeout so the
	// test does not wait thirty seconds.
	readErr := make(chan error, 1)
	srv = newHTTPServer("127.0.0.1:0", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		readErr <- err
	}), nil)
	srv.ReadTimeout = 200 * time.Millisecond
	conn, err := net.Dial("tcp", serve(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\na"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-readErr:
		if err == nil {
			t.Error("a body that stopped arriving was read without error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a stalled body was still being read after 5s")
	}
}

// TestNewHTTPServer_AStreamOutlivesTheReadTimeout holds a long response, a
// log stream's shape, to its own life: past the read timeout its context is
// still live and it still writes.
func TestNewHTTPServer_AStreamOutlivesTheReadTimeout(t *testing.T) {
	const readTimeout = 100 * time.Millisecond
	srv := newHTTPServer("127.0.0.1:0", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		select {
		case <-r.Context().Done():
			_, _ = io.WriteString(w, "canceled\n")
		case <-time.After(5 * readTimeout):
			_, _ = io.WriteString(w, "alive\n")
		}
	}), nil)
	srv.ReadTimeout = readTimeout
	addr := serve(t, srv)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if line != "alive\n" {
		t.Errorf("the stream was cut off past the read timeout: got %q", line)
	}
}
