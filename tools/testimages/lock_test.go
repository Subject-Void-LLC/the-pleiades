// The lock file: complete for what CI pulls, read strictly, and written from
// what a registry answers.
package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// digestA and digestB are two well-formed digests.
var digestA, digestB = "sha256:" + strings.Repeat("a", 64), "sha256:" + strings.Repeat("b", 64)

// containerPackages is the Makefile's list of packages that start containers.
var containerPackages = regexp.MustCompile(`(?ms)^DOCKER_DEPENDENT_PACKAGES :=(.*?)\n\n`)

// TestImagesLock_HoldsEveryImageCIPulls holds images.lock to the source both
// ways: an image named by a tag alone with no entry would be pulled as
// whatever the tag means that day, and an entry nothing names is stale.
func TestImagesLock_HoldsEveryImageCIPulls(t *testing.T) {
	m := containerPackages.FindStringSubmatch(readRepoFile(t, "Makefile"))
	if m == nil {
		t.Fatal("the Makefile no longer assigns DOCKER_DEPENDENT_PACKAGES as one block")
	}
	packages := strings.Fields(strings.ReplaceAll(m[1], "\\", " "))
	images, err := imagesOf(append([]string{testsupportPackage}, packages...))
	if err != nil {
		t.Fatal(err)
	}
	held, err := parseLock(readRepoFile(t, lockPath))
	if err != nil {
		t.Fatal(err)
	}
	if missing := held.unlocked(images); len(missing) > 0 {
		t.Errorf("images.lock has no digest for %s; run make image-lock", strings.Join(missing, ", "))
	}
	for _, image := range sortedNames(held) {
		if !slices.Contains(images, image) {
			t.Errorf("images.lock holds %s, which no container package names; run make image-lock", image)
		}
	}
}

// TestParseLock_RefusesWhatItCannotRead covers a short digest, a tag alone
// and an image named twice, and reads back what format writes.
func TestParseLock_RefusesWhatItCannotRead(t *testing.T) {
	for _, bad := range []string{"alpine:3.20 sha256:abc", "alpine:3.20", "a:1 " + digestA + "\na:1 " + digestB} {
		if l, err := parseLock(bad); err == nil {
			t.Errorf("parseLock(%q) = %v, want a refusal", bad, l)
		}
	}
	want := lock{"b:2": digestB, "a:1": digestA}
	got, err := parseLock(want.format())
	if err != nil || len(got) != 2 || got["a:1"] != digestA || got["b:2"] != digestB {
		t.Errorf("read back %v, %v; want %v", got, err, want)
	}
}

// TestLockExact_AsksForTheRecordedCopy covers a short name, another registry,
// an image that carries its own digest and one the lock lacks.
func TestLockExact_AsksForTheRecordedCopy(t *testing.T) {
	l := lock{"nats:2.10": digestA, "quay.io/x/y:1": digestB}
	for image, want := range map[string]string{
		"nats:2.10":            "docker.io/library/nats@" + digestA,
		"quay.io/x/y:1":        "quay.io/x/y@" + digestB,
		"alpine:3@" + digestA:  "alpine:3@" + digestA,
		"not-in-the-lock:edge": "not-in-the-lock:edge",
	} {
		if got := l.exact(image); got != want {
			t.Errorf("exact(%s) = %s, want %s", image, got, want)
		}
	}
}

// TestWriteLock_AddsDropsAndMovesOnlyWhenAsked drives the file through each
// change, and leaves it alone when a registry does not answer.
func TestWriteLock_AddsDropsAndMovesOnlyWhenAsked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "images.lock")
	serve := func(d string) func(string) (string, error) {
		return func(string) (string, error) { return d, nil }
	}
	step := func(images []string, move bool, digest func(string) (string, error)) (lock, error) {
		t.Helper()
		err := writeLock(path, images, move, digest, &bytes.Buffer{})
		held, readErr := readLock(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		return held, err
	}
	if l, err := step([]string{"a:1", "own@" + digestB}, false, serve(digestA)); err != nil || len(l) != 1 || l["a:1"] != digestA {
		t.Fatalf("a first lock = %v, %v", l, err)
	}
	if l, err := step([]string{"a:1", "b:2"}, false, serve(digestB)); err != nil || l["a:1"] != digestA || l["b:2"] != digestB {
		t.Fatalf("a new image moved a held one: %v, %v", l, err)
	}
	down := func(string) (string, error) { return "", errors.New("no answer") }
	if l, err := step([]string{"a:1", "c:3"}, true, down); err == nil || !strings.Contains(err.Error(), "c:3") || len(l) != 2 {
		t.Fatalf("a registry that did not answer left %v, %v; want the file as it was and the image named", l, err)
	}
	if l, err := step([]string{"a:1"}, true, serve(digestB)); err != nil || len(l) != 1 || l["a:1"] != digestB {
		t.Fatalf("a move = %v, %v; want a:1 moved and b:2 dropped", l, err)
	}
}

// TestRegistryClient_FetchesATokenAndReadsTheDigest runs the lookup against a
// registry that asks for an anonymous token as Docker Hub does, and against
// answers it must refuse.
func TestRegistryClient_FetchesATokenAndReadsTheDigest(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			if r.URL.Query().Get("scope") != "repository:x/y:pull" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"token": "anonymous"}`))
		case r.Header.Get("Authorization") != "Bearer anonymous":
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+server.URL+`/token",service="s",scope="repository:x/y:pull"`)
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/v2/x/y/manifests/1" && r.Method == http.MethodHead && strings.Contains(r.Header.Get("Accept"), "image.index"):
			w.Header().Set("Docker-Content-Digest", digestA)
		case r.URL.Path == "/v2/x/y/manifests/nodigest":
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	host := strings.TrimPrefix(server.URL, "https://")
	c := registryClient{http: server.Client()}
	if got, err := c.digest(host + "/x/y:1"); err != nil || got != digestA {
		t.Fatalf("digest = %q, %v; want %s", got, err, digestA)
	}
	for tag, want := range map[string]string{"gone": "404", "nodigest": "no sha256 digest"} {
		if got, err := c.digest(host + "/x/y:" + tag); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("digest of %s = %q, %v; want a refusal naming %q", tag, got, err, want)
		}
	}
	for _, challenge := range []string{"", `Basic realm="x"`, `Bearer realm="http://plain.example/token"`} {
		if got, err := c.token(challenge); err == nil {
			t.Errorf("token(%q) = %q, want a refusal", challenge, got)
		}
	}
}

// TestRegistryClient_RefusesARedirectOffHTTPS sends the real client's redirect
// rule a registry that answers with a plain http address.
func TestRegistryClient_RefusesARedirectOffHTTPS(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Docker-Content-Digest", digestB)
	}))
	t.Cleanup(plain.Close)
	server := httptest.NewTLSServer(http.RedirectHandler(plain.URL, http.StatusFound))
	t.Cleanup(server.Close)
	client := server.Client()
	client.CheckRedirect = newRegistryClient().http.CheckRedirect
	got, err := registryClient{http: client}.digest(strings.TrimPrefix(server.URL, "https://") + "/x/y:1")
	if err == nil || !strings.Contains(err.Error(), "not https") {
		t.Errorf("digest = %q, %v; want the redirect refused", got, err)
	}
}
