# Contributing to The Pleiades

## Before you start

Read [`README.md`](README.md) for what is real today and what is not. This is a
pre-1.0 project: large parts of the roadmap are declared but not yet implemented, and
contributions land against a moving DSL and catalog.

## Development workflow

Once per clone:

```bash
make doctor                                  # what this machine can verify, and how to fix each gap
make tools                                   # the pinned gosec, govulncheck and actionlint
make hooks                                   # the commit and push hooks
go install golang.org/x/tools/gopls@latest   # editor/LSP tooling; not run by CI
make lsp                                     # check that language server works on this tree
```

`make doctor` takes seconds and answers the questions that used to surface an hour into a
gate run: whether your Go toolchain is the one `go.mod` asks for, whether a Docker daemon
answers, whether the pinned scanners and hooks are installed, and which optional gates
(a real Windows host, the VirtualBox lab, pywinrm) this machine will skip. Each line that
needs attention names the command that fixes it.

`make lsp` is worth running even if you never open an editor here. The repository's
`.mcp.json` exposes `gopls mcp`, the language server's headless mode, to AI coding
assistants, which is how one answers a question about Go code with a typed query instead
of a text search. `make lsp` does a real handshake against that server and fails if gopls
is missing from `PATH`, is not speaking the protocol, or is too old to type-check the Go
version `go.mod` asks for. It takes about a second once the build cache is warm. Note that
`$(go env GOPATH)/bin` is not on the default `PATH`, and that adding it with a bare
`export` lasts only for the current shell, so put it in your shell profile.

Then, to check a change:

```bash
make ci-fast   # every package that starts no container: minutes, and needs no Docker
make ci        # everything, strictly: needs Docker, and takes a while
```

`make ci-fast` is the loop to run while you work. It is also exactly what the `fast` CI
job runs, so a pass here is a pass there. `make ci` runs everything a pull request must
pass: build, `go vet`, `gofmt` (a hard failure, not an auto-fix, so a PR is expected to
already be formatted), the whole test suite once (`make test-full`: race detector,
integration tag, coverage recorded), `gosec`, `govulncheck`, the coverage ratchet from
the numbers that run recorded, `docs-lint`, `docs-gen-check`, and a lint of the CI
workflow itself.

Every test run ends with a list of the tests it skipped and why. A test that needs Docker,
a real Windows host or a tool you do not have skips rather than fails, so read that list
before reading a green run as "everything passed".

`make test-clean-room` runs the fast tier inside a pinned Go container, as an
unprivileged user with an empty home directory and no git identity, from a fresh clone of
your last commit. It is the closest this repository gets to "does it work on someone
else's machine", and it is how a test that quietly depends on your environment is found.

Do not install `gosec`, `govulncheck` or `actionlint` by hand. `make ci` installs them itself, at the
versions pinned in the `Makefile` (`GOSEC_VERSION`, `GOVULNCHECK_VERSION`, `ACTIONLINT_VERSION`), and the CI
workflow installs them by calling the same `make tools` target. That is what makes a
local `make ci` and the CI job run byte-identical scanners, so a pass here means
something about what will happen there. Installing your own `@latest` copy defeats it:
a newer scanner than the pin will report findings CI does not, and an older one will
miss findings CI does. Bumping a pinned version is a deliberate commit against the
`Makefile`.

`make hooks` points `core.hooksPath` at the tracked [`.githooks/`](.githooks/)
directory. It is opt-in per clone because Git will not run a hook that arrived with a
fetch until you ask it to, which also means a fresh clone pushes with nothing checking
anything until you run it.

The gate is this repository's GitHub Actions checks. A change reaches `main` only by
merging a pull request, and the repository's rules require that pull request's checks to
pass first. So the usual flow is a branch, `make pr-check`, a push, `make branch-containers`
and a pull request:

```bash
make pr-check                  # what the pull request's required jobs run, for your branch's packages
git push -u origin my-branch   # the hook reads pr-check's receipt back, in about a second
make branch-containers         # your changed container packages, on GitHub's runners, at the pushed commit
gh pr create                   # its checks are the gate; merge once they are green
```

