// Tests for finding image references in source, against a hand-written
// file of every shape and against this repository's own packages.
package main

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestScanFile_FindsEveryShapeAndNothingElse proves the scanner keeps a
// pinned constant, a digest, a composite literal's Image field and a
// variable, and drops a locally built image, prose, a parameter name, a
// reference with no tag, a value shaped like name:tag whose name has no
// letter (a uid:gid pair, which tests/e2e names packagingImageUID, and an
// address), and an image ID (a docker test's fakeImageID) or a short stand-in
// for one (a container test's Image: "sha256:img"), each of which CI's pull
// step or testimages -served once tried to fetch as an image.
func TestScanFile_FindsEveryShapeAndNothingElse(t *testing.T) {
	src := `package x

const NATSImage = "nats:2.14.4-alpine"
const NATSImageBeforeLimitMarkerTTL = "nats:2.10.29-alpine"
const gateNotconfImage = "ghcr.io/notconf/notconf@sha256:9ef5677e35d535ca81852d40135236e603526f4380547bc13ffc69ede1b6d03d"
const packagingControllerImage = "pleiades/controller:dev"
const paramImage = "image"
const doc = "an Image sentence: nats:2.14.4"
var pythonImage = "python:3.12-alpine3.20"
var untaggedImage = "alpine"
const packagingImageUID = "65532:65532"
const registryImageAddr = "127.0.0.1:5000"
const fakeImageID = "sha256:9f2c0e6a9b2d3c5e7f8a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e"
const pinnedImageID = "sha512:` + strings.Repeat("ab", 64) + `"
const shortFakeImageID = "sha256:img"

type req struct{ Image string }

var r = req{Image: "gitea/gitea:1.22.6"}
var s = req{Image: "Windows Server 2025"}
var c = req{Image: "sha256:img"}
var d = req{Image: "sha512:abc"}
`
	file, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := scanFile(file)
	slices.Sort(got)
	want := []string{
		"ghcr.io/notconf/notconf@sha256:9ef5677e35d535ca81852d40135236e603526f4380547bc13ffc69ede1b6d03d",
		"gitea/gitea:1.22.6",
		"nats:2.10.29-alpine",
		"nats:2.14.4-alpine",
		"python:3.12-alpine3.20",
	}
	if !slices.Equal(got, want) {
		t.Errorf("scanFile = %v, want %v", got, want)
	}
}

// TestImagesOf_ReadsThisRepository runs the real scan over a real
// container package and proves the testsupport pins are always there.
func TestImagesOf_ReadsThisRepository(t *testing.T) {
	images, err := imagesOf([]string{testsupportPackage, "github.com/Subject-Void-LLC/the-pleiades/internal/transport/ssh"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"nats:2.14.4-alpine", "testcontainers/ryuk:0.14.0", "lscr.io/linuxserver/openssh-server:version-10.3_p1-r0"} {
		if !slices.Contains(images, want) {
			t.Errorf("images = %v, want %s among them", images, want)
		}
	}
	for _, image := range images {
		if !imageRef.MatchString(image) {
			t.Errorf("%q is not a pullable reference", image)
		}
	}
}

// TestScanDir_ReadsTheBasesOfItsDockerfiles builds a package directory with a
// Dockerfile under testdata and proves each image it builds from is listed,
// an ARG's default included, while a stage, scratch, a locally built image
// and a Dockerfile outside testdata are not. A test that builds one otherwise
// asks the registry for its base in the middle of the run.
func TestScanDir_ReadsTheBasesOfItsDockerfiles(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"x.go": "package x\n",
		"testdata/sshd/Dockerfile": "ARG BASE=debian:bookworm-slim\nFROM ${BASE} AS build\nFROM build\n" +
			"FROM scratch\nFROM pleiades/runner:dev\nFROM alpine:3.22.8\n",
		"testdata/notes.txt": "FROM busybox:1.36\n",
		"Dockerfile":         "FROM nginx:1.28.1-alpine\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := scanDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if want := []string{"alpine:3.22.8", "debian:bookworm-slim"}; !slices.Equal(got, want) {
		t.Errorf("scanDir = %v, want %v", got, want)
	}
}
