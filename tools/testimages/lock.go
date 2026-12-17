// The lock file: which exact copy of each tagged image CI's tests run on.
//
// A tag is a name a publisher moves. nats:2.10 was one image last month and is
// another today, so a test could start failing, or stop proving anything, with
// no change here. images.lock records the digest each tag stood for when it was
// last looked up. A pull fetches that digest and gives it the tag the source
// names, so no source file repeats a digest and CI's tests start the copy that
// was recorded. A test run by hand on an engine that never pulled through here
// starts whatever that engine has under the tag.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/distribution/reference"
)

// lockPath is the lock file, from the module's root, where make runs this.
const lockPath = "tools/testimages/images.lock"

// lockHeader opens the lock file.
const lockHeader = `# The exact copy of each test image named by a tag, written by make image-lock.
# make image-lock adds what is missing and drops what nothing names any more;
# make image-lock MOVE=yes also moves every tag to what its registry serves now.
`

// lockLine is one entry: a reference with no digest, and its digest.
var lockLine = regexp.MustCompile(`^(\S+) (sha256:[0-9a-f]{64})$`)

// lock maps a tagged image reference, as the source writes it, to its digest.
type lock map[string]string

// parseLock reads a lock file, refusing a line it does not understand: an
// entry misread is an image pulled by its tag with nothing said.
func parseLock(data string) (lock, error) {
	l := lock{}
	for i, line := range strings.Split(strings.ReplaceAll(data, "\r\n", "\n"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := lockLine.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("%s line %d is not an image and its sha256 digest: %q", lockPath, i+1, line)
		}
		if _, twice := l[m[1]]; twice {
			return nil, fmt.Errorf("%s names %s twice", lockPath, m[1])
		}
		l[m[1]] = m[2]
	}
	return l, nil
}

// readLock reads the lock file at path. One that is not there is empty.
func readLock(path string) (lock, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- the repository's own lock file, or a test's.
	if errors.Is(err, os.ErrNotExist) {
		return lock{}, nil
	}
	if err != nil {
		return nil, err
	}
	return parseLock(string(data))
}

// format renders the lock file, sorted.
func (l lock) format() string {
	var b strings.Builder
	b.WriteString(lockHeader)
	for _, image := range sortedNames(l) {
		fmt.Fprintf(&b, "%s %s\n", image, l[image])
	}
	return b.String()
}

// sortedNames returns the lock's images in order.
func sortedNames(l lock) []string {
	names := make([]string, 0, len(l))
	for name := range l {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// needsLock reports whether an image is named by a tag alone.
func needsLock(image string) bool { return !strings.Contains(image, "@sha256:") }

// unlocked returns the images named by a tag alone that the lock lacks.
func (l lock) unlocked(images []string) []string {
	var missing []string
	for _, image := range images {
		if needsLock(image) && l[image] == "" {
			missing = append(missing, image)
		}
	}
	return missing
}

// exact returns the reference to ask a registry for: the repository at its
// recorded digest, or the image as written when it carries its own digest or
// the lock has none.
func (l lock) exact(image string) string {
	digest := l[image]
	if digest == "" {
		return image
	}
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return image
	}
	return reference.TrimNamed(named).String() + "@" + digest
}

// relock returns the lock for images: an entry kept as it is, or looked up
// again when move is set, a missing one looked up, and one nothing names
// dropped.
func (l lock) relock(images []string, move bool, digest func(image string) (string, error)) (lock, error) {
	next := lock{}
	var failed []error
	for _, image := range images {
		if !needsLock(image) {
			continue
		}
		if held := l[image]; held != "" && !move {
			next[image] = held
			continue
		}
		found, err := digest(image)
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", image, err))
			continue
		}
		next[image] = found
	}
	return next, errors.Join(failed...)
}