`make pr-check` leaves container packages to GitHub Actions, because a container test that
leans on the host can pass under Docker Desktop and fail on a runner's native engine. `make
branch-containers` dispatches the CI workflow's branch-containers job for the container packages
your branch changes, follows that run, and writes `.git/pleiades-branch-ci.json`. It does not
cover a container package that only imports a package you changed; the pull request's own
`containers` jobs still run every one.

`make pr-check` runs the static checks (`govulncheck` on your Mac when `tests/mac/.env` names
one), `go vet` as macOS and Windows build, each package your
branch changes in the test tier CI gives it, and the coverage floors of what it measured. Run
it on a committed, clean tree: it ends by writing a receipt naming the commit it checked, and
a dirty tree gets none. It is narrower than CI, which still tests every package.

The `pre-push` hook decides each ref by where it lands. A branch needs a `make pr-check`
receipt for its tip (a `make push-gate` or `make ci` one also counts), unless its tip is
already on the remote's `main`. The pull request's checks still decide what merges; the
receipt is there so they confirm what your machine already found rather than discover it
half an hour later. `main` is refused, since it changes only through a pull request (and
the server refuses a direct push anyway). A tag passes when its commit is already on the
remote's `main`, as your clone last fetched it.

Anything else, such as a tag on a commit `main` does not have, needs a local gate's receipt.
The hook does **not** run the gate: Git opens its connection to the remote before calling
the hook, so a suite that takes minutes in there kills the push with SIGPIPE and no output
at all while printing "all checks passed". So that gate is a separate step you run on your
own schedule, and it leaves a receipt naming the commit it verified:

```bash
make push-gate     # or make ci, which is stricter; about an hour, and needs Docker up
git push           # the hook reads the receipt back, in about a second
```

A receipt is only written from a clean tree, and only if HEAD did not move while the gate
ran, so what was verified and what you are pushing are the same commit. The hook checks
each such ref's tip: the gated commit, an annotated tag pointing at it, a ref created or
fast-forwarded onto a commit already inside its history, or a push that only deletes refs.
Anything else is refused, naming the reason and the command that fixes it, and a receipt
expires after a day because `govulncheck` reads a live advisory database. Skip a single
push with `git push --no-verify`.

Do not read a local pass as a CI pass, in either direction. `govulncheck` queries a live
vulnerability database, so a newly published advisory can turn a commit red hours after it
passed here; the version pin closes the gap under this project's control and does not
pretend to eliminate it. In the other direction, the pull-request jobs tolerate a failure
that passes when re-run alone, as `make push-gate` does, while `make ci` and the nightly
job do not.

### What CI runs

Every job calls a `make` target, so you can run exactly what a job ran:

| Job | Target | What it proves |
| --- | --- | --- |
| `ci` | `make ci-remote` | build, vet, format, scanners, generated files, on Linux, macOS and Windows |
| `fast` | `make ci-fast` | every container-free package, and each three times over, on Linux |
| `fast-macos` | `make ci-fast` | the same on macOS; advisory until it has passed once |
| `containers` | `make ci-containers SHARD=k/6` | the container packages, in six shards, `tests/e2e` divided among them test by test |
| `coverage` | `make coverage-measured` | the coverage ratchet, from the numbers the jobs above recorded; it fails, rather than being skipped, when any of them failed |
| `branch-plan` | `make ci-branch-plan` | on a dispatch with `packages` only: those are container packages, and how many shards they fill |
| `branch-containers` | `PACKAGES=... make ci-containers SHARD=k/n` | on a dispatch with `packages` only: those packages alone, before a pull request |
| `nightly` | `make test-full` | the whole suite, strictly, with nothing re-run |
| `vulns` | `make govulncheck` | no known vulnerability is reachable, re-asked on the schedule because an advisory lands without any code changing |

When a `tests/e2e` test fails, the `containers` job uploads every line its Controller and
Runner printed, masked, as the `test-logs-containers-<shard>` artifact, since the job log
quotes only a failure's end. To keep those files from a local run, point
`PLEIADES_TEST_ARTIFACTS` at a directory.

A test that downloads a pinned file (`internal/testsupport`'s `pins.go`, fetched by
`testsupport.Download`) checks its SHA-256 on every use and keeps the file in the directory
`PLEIADES_TEST_DOWNLOADS` names, which must be an absolute path. CI sets it to a directory
it caches. When it is unset, a local run writes the file under your user cache directory
(`pleiades-test-downloads` in `os.UserCacheDir()`, `~/.cache` on Linux) and reuses it, so a
run fetches each file once. A file that is neither cached nor fetchable skips as
`needs <what>`, and fails when `PLEIADES_TEST_REQUIRE` names it. That variable lists needs
by name, and a name no test uses (a typo) fails the run at its first `Require`; a new need's
name goes in `internal/testsupport/need`'s `Names`.

The jobs that start containers get their images through `.github/actions/test-images`:
from a cache when it has them, and otherwise from Google's public copy of Docker Hub
(`mirror.gcr.io`, with no login), then Docker Hub itself. A maintainer can set a read-only
`DOCKERHUB_TOKEN` (and `DOCKERHUB_USERNAME`) secret to raise Docker Hub's pull limit; a
pull request from a fork runs without it. No job runs
LocalStack: it needs an auth token the hosted jobs do not carry, so the AWS tests that
need it skip there as `needs localstack`, the `coverage` job holds their packages to the
lower floors `coverage-floor.json` lists under `without`, and a developer with a token
runs them with `make ci`.

### Coverage

`coverage-floor.json` is a ratchet, not a flat threshold: no package may drop below
its recorded floor, and 90% is the target for new and touched code, but the whole
repository is not held to 90% on day one. A package with no recorded floor is reported
as new, not failed. See `coverage-floor.json`'s own header for the full policy.

A test that needs something a machine may lack should stop through
`internal/testsupport`'s `Require` (or a helper built on it, such as `LocalStackToken`),
not a bare `t.Skip`. Its skip then names the need (`needs localstack: ...`), and when that
package's coverage falls below its floor in a run that lacked the need, the floor check
holds it to the lower floor `coverage-floor.json` lists for that need under `without`. With
none there, the check names the floor as unchecked instead of failing a change that never
touched it, so add one. `PLEIADES_TEST_REQUIRE` makes a need mandatory for a run.

A test container is ready when it answers through its mapped host port, not when it logs
that it started: wait for the log line and then `testsupport.ForGreeting` (`SSHGreeting` for
an SSH server), or `wait.ForHTTP` for an HTTP one. A log line is said inside the container,
before Docker may be forwarding the port, and a test whose first call does not retry fails in
that gap.

### Security findings

`gosec-waivers.json` accepts a finding only with an individually written reason, never
a blanket rule or directory exclusion. A genuinely new finding anywhere in the module
still fails the build.

### Documentation

A handful of directories in this repository hold internal specification and agent
material and are gitignored on purpose: they never ship in a checkout a real user
receives. `docs-lint` fails the build if a citation into one of them appears anywhere
a user could see it: `docs/`, the CLI's own `--help` text, a scaffolded project file,
root-level Markdown, or the packages the documentation generator reads. A citation
into a file that never ships sends a real reader somewhere they cannot follow; see
`tools/docs-lint`'s own doc comment for the exact list.

If your change adds or changes a Collection method, a runbook key, a CLI flag, a
config variable, an API route, a capability, a device type, or a sync plugin, update
the relevant page under `docs/` in the same PR. This project's internal roadmap tracks
a documentation update as a standing, per-change obligation, not an afterthought.

### Generated code

Everything under `internal/catalog/` and `internal/inventory/devices/{windows,aws}/`
is generated by `tools/gencatalog` from `internal/forge/catalogdata`, driven through
the real `pleiades forge` CLI, never hand-edited. If generated output looks wrong, fix
the data in `internal/forge/catalogdata` or the template in
`internal/forge/collectionscaffold`/`devicescaffold`, not the generated file itself.

### Schema changes

The controller's schema comes from `internal/ent/schema`. After changing it, run
`go generate ./internal/ent`, then generate a migration for EACH dialect:

```bash
go run internal/ent/migrate/gen/main.go sqlite   <name>
go run internal/ent/migrate/gen/main.go postgres <name>   # starts a throwaway container
```

A migration must *expand* the schema: add tables, columns that may be empty or have a
default, and indexes that are not unique. The build before it then keeps working
against the schema it leaves, which is what lets old controllers keep serving during
a rolling upgrade and lets a controller be rolled back.

A migration that removes or narrows something (drops a table or column, changes a
type, adds or removes NOT NULL, changes a foreign key's delete action, adds a unique
index over existing columns, adds a trigger or function) is a *contract*. Declare it
in `internal/ent/migrate/compat.go`, for both dialects, with the oldest migration
whose build can still serve after it and a sentence saying what the build before it
would do wrong. Better still, split it: expand in one release, stop using the old
shape, and contract in a later one.

Three tests hold you to this:

- `TestEveryMigrationIsClassifiedAsDeclared` migrates each dialect one migration at a
  time and fails when a migration contracts without a declaration, or is declared a
  contract and changes nothing.
- `TestANewContractNeedsTheGuard` fails the first time a new contract is declared: a
  contract also needs the apply-time guard that refuses to run it while an older
  controller is still alive, and that guard is built with the first real contract.
- The upgrade gate in `tests/e2e/upgrade_binary_gate_test.go` runs the previous
  build's controller against your migrated database and makes it do its ordinary
  work.

What none of them can see is reviewed by hand: a column whose meaning changes while its
shape does not (declare it with `semantic` set), the shape of messages on the broker,
and a new value in a field stored as text. A new table's foreign key onto an existing
table should be `ON DELETE CASCADE` or `SET NULL`, or an older build deleting the
parent can be refused.

### Code style

- No em-dashes, in code, comments, or documentation.
- American English spelling.
- Every exported (and most unexported) function, type, and package gets a Google-style
  doc comment explaining the non-obvious "why," not just restating the name.
- Error messages are lowercase, no trailing punctuation.
- Table-driven tests for anything with more than one input/output pair.

## Licensing

All new source files must be compatible with GPLv3. Apache 2.0 dependencies are fine;
proprietary or more restrictive licenses are not.

## Reporting a security issue

See [`SECURITY.md`](SECURITY.md). Do not open a public issue for a vulnerability.
