// Package project_test: a synced repository whose playbooks directory is a link.
package project_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/Subject-Void-LLC/the-pleiades/internal/project"
)

// TestGitSyncer_PlaybooksNeverListsThroughALinkOutOfTheCheckout holds the
// chooser to the checkout. A committed playbooks link pointing out of it once
// listed the .yml names of any directory the Controller could read.
func TestGitSyncer_PlaybooksNeverListsThroughALinkOutOfTheCheckout(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "private-name.yml"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{
		"absolute": outside,
		// More .. than the checkout is deep, which stops at the root.
		"relative": "../../../../../../../../../../../.." + outside,
	} {
		t.Run(name, func(t *testing.T) {
			origin, _ := newRepo(t, map[string]string{"site.yml": "- hosts: all\n"})
			if err := os.Symlink(target, filepath.Join(origin, "playbooks")); err != nil {
				// Windows makes a link only with a privilege a test may lack.
				t.Skipf("this machine cannot make a link: %v", err)
			}
			repo, err := gogit.PlainOpen(origin)
			if err != nil {
				t.Fatal(err)
			}
			tree, err := repo.Worktree()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tree.Add("playbooks"); err != nil {
				t.Fatal(err)
			}
			if _, err := tree.Commit("link", &gogit.CommitOptions{
				Author: &object.Signature{Name: "conformance", Email: "c@example.test", When: time.Now()},
			}); err != nil {
				t.Fatal(err)
			}

			syncer := project.NewGitSyncer(t.TempDir(), nil, allowLocal)
			p := project.Project{ID: 1, OrganizationID: 1, SCMType: project.SCMGit, SCMURL: origin}
			got, err := syncer.Sync(t.Context(), p, nil)
			if err != nil {
				t.Fatalf("Sync() = %v", err)
			}
			if got.Status != project.SyncSucceeded {
				return // Refusing such a repository is as good an answer.
			}
			p.LocalPath = got.LocalPath
			books, err := syncer.Playbooks(t.Context(), p)
			if err != nil {
				t.Fatalf("Playbooks() = %v", err)
			}
			for _, b := range books {
				if b != "site.yml" {
					t.Errorf("Playbooks() lists %q, a name from outside the checkout", b)
				}
			}
		})
	}
}