// manifestTypes are the answers accepted for a tag, an index before a single
// image so a tag built for several architectures is locked for all of them.
var manifestTypes = []string{
	"application/vnd.oci.image.index.v1+json",
	"application/vnd.docker.distribution.manifest.list.v2+json",
	"application/vnd.oci.image.manifest.v1+json",
	"application/vnd.docker.distribution.manifest.v2+json",
}

// sha256Digest is what a registry must answer with.
var sha256Digest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// registryClient asks a registry what a tag stands for, with no login. It
// needs no container engine, and a HEAD request is not a pull, so Docker Hub
// does not count it against the anonymous limit.
type registryClient struct{ http *http.Client }

// newRegistryClient returns a client with a bounded wait for each request.
func newRegistryClient() registryClient {
	return registryClient{http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: httpsOnly}}
}

// httpsOnly refuses a redirect off https, where anyone on the way could name
// the digest the lock then records, and one that goes on too long.
func httpsOnly(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" {
		return fmt.Errorf("refusing a redirect to %s, which is not https", req.URL.Redacted())
	}
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}

// digest returns the digest a tagged image stands for now.
func (c registryClient) digest(image string) (string, error) {
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return "", err
	}
	tagged, ok := reference.TagNameOnly(named).(reference.Tagged)
	if !ok {
		return "", errors.New("it names no tag")
	}
	host := reference.Domain(named)
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	manifest := "https://" + host + "/v2/" + reference.Path(named) + "/manifests/" + tagged.Tag()
	resp, err := c.head(manifest, "")
	if err != nil {
		return "", err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		token, err := c.token(resp.Header.Get("WWW-Authenticate"))
		if err != nil {
			return "", err
		}
		if resp, err = c.head(manifest, token); err != nil {
			return "", err
		}
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s answered %s", host, resp.Status)
	}
	found := resp.Header.Get("Docker-Content-Digest")
	if !sha256Digest.MatchString(found) {
		return "", fmt.Errorf("%s named no sha256 digest for it", host)
	}
	return found, nil
}

// head asks for a manifest's headers, with a token when there is one.
func (c registryClient) head(manifest, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodHead, manifest, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", strings.Join(manifestTypes, ", "))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	return resp, resp.Body.Close()
}

// challengeField reads one field of a Bearer challenge.
var challengeField = regexp.MustCompile(`(realm|service|scope)="([^"]*)"`)

// token fetches the anonymous token a registry's challenge asks for.
func (c registryClient) token(challenge string) (string, error) {
	fields := map[string]string{}
	for _, m := range challengeField.FindAllStringSubmatch(challenge, -1) {
		fields[m[1]] = m[2]
	}
	realm, err := url.Parse(fields["realm"])
	if err != nil || realm.Scheme != "https" || !strings.HasPrefix(challenge, "Bearer ") {
		return "", fmt.Errorf("the registry asks for a login this tool does not make: %q", challenge)
	}
	query := realm.Query()
	for _, name := range []string{"service", "scope"} {
		if fields[name] != "" {
			query.Set(name, fields[name])
		}
	}
	realm.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, realm.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s answered %s", realm.Host, resp.Status)
	}
	var answer struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&answer); err != nil {
		return "", fmt.Errorf("%s sent no token: %w", realm.Host, err)
	}
	if answer.Token == "" {
		answer.Token = answer.AccessToken
	}
	if answer.Token == "" {
		return "", fmt.Errorf("%s sent no token", realm.Host)
	}
	return answer.Token, nil
}

// writeLock brings the lock file at path up to date with images, writing
// nothing when a registry did not answer for one of them.
func writeLock(path string, images []string, move bool, digest func(string) (string, error), log io.Writer) error {
	held, err := readLock(path)
	if err != nil {
		return err
	}
	next, err := held.relock(images, move, digest)
	if err != nil {
		return err
	}
	for _, image := range sortedNames(next) {
		if held[image] != next[image] {
			fmt.Fprintf(log, "testimages: %s is %s\n", image, next[image])
		}
	}
	return os.WriteFile(path, []byte(next.format()), 0o644) // #nosec G306 -- a source file, read by everyone who clones it.
}
