// Finding image references in Go source and in the Dockerfiles tests build.
package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/Subject-Void-LLC/the-pleiades/pkg/imagepin"
)

// imageRef is the shape of a pullable reference: a name, then a tag, a
// digest or both. It refuses anything with spaces, a scheme or a URL
// path, so a variable that happens to end in "Image" but holds prose or a
// parameter name is not mistaken for one.
var imageRef = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*(:[A-Za-z0-9._-]+)?(@sha256:[a-f0-9]{64})?$`)

// isContentAddress reports whether ref is an image's content address as an
// engine reports it (docker image inspect's .Id, a container's .Image), or a
// test's stand-in for one: name:tag's shape with a repository called sha256
// or sha512. No registry serves an image by its ID, whatever the tag's
// length: CI's pull step asked Docker Hub for a repository called sha256
// when a test named a fake ID fakeImageID, and testimages -served did again
// for a container test's Image: "sha256:img" (FAILURE_PATTERNS 736).
func isContentAddress(ref string) bool {
	name := repository(ref)
	return name == "sha256" || name == "sha512"
}

// scanDir returns the image references in every Go file in dir, tests
// included, since tests are what start containers.
func scanDir(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	var refs []string
	for _, path := range files {
		src, err := os.ReadFile(path) // #nosec G304 -- a file go list reported
		if err != nil {
			return nil, err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		refs = append(refs, scanFile(file)...)
	}
	bases, err := scanDockerfiles(filepath.Join(dir, "testdata"))
	if err != nil {
		return nil, err
	}
	return append(refs, bases...), nil
}

// scanDockerfiles returns the images every Dockerfile under root builds from.
// A test that builds one needs its bases as much as an image it starts, and
// the engine uses a base it already holds. An absent root has none.
func scanDockerfiles(root string) ([]string, error) {
	var refs []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if path == root && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "Dockerfile") {
			return nil
		}
		content, err := os.ReadFile(path) // #nosec G304 G122 -- a file under this repository's own testdata
		if err != nil {
			return err
		}
		found, err := imagepin.Extract(imagepin.KindDockerfile, content)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		for _, ref := range found {
			if ref.Unresolvable == "" && isPullable(ref.Text) {
				refs = append(refs, ref.Text)
			}
		}
		return nil
	})
	return refs, err
}

// scanFile returns the image references one file names: the value of a
// constant or variable whose name contains "Image" (NATSImage, and the
// deliberately old NATSImageBeforeLimitMarkerTTL), and the value of an
// Image field in a composite literal.
func scanFile(file *ast.File) []string {
	var refs []string
	keep := func(lit ast.Expr) {
		if ref, ok := pullable(lit); ok {
			refs = append(refs, ref)
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.ValueSpec:
			for i, name := range node.Names {
				if strings.Contains(name.Name, "Image") && i < len(node.Values) {
					keep(node.Values[i])
				}
			}
		case *ast.KeyValueExpr:
			if key, ok := node.Key.(*ast.Ident); ok && key.Name == "Image" {
				keep(node.Value)
			}
		}
		return true
	})
	return refs
}

// pullable returns the reference a string literal holds when it is one a
// registry can serve: it has a tag or a digest, and it is not an image
// this repository builds itself.
func pullable(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	ref, err := strconv.Unquote(lit.Value)
	if err != nil || !isPullable(ref) {
		return "", false
	}
	return ref, true
}

// isPullable reports whether ref is a reference a registry can serve.
func isPullable(ref string) bool {
	if !imageRef.MatchString(ref) || !strings.ContainsAny(ref, ":@") {
		return false
	}
	if strings.HasPrefix(ref, "pleiades/") || isContentAddress(ref) {
		return false
	}
	// A name with no letter is not an image, whatever its shape: "65532:65532"
	// is a uid:gid pair (tests/e2e's packagingImageUID), and CI's pull step
	// asked Docker Hub for a repository called 65532.
	return strings.ContainsFunc(repository(ref), unicode.IsLetter)
}

// repository is ref without its digest or tag. A tag follows the last
// colon after the last slash, so a registry's port is not taken for one.
func repository(ref string) string {
	name, _, _ := strings.Cut(ref, "@")
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		name = name[:i]
	}
	return name
}

// sortedKeys returns set's keys in order.
func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
