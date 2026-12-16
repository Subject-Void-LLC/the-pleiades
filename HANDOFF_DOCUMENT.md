# Handoff Document

Rewrite the "Current Status" section when stopping mid-task or handing off, per `.AGENTS/AGENTS.md`.

## Current Status (this session)

**2026-12-16. A security revalidation of `main` at `d898fab6`, then its fixes in two pull requests. This is the first,
branch `chore/go-1.27.5` (worktree `.claude/worktrees/go-1.27.5`). The four SSH and certificate key branches of the last
handoff are all merged (#228 to #231).**

### What works

- Go 1.27.5 and `golang.org/x/net` v0.64.0: `govulncheck ./...` traces no called advisory, where `main` had six
  (FAILURE_PATTERNS 1381). The build and the external Collection scaffold's tests pass on it.
- The status daemon's `diagnose` test helper waits for the stacks it asked for instead of one second
  (FAILURE_PATTERNS 1382).
- `golang.org/x/crypto` is held at v0.58.0 by a replace in `go.mod`, the last version with DSA keys, which a device's
  legacy flags may still allow (FAILURE_PATTERNS 1383). A scaffolded external Collection carries the same hold (1384).

### Blocker

- None.

### Open

- The revalidation's other findings are fixed in the next pull request, which describes each with its regression test.
  Until then their details stay in the git-ignored `.IGNORE/carry`.
- SECURITY_ATTESTATION.md has statements the code has passed, and none for #217, #220, #221, #223, #224, #226, #229,
  #230 and #231.
- FAILURE_PATTERNS 1378 to 1380, carried and not re-checked except 1380: the three lab `.env` files are still the
  owner's to restore.

### Next steps

1. Merge this pull request when its checks pass and the owner says so.
2. The second pull request: the other fixes, each with its regression test, and the attestation corrections.

### Files changed

- `go.mod`, `go.sum`, `Dockerfile.controller`, `Dockerfile.runner`, `internal/forge/externalscaffold`, the external
  Collection guide and example, the VirtualBox lab's Go downloads, changelog fragments, and `tools/monitor/test_daemon.py`.
