.PHONY: resources-record up up-plan setup setup-env-check down backup restore decom build devtools vet fmt fmt-fix tidy-check test test-race test-no-docker test-repeat test-integration gosec gosec-platforms govulncheck govulncheck-platforms arch coverage docs-lint docs-gen-check schema-compat helm-lint templ-gen templ-gen-check tools hooks lsp commitgate sweep sweep-dry sweep-timer sweep-timer-off dev-cert ui-dev ui-stop break-glass image-tools image-scan ci ci-remote push-gate test-full push-gate-full coverage-measured ci-fast ci-containers ci-repeats pr-check pr-check-vet cover-changed mac-check bsd-check win-check ci-images ci-branch-plan branch-containers workflow-lint monitor-test doctor test-clean-room release release-notes release-dry-run release-fips release-fips-dry-run

# Every go command a recipe runs, and every one the programs it starts run
# (tools/testgate, the scanners' builds), uses the release go.mod's
# toolchain line names: the one CI installs (.github/actions/setup-go).
# A $(shell ...) at parse time does not see an exported variable before GNU
# make 4.4 (Ubuntu 24.04 ships 4.3, macOS 3.81), so a parse-time value that
# depends on the release reads GO_TOOLCHAIN instead of asking go.
# GOTOOLCHAIN=auto never switches DOWN, so a machine whose own Go was newer
# built, tested and scanned with another Go than CI did, and a scanner one
# release built could not read the other's export data: gosec skipped 1,345
# packages and read the findings it lost as stale waivers (2026-11-08). The
# release is fetched into the module cache on first use. A single run that
# wants another passes GOTOOLCHAIN=... on the make command line, which wins
# over this assignment. A carriage return is dropped as the CI action drops
# it (a checkout with core.autocrlf), and with no toolchain line go.mod's go
# line governs, through auto. The parse-time go env below runs the machine's
# own Go (make before 4.4 exports nothing to it), whose GOBIN and GOPATH are
# the release's; the first recipe that runs go is the first to fetch the
# release, and on a machine without it or a network, that recipe fails.
GO_TOOLCHAIN := $(shell sed -n 's/^toolchain //p' go.mod | tr -d '\r')
export GOTOOLCHAIN := $(or $(GO_TOOLCHAIN),auto)

# GOBIN's tools (gopls, golangci-lint, gosec, govulncheck) live under
# $(go env GOPATH)/bin, which is not guaranteed to be on PATH for every
# invoking shell (AGENTS.md's own IDE & LSP Tooling section documents
# this exact gap). Prepending it here means `make ci` works the same way
# regardless of whether the invoking shell's profile was set up for it.
#
# go install writes to GOBIN when it is set, so that directory, not
# GOPATH/bin, is the one that must come first: otherwise ensure-tool would
# install a fresh build where PATH never finds it and run a stale one.
export PATH := $(or $(shell go env GOBIN),$(shell go env GOPATH)/bin):$(PATH)

# Pinned versions of the two external scanners `make ci` shells out to,
# and the single place either version is written down: the CI workflow
# installs them by calling `make tools` rather than naming a version of
# its own, so there is no second copy to drift.
#
# They are pinned, rather than tracking @latest as the workflow used to,
# because @latest made CI non-reproducible in both directions. A new
# gosec release could turn CI red on a commit that changed nothing about
# this repository, and a developer whose own binary was older would pass
# locally on exactly the code CI rejected -- which is not hypothetical:
# the pin below was introduced while local gosec was v2.26.1 and CI was
# resolving @latest to v2.28.0, two minor versions of rule changes apart.
# Bumping either version is now a deliberate commit whose diff shows
# which findings the bump introduced.
#
# Note this pins the govulncheck *scanner*, not the vulnerability
# database: that is fetched from https://vuln.go.dev at run time, by
# design, so a newly published advisory against a dependency still fails
# CI the day it lands. That is the intended behavior, and it is not a
# local/CI divergence, since both sides query the same database.
# The module path, read from go.mod rather than written down a second
# time, so `make lsp` below cannot check for a module name this repository
# no longer has.
MODULE_PATH := $(shell awk '/^module /{print $$2}' go.mod)

# How long `make lsp` holds the MCP server's stdin open waiting for a
# reply. gopls has to load and type-check the whole workspace before it
# can answer go_workspace, which is cold-cache work on a first run; the
# handshake closes stdin the moment the module path shows up in the
# reply, so this is a ceiling on a broken setup rather than a cost a
# working one pays.
LSP_HANDSHAKE_SECONDS ?= 45

# v2.30.0 is the first that reads Go 1.27's export data: v2.28.0, even
# rebuilt with go1.27, skips every package importing a module (2026-11-08).
GOSEC_VERSION       ?= v2.30.0
GOVULNCHECK_VERSION ?= v1.6.0

# actionlint checks .github/workflows before they are pushed, because a
# workflow error is otherwise found only when GitHub runs it (Phase 118).
# Pinned and installed exactly like the two scanners above.
ACTIONLINT_VERSION  ?= v1.7.12

# The container image scanner, pinned the same way and installed by a
# SEPARATE target: see image-scan below for why it is not part of ci.
# Unlike the two above, trivy's own --version reports "dev" when built by
# `go install`, so ensure-tool's `go version -m` reading is what makes this
# pin checkable at all.
TRIVY_VERSION       ?= v0.58.2

# ensure-tool installs $(2)@$(3) as command $(1), but only when what is
# already on PATH is not already exactly that version, which keeps a
# repeat `make ci` fast and lets it run with no network once the tools
# are in place.
#
# The version comes from `go version -m`, which reads the module version
# the Go toolchain embeds into every binary it builds, rather than from
# the tool's own --version flag: gosec stamps its own version string with
# release-time ldflags that `go install` does not apply, so a
# `go install`ed gosec reports "dev" regardless of which tag it was
# actually built from, and would reinstall itself on every single run.
#
# The Go release that built the tool must also be this toolchain's: a
# scanner built by an older Go cannot decode the export data a newer go
# list writes, and gosec then skips those packages rather than failing
# (2026-11-08). `go version <binary>` prints "<path>: <release>", a
# GOEXPERIMENT build adding a word (X:nojsonv2): the release is the first word
# after the last ": ", so a path holding a space (a Windows profile) or a
# colon is read whole.
define ensure-tool
	have="$$(go version -m "$$(command -v $(1) 2>/dev/null)" 2>/dev/null | awk '$$1=="mod"{print $$3; exit}')"; \
	built="$$(go version "$$(command -v $(1) 2>/dev/null)" 2>/dev/null | awk -F': ' '{split($$NF, w, " "); print w[1]}')"; \
	want="$$(go env GOVERSION)"; \
	if [ "$$have" != "$(3)" ] || [ "$$built" != "$$want" ]; then \
		echo "tools: installing $(1) $(3) with $$want (found: $${have:-none}, built with $${built:-none})"; \
		go install $(2)@$(3); \
	fi
endef

# tools brings this machine's scanners to the pinned versions above. It
# is a prerequisite of the two targets that use them, so a local `make
# ci` cannot silently check with a different scanner than CI does.
tools:
	@$(call ensure-tool,gosec,github.com/securego/gosec/v2/cmd/gosec,$(GOSEC_VERSION))
	@$(call ensure-tool,govulncheck,golang.org/x/vuln/cmd/govulncheck,$(GOVULNCHECK_VERSION))
	@$(call ensure-tool,actionlint,github.com/rhysd/actionlint/cmd/actionlint,$(ACTIONLINT_VERSION))

# image-tools is separate from tools above because image-scan is separate
# from ci: nothing in ci builds an image, so nothing in ci has an image to
# scan, and making every `make ci` install a scanner it cannot use would be
# a cost with no return.
image-tools:
	@$(call ensure-tool,trivy,github.com/aquasecurity/trivy/cmd/trivy,$(TRIVY_VERSION))

# lsp proves this machine's Go language server is usable by an agent
# rather than merely installed, which are different claims. It is the
# check behind this file's LSP over grep mandate: an agent that cannot
# reach gopls falls back to grep, and a grep derived claim about Go
# semantics is a guess.
#
# What it checks, in the order a failure would bite:
#
#   1. gopls resolves on PATH. The export at the top of this file puts
#      $(go env GOPATH)/bin there for make, but Claude Code spawns an MCP
#      server from its own shell, so PATH has to be set persistently for
#      the agent too (see this file's IDE & LSP Tooling section).
#   2. gopls speaks MCP. `gopls mcp` is the headless server .mcp.json
#      wires in, and it is what turns one grep over the tree into one
#      typed query.
#   3. gopls loads THIS module. The handshake ends with a real
#      go_workspace call and greps the answer for the module path, which
#      is the only one of the three a version string cannot fake: a gopls
#      too old for go.mod's toolchain prints its version happily and then
#      type-checks nothing.
#
# Deliberately not part of ci: CI never invokes gopls, and gopls is the
# one tool here that is not pinned for exactly that reason (see tools).
lsp:
	@command -v gopls >/dev/null 2>&1 || { echo "lsp: gopls is not on PATH. Install it with: go install golang.org/x/tools/gopls@latest"; exit 1; }
	@gopls version | head -1
	@out="$$(mktemp)"; \
	trap 'rm -f "$$out"' EXIT INT TERM; \
	{ printf '%s\n' \
		'{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"make-lsp","version":"0"}}}' \
		'{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}' \
		'{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"go_workspace","arguments":{}}}'; \
		i=0; \
		while [ "$$i" -lt "$(LSP_HANDSHAKE_SECONDS)" ] && ! grep -qF '$(MODULE_PATH)' "$$out" 2>/dev/null; do \
			sleep 1; i=$$((i+1)); \
		done; } \
		| gopls mcp >"$$out" 2>/dev/null; \
	grep -qF '$(MODULE_PATH)' "$$out" \
		|| { echo "lsp: gopls answered no go_workspace for $(MODULE_PATH) within $(LSP_HANDSHAKE_SECONDS)s. The server is installed but not working on this tree: run 'gopls check ./cmd/pleiades/main.go' for the real error, and confirm gopls is new enough for go.mod's Go version."; exit 1; }
	@echo "lsp: gopls mcp answers go_workspace for $(MODULE_PATH); the agent's LSP tooling is live"

# hooks points this clone's Git hooks at the tracked .githooks directory,
# enabling all three of them at once:
#
#   pre-commit   tools/commitgate over the staged content (well under a
#                second: no build, no tests, index only)
#   commit-msg   tools/commitgate over the commit message
#   pre-push     tools/gatereceipt verify, which reads back the receipt
#                `make pr-check` (for a branch), `make push-gate` or
#                `make ci` left behind. It does NOT
#                run the gate: git opens its connection to the remote
#                before calling the hook, so a twenty minute suite in here
#                kills the push with SIGPIPE and no output at all (see
#                .githooks/pre-push's own comment, and gatereceipt's)
#
# so a rule AGENTS.md states lands at the moment it is broken rather than
# three commits later, and a failing gate lands here instead of on a
# pushed branch. This is deliberately opt-in per clone rather than
# automatic: Git never executes a hook that arrived with a fetch until the
# person who cloned the repository asks it to, and core.hooksPath is local
# config, not a tracked file. Run it once per clone; see each hook for
# what it does and how to skip it.
hooks:
	git config core.hooksPath .githooks
	@echo "hooks: 'git commit' now runs .githooks/pre-commit and .githooks/commit-msg (make commitgate), and 'git push' now checks the receipt that 'make push-gate' or 'make ci' wrote (it does NOT run the gate); skip a single one with --no-verify"

# commitgate runs the commit-time gate by hand, against whatever is
# staged right now. The pre-commit hook runs exactly this, so it is the
# way to see what a commit would be told before making one.
commitgate:
	go run ./tools/commitgate

# sweep removes stale build output this working tree no longer needs: the
# static binaries every cmd/ composition root and tools/gendocs link, plus
# leftover .log/.test/.out files. Roughly 300 MB accumulates here after a
# full `make ci`, and `make build` regenerates all of it.
#
# Nothing is removed unless `git check-ignore` confirms it is ignored, and
# directories are skipped outright, so the gitignored internal document
# trees (.AGENTS/, .DESIGN/, .IGNORE/, .SPECIFICATION/) cannot be caught by
# it. Default age threshold is 7 days, so today's binary is left alone.
sweep:
	go run ./tools/sweep

# sweep-dry reports what sweep would remove and removes nothing. Run this
# first if you have never run the sweep on this checkout.
sweep-dry:
	go run ./tools/sweep -dry-run

# sweep-timer installs a systemd user timer that runs the sweep weekly.
# This WSL distro boots systemd (/etc/wsl.conf sets systemd=true), so a
# user timer is the mechanism that actually fires here. `loginctl
# enable-linger` is what lets it run when no shell is open.
sweep-timer:
	go run ./tools/sweep -install-timer

# sweep-timer-off stops and removes the weekly timer.
sweep-timer-off:
	go run ./tools/sweep -remove-timer

build:
	go build ./...

# devtools compiles the repo-local developer commands (tools/devcert,
# tools/uidev), which the default build cannot see.
#
# They carry `//go:build devtools` so they stay out of `go build ./...`,
# out of the shipped binaries and out of gosec's judgement of shipped
# server code. The tag used to be `ignore`, and the difference is not
# cosmetic: nothing at all compiled them, so a break in `make dev-cert` or
# `make ui-dev` stayed invisible until a human ran it and hit a compile
# error in a file no gate had ever looked at. Building AND vetting them
# here costs a second and closes that. How they are invoked does not
# change: `go run` on an explicitly named file ignores build constraints.
# Three passes, and the third is here for the same reason vet below runs
# twice: `go test` respects build tags, so a _test.go file behind the
# devtools tag is never compiled, never run and never reported by any other
# target in this file. tools/breakglass is the first devtools package with
# tests, and without this line its tests would have been written, would have
# passed locally, and would have been invisible to the gate that decides
# whether a change lands. Seven seconds, most of it tools/gencatalog, which
# test-race pays for separately and unavoidably.
devtools:
	go build -tags devtools ./tools/...
	go vet -tags devtools ./tools/...
	go test -tags devtools ./tools/...

# Two passes, because go vet respects build tags: without the second one
# the integration-tagged files (the largest tests in this repository)
# would never be vetted at all.
vet:
	go vet ./...
	go vet -tags integration ./...

# gofmt -l as a hard failure: any output at all (a file gofmt would
# reformat) fails the target, per the Phase 0 CI harness item's explicit
# requirement. Excludes .claude/, which can hold other agents' git
# worktrees (full nested checkouts of this repo, each with its own
# untracked, possibly unformatted state) that are not part of this
# module's source tree.
fmt:
	@unformatted="$$(gofmt -l $$(find . -name '*.go' -not -path './.claude/*' -not -path './.git/*'))"; \
	if [ -n "$$unformatted" ]; then \
		echo "gofmt would reformat:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

# Convenience target for actually fixing what `make fmt` catches, not
# part of the ci target (ci must fail on unformatted code, never fix it
# silently out from under the change under review).
fmt-fix:
	gofmt -w $$(find . -name '*.go' -not -path './.claude/*' -not -path './.git/*')

# GO_TEST_TIMEOUT replaces `go test`'s 10-minute per-package default,
# which is not enough headroom once container startup timeouts are
# explicit (internal/testsupport's ContainerStartupTimeout /
# SSHDStartupTimeout). The two are coupled: internal/lock starts seven
# containers in a single package, so a package where every start timed
# out needs 7 x 2 minutes to surface the real "container failed to start"
# error. If the package timeout fired first it would replace that clear
# message with a goroutine-dump panic saying nothing about Docker, which
# is the failure mode this value exists to prevent, not merely a slower
# one. 30m covers that worst case with room for the tests themselves,
# while still bounding a genuinely hung run. The slowest package today is
# tests/e2e, at 1099 seconds under test-integration on 2026-09-22 once the
# upgrade gates (a kind cluster upgraded twice, a compose stack upgraded
# and rolled back, the previous release's binary run beside this one) were
# added. That was 92% of the 20m this used to be, and a package timeout
# panics without running any test's cleanup, which strands a kind cluster
# and a compose stack. The slowest package before them was
# internal/event at roughly six minutes, most of which is one deliberate
# sleep: Phase 96a's release gate severs a real broker for 150 seconds,
# because the defect it guards (a connection that gave up for good at
# 2m3s) cannot be reproduced by any shorter outage. The 5-second severance
# in the older chaos test in the same package is why that test passed for
# the whole time the bug existed.
#
# tools/coverage-check runs its own `go test ./...` and passes the same
# value from a constant of its own, rather than reading this one out of
# the environment, which would make an exec.Command argument
# caller-controlled for no benefit. Its TestGoTestTimeoutMatchesMakefile
# asserts the two agree, so changing this line alone fails the build
# rather than silently leaving the two runs bounded differently.
GO_TEST_TIMEOUT ?= 30m

test:
	go test -timeout $(GO_TEST_TIMEOUT) ./...

# DOCKER_TEST_PARALLELISM is how many container-provisioning packages
# `go test` may run at once. It is the fix for the condition
# FAILURE_PATTERNS.md #61 describes and flaky-packages.json tolerates:
# the failing package changes between runs, and every one of them
# provisions real containers.
#
# `go test` defaults -p to GOMAXPROCS, which is 20 on this project's own
# development host, and DOCKER_DEPENDENT_PACKAGES below names 51
# packages. So the default asks one Docker daemon to build, start, port
# map and health check the containers of twenty packages simultaneously,
# on top of a Ryuk reaper per package. Two consecutive full `make ci`
# runs on 2026-09-13 failed that way in seven different packages between
# them, and the failures were the daemon's own, not any test's: a
# `containers/<id>/json` inspect call exceeding its deadline after 553
# retries, a published port answering with connection refused, a NATS
# container never reachable on its mapped port.
#
# One, not a tuned number. The serial case is the only value justified
# without measuring this specific machine, and a number chosen to be
# just fast enough on the host that chose it is a number that saturates
# a smaller one. It costs wall clock and buys a gate that can pass:
# these packages now take the sum of their runtimes rather than the max,
# which is minutes, against a gate that could not go green at all.
# Raising it is a real decision to make with measurements, which is why
# it is an overridable variable rather than a literal in three recipes.
DOCKER_TEST_PARALLELISM ?= 1

# test-race is the -race pass over everything, split in two so the
# packages that provision containers do not run on top of each other.
# Both halves always run and the worst exit status wins, so one group's
# failure never hides the other's: a fail-fast && would report the fast
# packages and say nothing about the slow ones, which are the ones this
# split exists for.
#
# Both lists are built from one `go list` of the pattern this target
# would otherwise have passed straight to `go test`, and the container
# half is its INTERSECTION with DOCKER_DEPENDENT_PACKAGES rather than
# that list itself. Naming a package explicitly is not the same as
# matching it with ./...: `go test ./...` silently passes over a package
# whose build constraints exclude every file, while naming it is a hard
# "build constraints exclude all Go files ... [setup failed]". Two of
# the packages in the list are exactly that under these tags,
# tests/e2e (integration) and internal/ent/migrate/gen, so the
# intersection is what keeps this split from changing which packages the
# target covers.
test-race:
	@all="$$(go list ./...)"; \
	rest="$$all"; \
	docker=""; \
	for pkg in $(DOCKER_DEPENDENT_PACKAGES); do \
		if echo "$$all" | grep -q "^$$pkg$$"; then docker="$$docker $$pkg"; fi; \
		rest="$$(echo "$$rest" | grep -v "^$$pkg$$")"; \
	done; \
	status=0; \
	echo "test-race: $$(echo "$$rest" | wc -w) packages in parallel"; \
	go test -race -timeout $(GO_TEST_TIMEOUT) $$rest || status=1; \
	if [ -n "$$docker" ]; then \
		echo "test-race: $$(echo "$$docker" | wc -w) container packages, $(DOCKER_TEST_PARALLELISM) at a time"; \
		go test -race -p $(DOCKER_TEST_PARALLELISM) -timeout $(GO_TEST_TIMEOUT) $$docker || status=1; \
	fi; \
	exit $$status

# DOCKER_DEPENDENT_PACKAGES is every package whose tests start a real,
# ephemeral Docker container (NATS, sshd, LocalStack, Postgres, k3s),
# directly or through a helper, as tools/internal/flakegate's
# TestEveryContainerPackageIsListed reads it from the source rather than
# assumed or guessed from directory names. It was written for Phase 72's
# CI matrix, whose macOS and Windows legs run on GitHub runners that ship
# no Docker daemon. Its readers now are SPLIT_PACKAGES, which keeps these
# packages out of the fast tier (`make ci-fast`, CI's fast and fast-macos
# jobs) and gives them to `make ci-containers`, and the two targets below
# (test-no-docker, test-repeat).
#
# This is a named list, not a glob or a directory-name pattern, on
# purpose: a fragile pattern (skip anything under a path containing
# "container", say) can silently stop covering a package it was never
# meant to exclude, or silently start excluding a new package that
# never needed to be. A named list fails the opposite, safer way. A new
# container-backed test added later and not added here FAILS LOUDLY on
# the non-Docker legs (a real, visible CI failure demanding this list be
# updated) rather than silently never running there at all.
#
# That loud failure used to arrive twenty minutes into a gate, as a
# container that never became ready under test-repeat's load (it is how
# internal/keyregistry was found missing). tools/internal/flakegate's
# TestEveryContainerPackageIsListed now fails at unit-test speed instead.
#
# The guard follows each test file's calls through every function in the
# module, so a package starting its container through a helper counts:
# pkg/sftpxfer and pkg/scpxfer start sshd through testsupport.StartSSHD,
# and pkg/kubeapi starts k3s through testsupport.StartK3s, without
# importing testcontainers-go themselves. Its first version read direct
# imports only, which is how pkg/kubeapi reached CI unlisted and lost a
# k3s start to the fast tier's load. A package whose tests run only a
# one-shot `docker run` or `docker build` may stay out of this list when
# the guard's oneShotContainerPackages names it with a reason;
# internal/engine and internal/forge/playbook do, so their other tests
# keep running on the macOS job.
DOCKER_DEPENDENT_PACKAGES := \
	github.com/Subject-Void-LLC/the-pleiades/cmd/controller \
	github.com/Subject-Void-LLC/the-pleiades/cmd/pleiades \
	github.com/Subject-Void-LLC/the-pleiades/cmd/runner \
	github.com/Subject-Void-LLC/the-pleiades/internal/adapters/legacy \
	github.com/Subject-Void-LLC/the-pleiades/internal/adapters/native \
	github.com/Subject-Void-LLC/the-pleiades/internal/archtest \
	github.com/Subject-Void-LLC/the-pleiades/internal/backup \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/cloud/aws/ec2 \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/cloud/aws/s3 \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/container \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/container/engine \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/container/image \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/container/network \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/container/registry \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/container/volume \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/db/pg \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/facts/live \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/file \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/net \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/net/batfish \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/net/frr \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/net/linux \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/net/netconf \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/net/ovs \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/net/yang \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/scan \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/virt/clab \
	github.com/Subject-Void-LLC/the-pleiades/internal/catalog/wait \
	github.com/Subject-Void-LLC/the-pleiades/internal/credstore/locktest \
	github.com/Subject-Void-LLC/the-pleiades/internal/credstore/resolve \
	github.com/Subject-Void-LLC/the-pleiades/internal/election \
	github.com/Subject-Void-LLC/the-pleiades/internal/ent \
	github.com/Subject-Void-LLC/the-pleiades/internal/ent/migrate \
	github.com/Subject-Void-LLC/the-pleiades/internal/ent/migrate/gen \
	github.com/Subject-Void-LLC/the-pleiades/internal/event \
	github.com/Subject-Void-LLC/the-pleiades/internal/facts/entstore \
	github.com/Subject-Void-LLC/the-pleiades/internal/inventory/onboard \
	github.com/Subject-Void-LLC/the-pleiades/internal/inventory/plugins \
	github.com/Subject-Void-LLC/the-pleiades/internal/inventory/plugins/aws \
	github.com/Subject-Void-LLC/the-pleiades/internal/keyregistry \
	github.com/Subject-Void-LLC/the-pleiades/internal/lock \
	github.com/Subject-Void-LLC/the-pleiades/internal/meshid \
	github.com/Subject-Void-LLC/the-pleiades/internal/runner \
	github.com/Subject-Void-LLC/the-pleiades/internal/storage/rowlocktest \
	github.com/Subject-Void-LLC/the-pleiades/internal/testsupport \
	github.com/Subject-Void-LLC/the-pleiades/internal/topology \
	github.com/Subject-Void-LLC/the-pleiades/internal/transport/ssh \
	github.com/Subject-Void-LLC/the-pleiades/internal/transport/telnet \
	github.com/Subject-Void-LLC/the-pleiades/pkg/awscloud \
	github.com/Subject-Void-LLC/the-pleiades/pkg/batfish \
	github.com/Subject-Void-LLC/the-pleiades/pkg/containerengine \
	github.com/Subject-Void-LLC/the-pleiades/pkg/gnmi/gnmilive \
	github.com/Subject-Void-LLC/the-pleiades/pkg/gns3 \
	github.com/Subject-Void-LLC/the-pleiades/pkg/iso9660 \
	github.com/Subject-Void-LLC/the-pleiades/pkg/kubeapi \
	github.com/Subject-Void-LLC/the-pleiades/pkg/netconf \
	github.com/Subject-Void-LLC/the-pleiades/pkg/pgclient \
	github.com/Subject-Void-LLC/the-pleiades/pkg/restconf/restconflive \
	github.com/Subject-Void-LLC/the-pleiades/pkg/scpxfer \
	github.com/Subject-Void-LLC/the-pleiades/pkg/sftpxfer \
	github.com/Subject-Void-LLC/the-pleiades/pkg/snmp/snmplive \
	github.com/Subject-Void-LLC/the-pleiades/tests/e2e

# Every testgate pass over these (and over the container-free ones) is
# bounded by what its machine has, wherever it runs (tools/internal/headroom):
# its -p lowered to what the free memory fits, the run refused on a disk
# under 4 GB, and stopped before the machine runs out.

# test-no-docker runs every package NOT in DOCKER_DEPENDENT_PACKAGES, so
# it proves those packages genuinely execute on the machine running it
# rather than merely compiling. It is real conformance evidence where it
# runs (pkg/remoteexec's own suite uses an in-process, real-TCP,
# real-SSH-protocol fake server, no Docker required, so it is not a unit
# test in disguise); the packages it excludes are the ones whose evidence
# needs a Docker daemon, per test-race.
#
# The CI matrix's macOS leg used to run this target, and no longer does:
# that workflow builds and vets on macOS and Windows and runs no tests at
# all (see ci-remote below). So this is now a target for a developer on a
# machine without a working Docker daemon, and for test-repeat below,
# which reuses its exclusion list. Nothing runs it automatically.
test-no-docker:
	@packages="$$(go list ./...)"; \
	for pkg in $(DOCKER_DEPENDENT_PACKAGES); do \
		packages="$$(echo "$$packages" | grep -v "^$$pkg$$")"; \
	done; \
	go test -race -timeout $(GO_TEST_TIMEOUT) $$packages

# test-repeat is the gate against a test that only passes the first time
# it runs in a process. `go test` defaults to -count=1, so every other
# target in this file, and therefore all of CI, has always measured
# exactly one iteration of each test -- which meant a test that registered
# into a process-wide table and never removed the entry passed forever.
# Nine packages were in that state simultaneously when this target was
# written, twenty-four tests across them, two failing as outright panics
# rather than as errors.
#
# -count=3, not 2, and the third iteration is not padding. Two catches a
# test that leaves an entry behind, because the second iteration collides
# with the first. It does NOT catch state that accumulates toward a
# THRESHOLD rather than colliding on first repeat: pkg/remoteexec memoizes
# one Runner per Options for the life of the process, its breaker counts
# consecutive failures with no window and no decay, and one Ping spends
# three attempts against a threshold of five -- so a test whose subject is
# a dial failure passes at -count=1 and -count=2 and fails from -count=3,
# when the error stops naming the dial failure and says "circuit open".
# A gate set at 2 would have been green on a defect this very change had
# to fix, which is the argument for 3 and also the argument against
# reading any particular number as sufficient.
#
# It reuses test-no-docker's package filter rather than declaring a second
# one, for the reason DOCKER_DEPENDENT_PACKAGES' own comment gives: a
# second copy of an exclusion list drifts from the first and nobody
# notices. Container-backed packages are excluded on purpose -- running
# real NATS, sshd and LocalStack containers three times buys noise, not
# evidence, and those are precisely the packages flaky-packages.json
# already documents as timing-sensitive under load.
#
# It runs through tools/testgate -repeat 3 -strict: strict in every gate,
# re-running nothing, because no package flaky-packages.json names is inside
# the filter above, so nothing here is expected to lose a race. That is a
# claim about two lists nothing else connects, so it is asserted by
# tools/internal/flakegate's TestEveryFlakyPackageIsExcludedFromTestRepeat
# rather than trusted to stay true. testgate rather than a bare `go test`
# so a failure is written to a CI job's summary with its output, masked:
# on GitHub the job's log needs admin rights to read, and a bare go test
# failure appeared nowhere else.
#
# No -race, deliberately. The one pass already covers that axis at
# -count=1 over the same code, and the defect class this target exists for
# (process-wide state surviving a test) is not a data race and is not
# made more visible by the detector, only slower.
#
# Cost, measured rather than estimated: 115s against 90s for the same 187
# packages at -count=1. The build is shared, so only the test bodies run
# twice.
test-repeat:
	@packages="$$(go list ./...)"; \
	for pkg in $(DOCKER_DEPENDENT_PACKAGES); do \
		packages="$$(echo "$$packages" | grep -v "^$$pkg$$")"; \
	done; \
	go run ./tools/testgate -repeat 3 -strict $(FAST_SHARD_FLAG) $$packages

# test-integration runs everything behind the `integration` build tag:
# the Grand Integration Test (the real controller and runner binaries
# against real Postgres and NATS containers) and internal/ent's
# migration-parity check. AGENTS.md requires integration tests to carry
# the tag and run separately, and nothing else in this Makefile passes
# -tags, so without this target they would never run at all.
#
# -race because that is the build `ci` judges everywhere else, and
# because tests/e2e's own raceTimeScale constants are keyed on it.
#
# -count=1 is not belt and braces. tests/e2e reaches cmd/controller and
# cmd/runner by building them as subprocesses rather than importing them,
# so Go's test cache sees no dependency on either binary's source and will
# replay a stale PASS after a controller change. See tests/e2e's own
# harness doc comment.
#
# Split the same way test-race is, and for the same reason, which bites
# harder here: this is the pass that also stands up tests/e2e's real
# controller and runner binaries against real Postgres and NATS, so it
# asks the most of the daemon of any target in this file. Six packages
# failed in it on 2026-09-13 under the unsplit command, every one of them
# a container package and every one of them already in
# flaky-packages.json. See DOCKER_TEST_PARALLELISM.
# The package lists are built under the integration tag, so tests/e2e
# lands in the container half here and is absent from test-race's,
# exactly as each tag set's own ./... would have resolved it.
test-integration:
	@all="$$(go list -tags integration ./...)"; \
	rest="$$all"; \
	docker=""; \
	for pkg in $(DOCKER_DEPENDENT_PACKAGES); do \
		if echo "$$all" | grep -q "^$$pkg$$"; then docker="$$docker $$pkg"; fi; \
		rest="$$(echo "$$rest" | grep -v "^$$pkg$$")"; \
	done; \
	status=0; \
	echo "test-integration: $$(echo "$$rest" | wc -w) packages in parallel"; \
	go test -tags integration -race -count=1 -timeout $(GO_TEST_TIMEOUT) $$rest || status=1; \
	if [ -n "$$docker" ]; then \
		echo "test-integration: $$(echo "$$docker" | wc -w) container packages, $(DOCKER_TEST_PARALLELISM) at a time"; \
		go test -tags integration -race -count=1 -p $(DOCKER_TEST_PARALLELISM) -timeout $(GO_TEST_TIMEOUT) $$docker || status=1; \
	fi; \
	exit $$status

# ---- Phase 118: one test pass, tiers, and verification others can run ----
#
# COVERAGE_DIR holds the coverage each tested tier recorded, for
# coverage-measured. It is emptied at the start of every full pass so a
# number from an earlier run can never be read as this one's.
COVERAGE_DIR ?= .coverage

# SPLIT_PACKAGES sets three shell variables, all, fast and docker: every
# package under the integration tag, the ones that start no container, and
# the ones in DOCKER_DEPENDENT_PACKAGES that exist under the tag. It is the
# one copy of the split every tiered target below uses. A listed package
# the tag excludes entirely (internal/ent/migrate/gen) is dropped, the way
# test-race and test-integration already drop it.
define SPLIT_PACKAGES
all="$$(go list -tags integration ./...)"; \
	fast="$$all"; docker=""; \
	for pkg in $(DOCKER_DEPENDENT_PACKAGES); do \
		if echo "$$all" | grep -q "^$$pkg$$"; then docker="$$docker $$pkg"; fi; \
		fast="$$(echo "$$fast" | grep -v "^$$pkg$$")"; \
	done
endef

# ONLY_PACKAGES narrows SPLIT_PACKAGES's container list to PACKAGES when it
# is set (import paths, space-separated), once each, refusing one that is not
# on the list: ci-containers, ci-images and ci-branch-plan take it for CI's
# branch-containers job, which tests a branch's changed container packages
# alone. The recipe reads PACKAGES from its environment with globbing off,
# never as $(PACKAGES), and compares it, as fixed text, with go list's own
# import paths. Set it in the environment (PACKAGES="..." make ci-containers),
# as CI does: make expands $(...) in a variable given on its command line
# before any recipe sees it, so a value there is not data.
define ONLY_PACKAGES
if [ -n "$$PACKAGES" ]; then \
		set -f; only=""; \
		for pkg in $$PACKAGES; do \
			printf '%s\n' $$docker | grep -qxF -- "$$pkg" || { echo "PACKAGES names $$pkg, which is not a container package (DOCKER_DEPENDENT_PACKAGES)" >&2; exit 1; }; \
			printf '%s\n' $$only | grep -qxF -- "$$pkg" || only="$$only $$pkg"; \
		done; \
		set +f; docker="$$only"; \
	fi
endef

# FULL_PASS runs the one pass that replaced test-race, test-integration and
# coverage's own run: -race, the integration tag, coverage and a fresh run
# of every test, through tools/testgate, the container-free packages all at
# once and the container ones $(DOCKER_TEST_PARALLELISM) at a time, each
# half recording its coverage. $(1) is the tolerance: -strict for ci, empty
# for push-gate. No file is tagged !integration, so the tagged pass runs
# every test the untagged one did (tools/internal/flakegate's
# TestNothingIsExcludedByTheIntegrationTag holds that true).
define FULL_PASS
@$(SPLIT_PACKAGES); \
	rm -rf $(COVERAGE_DIR) && mkdir -p $(COVERAGE_DIR); \
	status=0; \
	echo "test-full: $$(echo "$$fast" | wc -w) container-free packages"; \
	go run ./tools/testgate -full $(1) -coverage-out $(COVERAGE_DIR)/fast.json $$fast || status=1; \
	echo "test-full: $$(echo "$$docker" | wc -w) container packages, $(DOCKER_TEST_PARALLELISM) at a time"; \
	go run ./tools/testgate -full $(1) -p $(DOCKER_TEST_PARALLELISM) -coverage-out $(COVERAGE_DIR)/containers.json $$docker || status=1; \
	exit $$status
endef

# test-full is what `make ci` runs in place of test-race, test-integration
# and coverage's own run: the whole suite once, strictly. test-race,
# test-integration and coverage stay as targets for a developer who wants
# one of them alone.
test-full:
	$(call FULL_PASS,-strict)

# push-gate-full is test-full with push-gate's tolerance: a failure that
# passes when re-run alone is reported and does not block.
push-gate-full:
	$(call FULL_PASS,)

# coverage-measured checks coverage-floor.json against the numbers the
# pass above recorded, instead of running the suite a fourth time. A
# package with a floor and no number fails here: its tests failed or never
# ran, and "not measured" is not a pass (FAILURE_PATTERNS 397).
#
# It also holds tools/testgate/durations.json to the container packages'
# measured times (testgate -durations-check), since -shard balances the
# containers jobs by them: a container package with no time there fails,
# naming the line to add, and one whose time moved far is warned about.
# And it holds every measurement to tools/testgate/resources.json (testgate
# -resources-check), the manifest of what each unit has needed in seconds,
# memory and disk, which names a unit it does not know yet and one that
# needed far more than it records; make resources-record folds a run in.
coverage-measured:
	go run ./tools/coverage-check -measured $(COVERAGE_DIR)/*.json
	@if ls $(COVERAGE_DIR)/containers*.json >/dev/null 2>&1; then \
		go run ./tools/testgate -durations-check $(COVERAGE_DIR)/containers*.json; \
	fi
	go run ./tools/testgate -resources-check $(COVERAGE_DIR)/*.json

# resources-record folds the last gate's measurements (pr-check's under
# $(COVERAGE_DIR)/pr, or test-full's and CI's under $(COVERAGE_DIR)) into
# tools/testgate/resources.json: each unit's seconds, memory and disk, least
# and most, for this host today, and each lab leg's memory and disk (from
# its record under $(COVERAGE_DIR)/pr/records) for that machine, so a lab
# VM's pass is packed by what it cost there. Run it after a gate whose numbers should
# count, then commit the manifest; pr-check never writes it, since the
# receipt needs a clean tree.
resources-record:
	@files="$$(ls $(COVERAGE_DIR)/pr/fast.json $(COVERAGE_DIR)/pr/containers.json $(COVERAGE_DIR)/pr/records/mac.json $(COVERAGE_DIR)/pr/records/bsd.json $(COVERAGE_DIR)/pr/records/win.json $(COVERAGE_DIR)/*.json 2>/dev/null)"; \
	[ -n "$$files" ] || { echo "resources-record: no measurement files under $(COVERAGE_DIR); run make pr-check or make test-full first" >&2; exit 2; }; \
	go run ./tools/testgate -resources-record $$files

# The CI tiers (.github/workflows/ci.yml). Each is a make target so a
# developer can run exactly what a CI job ran; there is no CI-only step.
#
# ci-fast is every container-free package, once through the full pass with
# push-gate's tolerance and three times over with test-repeat. It needs no
# Docker, so it is also the fast loop for a machine without one.
#
# FAST_SHARD=k/n tests only shard k of n of those packages in both passes,
# dealt by tools/testgate -shard as the container shards are. CI's
# fast-macos is three such jobs: a macOS runner's memory fits one package
# at a time, and unsplit the job took 59 of its 60 minutes (2026-11-02).
# Its own variable rather than SHARD, so a SHARD exported for the container
# shards never narrows test-repeat inside ci or push-gate. Unset tests all.
FAST_SHARD ?=
FAST_SHARD_FLAG = $(if $(FAST_SHARD),-shard $(FAST_SHARD))

# TESTGATE_RECORDS, when set, is a directory each CI tier writes its tolerant
# pass's testgate record to (testgate -report-out), named for the job, so
# ci-repeats can read which failures the run tolerated as contention. Unset
# writes no record.
TESTGATE_RECORDS ?=
RECORD_OUT = $(if $(TESTGATE_RECORDS),-report-out $(TESTGATE_RECORDS)/$(1).json)
RECORD_DIR = $(if $(TESTGATE_RECORDS),mkdir -p $(TESTGATE_RECORDS);)
ci-fast:
	@$(SPLIT_PACKAGES); \
	mkdir -p $(COVERAGE_DIR); $(RECORD_DIR) \
	go run ./tools/testgate -full $(FAST_SHARD_FLAG) -coverage-out $(COVERAGE_DIR)/fast.json $(call RECORD_OUT,fast$(if $(FAST_SHARD),-$(subst /,-of-,$(FAST_SHARD)))) $$fast
	$(MAKE) test-repeat

# ci-containers runs one shard (SHARD=k/n) of the container packages, each
# package once, with the same tolerance. The shards partition the list, so
# n jobs together test every container package exactly once.
SHARD ?= 1/1
ci-containers:
	@$(SPLIT_PACKAGES); \
	$(ONLY_PACKAGES); \
	mkdir -p $(COVERAGE_DIR); $(RECORD_DIR) \
	go run ./tools/testgate -full -p $(DOCKER_TEST_PARALLELISM) -shard $(SHARD) \
		-coverage-out $(COVERAGE_DIR)/containers-$(subst /,-of-,$(SHARD)).json \
		$(call RECORD_OUT,containers-$(subst /,-of-,$(SHARD))) $$docker

# ci-repeats fails a test this CI run tolerated as contention when two of
# the last 30 CI runs, main's or a pull request's, tolerated it too
# (tools/failures repeats): a real concurrency bug passes when re-run alone
# just as contention does, and repeating is what tells them apart. It reads
# this run's records from TESTGATE_RECORDS and the others' through gh
# (GH_TOKEN, actions: read), and fails on no record or an unreadable history.
ci-repeats:
	@[ -n "$(TESTGATE_RECORDS)" ] || { echo "ci-repeats: set TESTGATE_RECORDS to the directory of this run's testgate records" >&2; exit 2; }
	@mkdir -p $(TESTGATE_RECORDS)
	go run ./tools/failures repeats -this $(TESTGATE_RECORDS)

# cover-changed checks coverage before a commit, where pr-check checks it
# after one: it tests only the container-free packages holding a changed
# file (prscope -direct, the working tree against PR_BASE, uncommitted work
# included), once, with the gate's own flags through testgate, which also
# keeps the run's statement profile; holds them to their floors
# (coverage-check -measured -scoped); and, when the tests passed, names the
# lines the change adds that no test in their own package runs (tools/covdiff
# reading that profile). Importers are left out, since their tests cannot
# move a changed package's own number. A changed container package is named
# as not measured here: CI's coverage job checks its floor. It writes under
# $(COVERAGE_DIR)/changed/, a directory no other target's glob reads.
cover-changed:
	@$(SPLIT_PACKAGES); \
	scope="$$(go run ./tools/prscope -direct -base $(PR_BASE))" || exit 1; \
	mine_fast=""; mine_docker=""; \
	for pkg in $$scope; do \
		if printf '%s\n' $$docker | grep -qxF -- "$$pkg"; then mine_docker="$$mine_docker $$pkg"; \
		elif printf '%s\n' $$fast | grep -qxF -- "$$pkg"; then mine_fast="$$mine_fast $$pkg"; fi; \
	done; \
	for pkg in $$mine_docker; do echo "cover-changed: $$pkg starts containers, so its floor is not checked here; CI's coverage job checks it"; done; \
	if [ -z "$$mine_fast" ]; then echo "cover-changed: no container-free package changed against $(PR_BASE)"; exit 0; fi; \
	echo "cover-changed: $$(echo $$mine_fast | wc -w) container-free package(s) against $(PR_BASE)"; \
	out=$(COVERAGE_DIR)/changed; rm -rf $$out; mkdir -p $$out; \
	if ! go run ./tools/testgate -full -strict -coverage-out $$out/coverage.json -coverprofile $$out/cover.out $$mine_fast; then \
		echo "cover-changed: the tests failed, so no floor or line is judged"; exit 1; \
	fi; \
	status=0; \
	go run ./tools/coverage-check -measured -scoped $$out/coverage.json || status=1; \
	go run ./tools/covdiff -base $(PR_BASE) $$out/cover.out || status=1; \
	exit $$status

# pr-check is what a pull request's required jobs run, run here before a
# push, for the packages the branch changes: ci-remote's static checks but
# govulncheck (CI_REMOTE_STATIC says why); vet for macOS and Windows, which
# the ci job builds on and this machine does not; then each changed package
# (tools/prscope, which also adds the packages that validate existing
# runbooks, cmd/pleiades first, when a change can alter what validation
# decides about one) in the tier CI gives it, through the same testgate
# passes, with the container-free ones repeated strictly three times as
# test-repeat does; and the floors of exactly the packages it measured
# (coverage-check -scoped). The container-list guard and the architecture
# rules always run, since they read the whole tree. So does the one CI-only
# step a local run can make without pulling: every image CI's containers
# jobs will pull must be one a registry serves (tools/testimages -served
# asks for the manifest of each image this machine lacks), since twice a
# value the image scan mistook for an image reached CI's pull step first
# (FAILURE_PATTERNS 416, 465). With no Docker daemon it says that check did
# not run.
#
# It exists because pull requests #54 and #55 went red in CI again and
# again on checks a local run could have made in minutes (coverage floors,
# go.mod tidiness, a file whose name constrained its build, a package
# missing from DOCKER_DEPENDENT_PACKAGES): the gate moved to Actions, and
# what ran before a push stopped matching what Actions runs. It is narrower
# than CI, which still tests every package, so a package the branch does
# not touch can still fail there; it is broad enough that a branch's own
# change should not. PR_BASE is what the branch merges into, and
# PR_CHECK_PARALLELISM bounds how many container-free packages run at once
# (0 keeps go test's default).
#
# One policy for memory and disk, wherever the tests run. Every testgate
# pass, here and on each machine below, lowers its -p again to what its own
# free memory fits, refuses to start on a disk under 4 GB, follows the run
# and stops it before its machine runs out, and records what each package
# cost (tools/internal/headroom; the record's headroom field, and one line
# at the end of each pass). The same numbers hold on a CI runner, which
# runs the same command. The monitor's watchdog (tools/monitor) stays as the
# outer guard around the whole make here.
#
# Coverage goes first, since a missed floor is the commonest failure and
# the cheapest to find: once the static checks pass, the container-free
# packages' full pass runs and their floors are checked at once
# (coverage-fast); a miss, or a package that pass left unmeasured, ends the
# run there, before the repeats or the container pass start, and stops the
# machine checks already running. The container packages' floors can be
# checked only once their pass has run, at the end, with the rest
# (coverage). After durations, resources holds every measurement to
# tools/testgate/resources.json (testgate -resources-check), the manifest of
# what each unit has needed in seconds, memory and disk, least and most,
# which the local pass packs by (testgate's -p) and a shard can be balanced
# by; make resources-record folds a run into it. Last of the Linux steps,
# sizes builds pleiades as a release is
# built for each SIZE_PLATFORMS pair (tools/binsize) and records each size
# in the gitignored .IGNORE/ci/binsize.jsonl with its change since the last
# commit recorded, so the binary's growth is tracked; a platform that does
# not build fails it.
#
# The same container-free packages run on each other machine named: a Mac
# (tests/mac/.env, tools/maccheck), a FreeBSD machine (tests/bsd/.env,
# tools/bsdcheck) and a Windows one (tests/win/.env, tools/wincheck). None
# shares this machine's CPU or memory, so each starts at t0, before the
# fast pass, beside the Linux passes. The Mac's check is its -phase prepare
# (checking it, building pleiades, sending the tree), then its -phase test.
# The FreeBSD and Windows machines are lab VMs a check starts when it needs
# one and shuts down afterwards (its power button, then its power cut), so
# they run one after the other (LAB_CHECKS), each whole, at most one holds
# the lab host's memory at a time, and a shut-down VM's disks can be
# compacted. Each keeps every run's variable data (trees, Go caches,
# temporary files) on a second disk the settings name (PLEIADES_BSD_DATA,
# PLEIADES_WINRM_DATA), wiped of leftovers before each run. Each one's output goes to
# $(COVERAGE_DIR)/pr/<mac|bsd|win>.log, which the monitor follows as it
# grows, and is printed whole once the Linux passes end, so none
# interleave, and each result counts as any other step's. An interrupt, or
# the recipe ending early, stops them, and each check then stops its tests
# on its machine and puts back a box it started. A machine not named is
# said not to have been checked. The Mac runs PR_CHECK_PARALLELISM packages
# at once; the other machines go test's default for their own CPUs
# (BSD_CHECK_PARALLELISM, WIN_CHECK_PARALLELISM); each is lowered by its
# own memory as above. Each local pass prints "pr-check: the <name> pass
# begins" as it starts, which the monitor reads, since the order of the
# lines before it no longer says what runs.
#
# The container pass runs here, one package at a time
# (DOCKER_TEST_PARALLELISM), and cleans up after itself, pass, fail or
# interrupt: testgate -clean-containers removes the test containers,
# networks and anonymous volumes created since the pass began (by the
# engine's own clock, testgate -engine-time), keeping images, the build
# cache and named volumes. tests/e2e is left to CI (PR_CHECK_LEAVE_TO_CI).
#
# What pr-check no longer runs, cut on 2026-10-29 so the gate holds to the
# Crawl and Walk tiers it tests, under one policy for memory and disk: a
# share of the container packages on a Mac's Podman (its list of what Podman
# could and could not run grew to thirty exceptions in three days), a
# Windows ARM VM on the Mac's VMware Fusion (`go run ./tools/wincheck
# -arm64` still runs it by hand), and govulncheck, which traces the whole
# module's call graph (over 4 GB here, 7 GB on a Mac) and which `make ci`
# and CI's ci job run on every pull request within minutes. Each can come
# back as its own change.
#
# Each pass, each machine's check and each other step leaves a record in
# $(COVERAGE_DIR)/pr/records (testgate -report-out, a check's -report-out,
# prreport step), and the run ends with tools/prreport merging them into
# report.json there and printing a line for each, then each failure that
# counts with its own output: `go run ./tools/prreport` reads it back, and
# -json gives a reader that is not a person the same model, a versioned
# contract with a published schema (docs/reference/schemas/
# pr-check-report.json). The run begins by writing a running report naming
# every part it expects (prreport begin), so a part with no record is
# missing rather than unnoticed, and an interrupt or an early exit merges
# what ran as interrupted. The report decides nothing. Its merge is given
# pr-check's own status, so it never passes a run the gate failed. Every
# run, pass, fail or interrupted, is then recorded in the failure ledger
# (tools/failures record-prcheck, under the gitignored .IGNORE/ci, so the
# tree the receipt needs clean stays clean); a recording that fails changes
# neither the exit status nor the receipt. `go run ./tools/failures report`
# maps those failures against GitHub Actions' own (record-actions).
#
# Every record is stamped with where the gate began: the commit HEAD named
# and whether the tree was clean, read once as make parses this file
# (GATE_START_COMMIT, GATE_START_CLEAN) and handed to each testgate pass and
# each prreport step (PR_STAMP). An OS check's leg names the commit whose
# tree it tested, which git archive makes, so it is clean by construction.
# The merge calls a record of another commit, or of none, stale, and a pass
# or step that began on a dirty tree dirty, and a report with either is not
# a pass.
#
# LEGS=a,b runs only the parts it names and keeps every other part's record
# from the last run, to run one leg again (a lab box that did not start, a
# Mac that was asleep) without the hour the rest take: make pr-check
# LEGS=bsd,mac. Empty, it changes nothing. The names are the records'
# (PR_CHECK_PARTS); a name pr-check does not know stops make before anything
# runs. A part that reads another's output comes with it, and the list run
# is printed: fast brings coverage-fast and coverage, and containers brings
# durations and coverage. Only the named parts' records and side files
# (pr/fast.json, pr/containers.json, pr/<os>.ready, .log and .failed) are
# removed first, and the run still expects every part, so a part never run
# is missing. The static checks and pr-check-vet always run. coverage-fast
# stops the run early only when fast ran in it.
#
# A pass ends by writing a receipt (tools/gatereceipt, its own file under
# .git), and .githooks/pre-push refuses a branch whose tip no receipt
# covers: run it on a committed, clean tree, since a receipt names a
# commit. Since LEGS can keep earlier records, pr-check's exit status says
# only that the parts it ran passed, so the receipt also reads the merged
# report (--report) and refuses one that is not a pass of HEAD with nothing
# missing and no problem listed: a kept record from another commit or a
# dirty tree costs the receipt. The receipt keeps the report's oldest record
# time, and the hook counts its one-day age from there: gatereceipt's bound,
# kept for `make ci`'s receipt, whose govulncheck reads a live database. A
# make flag that skips a prerequisite (-o ci-remote, -t) still gets a
# receipt for what did run, the way `git push --no-verify` skips the hook:
# both are deliberate, and both are the developer's to answer for.
PR_BASE ?= origin/main
# CI_REMOTE_STATIC is ci-remote's list of checks but govulncheck, which
# pr-check does not run: a scan that traces a vulnerable call builds a call
# graph of the whole module (over 4 GB here, 7 GB on a Mac, October 2026),
# which this machine's memory cannot spare beside the rest, and `make ci`
# and CI's ci job run it on every pull request within minutes. It is
# defined here because a prerequisite list is read when its rule is.
CI_REMOTE_STATIC := build devtools vet fmt tidy-check gosec gosec-platforms docs-lint docs-gen-check schema-compat helm-lint templ-gen-check workflow-lint monitor-test
PR_CHECK_PARALLELISM ?= 0
# PR_CHECK_CONTAINERS says whether pr-check runs the container pass. It does
# not by default (owner, 2026-10-31): that pass took 104 minutes serial, and a
# pull request's containers jobs on GitHub Actions run the same packages on
# six shards, so a branch's container packages are left to CI and pr-check
# says it did not run them, except PR_CHECK_ALWAYS's (internal/archtest is a
# container package and runs every time). PR_CHECK_CONTAINERS=yes brings the pass back, with
# PR_CHECK_DOCKER_PARALLELISM packages at once, each charged
# PR_CHECK_DOCKER_BUDGET_MB (testgate -budget-mb). Ten at 300 MB was tried and
# stopped at once: 2514 MB was free as the pass began, four ran, and the
# machine fell under the 700 MB floor, because the containers these packages
# start take the machine's memory too. Raise the parallelism only from a
# run's headroom line.
PR_CHECK_CONTAINERS ?= no
PR_CHECK_DOCKER_PARALLELISM ?= 3
PR_CHECK_DOCKER_BUDGET_MB ?= 500
# SIZE_PLATFORMS are the GOOS/GOARCH pairs pr-check's sizes step builds
# pleiades for (tools/binsize), recording each size in the gitignored
# .IGNORE/ci/binsize.jsonl so its growth is tracked run after run.
SIZE_PLATFORMS ?= linux/amd64,linux/arm64,darwin/amd64,darwin/arm64,windows/amd64,freebsd/amd64
BSD_CHECK_PARALLELISM ?= 0
WIN_CHECK_PARALLELISM ?= 0
# OS_CHECKS are the checks whose machine is always up, each
# tools/<name>check, and LAB_CHECKS those whose VM a check starts and puts
# back, which run one at a time.
OS_CHECKS := mac
LAB_CHECKS := bsd win
# PR_CHECK_ALWAYS run whatever the branch changes. internal/testsupport/need
# is one because its registry test reads every Require call in the module, so
# a test file changed anywhere can fail it while its own package is unchanged.
# tools/testimages is one because it holds images.lock to every image the
# container packages name.
PR_CHECK_ALWAYS := \
	github.com/Subject-Void-LLC/the-pleiades/internal/archtest \
	github.com/Subject-Void-LLC/the-pleiades/internal/testsupport/need \
	github.com/Subject-Void-LLC/the-pleiades/tools/internal/flakegate \
	github.com/Subject-Void-LLC/the-pleiades/tools/testimages
# PR_CHECK_PARTS are the parts of pr-check that leave a record, each named
# as its record is, and the names LEGS takes. LEGS_RUN is what LEGS selects,
# in this order, with the parts that read another's output added: fast
# brings coverage-fast and coverage, which read its measurement; containers
# brings durations and coverage; either brings resources, which reads both.
# A name pr-check does not know stops make before anything runs. PR_STAMP is
# what every pass and step is told about where the gate began, so its record
# carries it.
PR_CHECK_PARTS := fast coverage-fast repeat containers durations resources mac bsd win images coverage sizes
LEGS ?=
comma := ,
LEGS_NAMED := $(sort $(subst $(comma), ,$(LEGS)))
LEGS_UNKNOWN := $(filter-out $(PR_CHECK_PARTS),$(LEGS_NAMED))
LEGS_RUN := $(filter $(LEGS_NAMED) \
	$(if $(filter fast,$(LEGS_NAMED)),coverage-fast coverage resources) \
	$(if $(filter containers,$(LEGS_NAMED)),durations coverage resources),$(PR_CHECK_PARTS))
ifneq ($(filter pr-check,$(MAKECMDGOALS)),)
ifneq ($(LEGS_UNKNOWN),)
$(error LEGS names $(LEGS_UNKNOWN), which pr-check does not run; its parts are $(PR_CHECK_PARTS))
endif
endif
PR_STAMP = $(if $(GATE_START_COMMIT),-commit $(GATE_START_COMMIT) -clean $(GATE_START_CLEAN))
# PR_CHECK_LEAVE_TO_CI are packages pr-check never runs here, even when the
# branch's scope reaches them; the pull request's Actions jobs run them
# (tests/e2e on the containers shards, test by test). tests/e2e's compose
# tests build the shipped images and run the stack, and alone they took
# 6.8 GB on this WSL host (3.8 GB of free memory and 3.0 GB of swap,
# 2026-10-29), past the monitor's 3 GB swap-growth watchdog. The owner's
# decision, 2026-10-29: leave tests/e2e to CI, as this file and CLAUDE.md
# already said.
PR_CHECK_LEAVE_TO_CI := github.com/Subject-Void-LLC/the-pleiades/tests/e2e
pr-check: $(CI_REMOTE_STATIC) pr-check-vet
	@$(SPLIT_PACKAGES); \
	scope="$$(go run ./tools/prscope -base $(PR_BASE))" || exit 1; \
	mine_fast=""; mine_docker=""; \
	for pkg in $$(printf '%s\n' $$scope $(PR_CHECK_ALWAYS) | sort -u); do \
		if printf '%s\n' $(PR_CHECK_LEAVE_TO_CI) | grep -qxF -- "$$pkg"; then echo "pr-check: $$pkg is left to CI (PR_CHECK_LEAVE_TO_CI)"; \
		elif printf '%s\n' $$docker | grep -qxF -- "$$pkg"; then mine_docker="$$mine_docker $$pkg"; \
		elif printf '%s\n' $$fast | grep -qxF -- "$$pkg"; then mine_fast="$$mine_fast $$pkg"; fi; \
	done; \
	if [ "$(PR_CHECK_CONTAINERS)" != yes ] && [ -n "$$mine_docker" ]; then \
		kept=""; for pkg in $$mine_docker; do case " $(PR_CHECK_ALWAYS) " in *" $$pkg "*) kept="$$kept $$pkg";; esac; done; \
		echo "pr-check: $$(echo $$mine_docker | wc -w) container package(s) are left to GitHub Actions but the $$(echo $$kept | wc -w) pr-check always runs: after git push, make branch-containers runs them on the runners before the pull request (PR_CHECK_CONTAINERS=yes runs them all here)"; \
		mine_docker="$$kept"; \
	fi; \
	since=""; \
	echo "pr-check: $$(echo $$mine_fast | wc -w) container-free and $$(echo $$mine_docker | wc -w) container package(s) against $(PR_BASE)"; \
	want() { [ -z "$(LEGS_RUN)" ] && return 0; case " $(LEGS_RUN) " in *" $$1 "*) return 0;; esac; return 1; }; \
	rec=$(COVERAGE_DIR)/pr/records; report=$(COVERAGE_DIR)/pr/prreport; \
	if [ -z "$(LEGS_RUN)" ]; then \
		rm -rf $(COVERAGE_DIR)/pr; \
	else \
		echo "pr-check: LEGS=$(LEGS) runs $(LEGS_RUN) and keeps every other part's record from the last run; a receipt needs each record to be for $(GATE_START_COMMIT) on a clean tree"; \
		for part in $(LEGS_RUN); do \
			rm -f $$rec/$$part.json; \
			case $$part in \
				fast|containers) rm -f $(COVERAGE_DIR)/pr/$$part.json;; \
				mac|bsd|win) rm -f $(COVERAGE_DIR)/pr/$$part.ready $(COVERAGE_DIR)/pr/$$part.log $(COVERAGE_DIR)/pr/$$part.failed;; \
			esac; \
		done; \
	fi; \
	mkdir -p $$rec; \
	go build -o $$report ./tools/prreport || exit 1; \
	expect="mac,bsd,win,images,coverage,sizes"; \
	if [ -n "$$mine_fast" ]; then expect="fast,coverage-fast,repeat,$$expect"; fi; \
	if [ -n "$$mine_docker" ]; then expect="$$expect,containers,durations"; fi; \
	if [ -n "$$mine_fast" ] || [ -n "$$mine_docker" ]; then expect="$$expect,resources"; fi; \
	$$report begin -dir $$rec -commit "$(GATE_START_COMMIT)" -expect "$$expect" || exit 1; \
	status=0; legs=""; ran_fast=no; \
	step() { name=$$1; shift; "$$@"; s=$$?; $$report step -dir $$rec -name $$name -exit $$s $(PR_STAMP) || status=1; [ $$s -eq 0 ] || status=1; }; \
	stop() { trap - INT TERM EXIT; for leg in $$legs; do kill -TERM $${leg#*:} 2>/dev/null; done; for leg in $$legs; do wait $${leg#*:}; done; [ -z "$$since" ] || go run ./tools/testgate -clean-containers -since "$$since" || true; $$report merge -dir $$rec -commit "$(GATE_START_COMMIT)" -interrupted || true; go run ./tools/failures record-prcheck -report $$rec/report.json || true; }; \
	trap 'stop; exit 130' INT; trap 'stop; exit 143' TERM; trap stop EXIT; \
	for os in $(OS_CHECKS); do go build -o $(COVERAGE_DIR)/pr/$${os}check ./tools/$${os}check || exit 1; done; \
	labs=""; for os in $(LAB_CHECKS); do want $$os && labs="$$labs $$os"; done; \
	for os in $$labs; do go build -o $(COVERAGE_DIR)/pr/$${os}check ./tools/$${os}check || exit 1; done; \
	mac_job() { \
		ms=0; kids=""; \
		trap 'for k in $$kids; do kill -TERM $$k 2>/dev/null; done; wait; exit 143' TERM; \
		$(COVERAGE_DIR)/pr/maccheck -optional -phase prepare -ready-file $(COVERAGE_DIR)/pr/mac.ready -report-out $$rec/mac.json -p $(PR_CHECK_PARALLELISM) $$mine_fast & kids=$$!; \
		wait $$kids || ms=1; \
		if [ -f $(COVERAGE_DIR)/pr/mac.ready ]; then \
			$(COVERAGE_DIR)/pr/maccheck -phase test -report-out $$rec/mac.json -p $(PR_CHECK_PARALLELISM) $$mine_fast & kids=$$!; wait $$kids || ms=1; \
		fi; \
		return $$ms; \
	}; \
	if want mac; then \
		mac_job > $(COVERAGE_DIR)/pr/mac.log 2>&1 & legs="$$legs mac:$$!"; \
		echo "pr-check: the mac tests run from the start, beside the ones below: the Mac prepares, then runs its tests; their output follows them ($(COVERAGE_DIR)/pr/mac.log)"; \
	fi; \
	if [ -n "$$labs" ]; then \
		( for os in $$labs; do \
			case $$os in bsd) p=$(BSD_CHECK_PARALLELISM);; win) p=$(WIN_CHECK_PARALLELISM);; esac; \
			$(COVERAGE_DIR)/pr/$${os}check -optional -report-out $$rec/$$os.json -p $$p $$mine_fast > $(COVERAGE_DIR)/pr/$$os.log 2>&1 & child=$$!; \
			trap 'kill -TERM $$child 2>/dev/null; wait $$child; exit 143' TERM; \
			wait $$child || touch $(COVERAGE_DIR)/pr/$$os.failed; \
		done ) & legs="$$legs lab:$$!"; \
		echo "pr-check: the$$labs tests run one after another from the start, beside the ones below, each box started and put back; their output follows them"; \
	fi; \
	if [ -n "$$mine_fast" ] && want fast; then \
		echo "pr-check: the fast pass begins"; \
		go run ./tools/testgate -full -p $(PR_CHECK_PARALLELISM) -coverage-out $(COVERAGE_DIR)/pr/fast.json -report-out $$rec/fast.json $(PR_STAMP) $$mine_fast || status=1; \
		ran_fast=yes; \
	fi; \
	if [ -n "$$mine_fast" ] && want coverage-fast; then \
		go run ./tools/coverage-check -measured -scoped $(COVERAGE_DIR)/pr/fast.json; cov=$$?; \
		$$report step -dir $$rec -name coverage-fast -exit $$cov $(PR_STAMP) || status=1; \
		[ $$cov -eq 0 ] || status=1; \
		if [ $$cov -ne 0 ] && [ $$ran_fast = yes ]; then \
			echo "pr-check: the container-free packages miss a coverage floor (or their fast pass left one unmeasured), so nothing else runs: fix that first (make cover-changed checks this before a commit and names the lines)"; \
			for leg in $$legs; do kill -TERM $${leg#*:} 2>/dev/null; done; for leg in $$legs; do wait $${leg#*:} 2>/dev/null; done; \
			trap - INT TERM EXIT; $$report merge -dir $$rec -commit "$(GATE_START_COMMIT)" -exit 1 || true; \
			go run ./tools/failures record-prcheck -report $$rec/report.json || true; \
			exit 1; \
		fi; \
	fi; \
	if [ -n "$$mine_fast" ] && want repeat; then \
		echo "pr-check: the repeat pass begins"; \
		go run ./tools/testgate -repeat 3 -strict -p $(PR_CHECK_PARALLELISM) -report-out $$rec/repeat.json $(PR_STAMP) $$mine_fast || status=1; \
	fi; \
	if [ -n "$$mine_docker" ] && want containers; then \
		echo "pr-check: the containers pass begins"; \
		since="$$(go run ./tools/testgate -engine-time)" || since=""; \
		go run ./tools/testgate -full -p $(PR_CHECK_DOCKER_PARALLELISM) -budget-mb $(PR_CHECK_DOCKER_BUDGET_MB) -coverage-out $(COVERAGE_DIR)/pr/containers.json -report-out $$rec/containers.json $(PR_STAMP) $$mine_docker || status=1; \
		if [ -n "$$since" ]; then go run ./tools/testgate -clean-containers -since "$$since" || true; since=""; fi; \
	fi; \
	if want images; then \
		if docker info >/dev/null 2>&1; then \
			step images go run ./tools/testimages -served $$docker >/dev/null; \
		else \
			echo "pr-check: no Docker daemon answered, so whether a registry serves each image CI pulls was NOT checked"; \
			$$report step -dir $$rec -name images -not-run "no Docker daemon answered, so whether a registry serves each image CI pulls was not checked" $(PR_STAMP) || status=1; \
		fi; \
	fi; \
	if want coverage; then step coverage go run ./tools/coverage-check -measured -scoped $(COVERAGE_DIR)/pr/*.json; fi; \
	if want durations && [ -f $(COVERAGE_DIR)/pr/containers.json ]; then \
		step durations go run ./tools/testgate -durations-check $(COVERAGE_DIR)/pr/containers.json; \
	fi; \
	measured="$$(ls $(COVERAGE_DIR)/pr/fast.json $(COVERAGE_DIR)/pr/containers.json 2>/dev/null)"; \
	if want resources && [ -n "$$measured" ]; then step resources go run ./tools/testgate -resources-check $$measured; fi; \
	if want sizes; then step sizes go run ./tools/binsize -platforms $(SIZE_PLATFORMS); fi; \
	for leg in $$legs; do \
		echo "pr-check: waiting for the $${leg%%:*} tests"; \
		wait $${leg#*:} || status=1; \
		if [ "$${leg%%:*}" = lab ]; then \
			for os in $$labs; do \
				cat $(COVERAGE_DIR)/pr/$$os.log; \
				if [ -f $(COVERAGE_DIR)/pr/$$os.failed ]; then status=1; fi; \
			done; \
		else \
			cat $(COVERAGE_DIR)/pr/$${leg%%:*}.log; \
		fi; \
	done; \
	trap - INT TERM EXIT; \
	echo; $$report merge -dir $$rec -commit "$(GATE_START_COMMIT)" -exit $$status || status=1; \
	go run ./tools/failures record-prcheck -report $$rec/report.json || true; \
	if [ $$status -eq 0 ]; then echo "pr-check: all checks passed for this branch's packages$(if $(LEGS_RUN), (the parts LEGS named; the receipt reads the whole report))"; fi; \
	exit $$status
	@go run ./tools/gatereceipt write --target pr-check --started-at "$(GATE_START_COMMIT)" --started-clean "$(GATE_START_CLEAN)" --report $(COVERAGE_DIR)/pr/records/report.json

# mac-check runs the branch's container-free packages on a real Mac, before
# a push, for what a Linux run cannot show: a GNU-only tool or flag that
# macOS's BSD userland lacks, which CI's fast-macos job otherwise finds only
# after the push (FAILURE_PATTERNS 420, 476, 494). tools/maccheck drives it
# through this branch's own pleiades, with the Mac as a device in a private
# project under .git. Name the Mac in tests/mac/.env (gitignored; copy
# tests/mac/.env.example), as anything ssh accepts: PLEIADES_MAC=user@host,
# user@ip, or an ~/.ssh/config alias. Delete the file to stop. pr-check runs
# the same check whenever a Mac is named, and says macOS was not checked
# when none is.
mac-check:
	@$(call OS_CHECK,maccheck,$(PR_CHECK_PARALLELISM))

# bsd-check and win-check are mac-check for a FreeBSD and a Windows machine:
# a device of a Pleiades project that already manages it, as the VirtualBox
# lab's bsd-check and win-check are, named in tests/bsd/.env and
# tests/win/.env (gitignored; copy each .env.example). tools/bsdcheck runs
# the packages as pr-check does; tools/wincheck without the race detector,
# which needs cgo and a C toolchain on Windows. pr-check runs each whenever
# its machine is named, and says that system was not checked when none is.
bsd-check:
	@$(call OS_CHECK,bsdcheck,$(BSD_CHECK_PARALLELISM))
win-check:
	@$(call OS_CHECK,wincheck,$(WIN_CHECK_PARALLELISM))

# OS_CHECK runs the branch's container-free packages through tools/$(1),
# $(2) of them at once on its machine.
define OS_CHECK
$(SPLIT_PACKAGES); \
	scope="$$(go run ./tools/prscope -base $(PR_BASE))" || exit 1; \
	mine_fast=""; \
	for pkg in $$(printf '%s\n' $$scope $(PR_CHECK_ALWAYS) | sort -u); do \
		if printf '%s\n' $$fast | grep -qxF -- "$$pkg"; then mine_fast="$$mine_fast $$pkg"; fi; \
	done; \
	go run ./tools/$(1) -p $(2) $$mine_fast
endef

# pr-check-vet vets every package, tests and the integration tag included,
# as macOS and Windows build them: a file named for one operating system
# (_linux.go) builds nowhere else, and only a build for another one shows
# what that leaves undefined.
pr-check-vet:
	GOOS=darwin go vet -tags integration ./...
	GOOS=windows go vet -tags integration ./...

# branch-containers runs the branch's changed container packages (its scope
# as pr-check reads it, narrowed to DOCKER_DEPENDENT_PACKAGES) on GitHub
# Actions' runners before the pull request is opened: tools/branchci
# dispatches CI's branch-containers job at the commit origin holds, follows
# it to its end, and writes .git/pleiades-branch-ci.json. This machine's
# Docker is Docker Desktop, a VM; the runners' is native, and container
# tests that lean on the host passed here and failed first in a pull request
# (FAILURE_PATTERNS 426, 755; LESSONS 365). Run it after make pr-check and
# git push, and open the pull request only when it passes. It covers the
# container packages the branch changes, not one that only imports a changed
# package (FAILURE_PATTERNS 631), which the pull request's containers jobs
# still run.
branch-containers:
	@$(SPLIT_PACKAGES); \
	scope="$$(go run ./tools/prscope -base $(PR_BASE))" || exit 1; \
	mine=""; \
	for pkg in $$scope; do \
		if printf '%s\n' $$docker | grep -qxF -- "$$pkg"; then mine="$$mine $$pkg"; fi; \
	done; \
	echo "branch-containers: $$(echo $$mine | wc -w) container package(s) against $(PR_BASE)"; \
	go run ./tools/branchci -packages "$$mine"

# ci-branch-plan sizes CI's branch-containers matrix: it checks PACKAGES as
# ci-containers does and prints, as GitHub step outputs, the packages once
# each, and the most shards (up to SHARDS_MOST) that each own part of them as
# testgate -shard deals them (testgate -shards-for). Counting packages cannot
# answer that: tests/e2e is cut into only as many parts as its time needs,
# and a shard left with nothing fails.
SHARDS_MOST ?= 6
ci-branch-plan:
	@[ -n "$$PACKAGES" ] || { echo "ci-branch-plan: PACKAGES names no package" >&2; exit 1; }; \
	$(SPLIT_PACKAGES); \
	$(ONLY_PACKAGES); \
	n="$$(go run ./tools/testgate -shards-for $(SHARDS_MOST) $$docker)" || exit 1; \
	echo "packages=$$(echo $$docker)"; \
	echo "count=$$n"; \
	echo "shards=[$$(seq -s, 1 "$$n")]"

# ci-images lists, and with PULL=-pull pulls, the images one shard's
# packages start, so a CI job can restore them from its cache instead of
# pulling from Docker Hub every run. IMAGES names the list file.
IMAGES ?= .ci/images.txt
PULL ?=
ci-images:
	@$(SPLIT_PACKAGES); \
	$(ONLY_PACKAGES); \
	mkdir -p "$$(dirname $(IMAGES))"; \
	go run ./tools/testimages $(PULL) $$(go run ./tools/testgate -list -shard $(SHARD) $$docker) > $(IMAGES)

# image-lock records, in tools/testimages/images.lock, the exact copy of each
# test image the source names by a tag alone, so a moved tag changes no test.
# It adds and drops entries; MOVE=yes also moves every tag to what its registry
# serves now, which is an upgrade to read and test like any other.
MOVE ?=
.PHONY: image-lock
image-lock:
	go run ./tools/testimages -lock $(if $(filter yes,$(MOVE)),-move) $(DOCKER_DEPENDENT_PACKAGES)

# workflow-lint checks .github/workflows with the pinned actionlint.
workflow-lint: tools
	actionlint

# monitor-test runs tools/monitor's unit tests (the status page, its daemon
# and its MCP server) through tools/monitor/runtests.py: where fcntl exists,
# once as they are and once with fcntl hidden from every Python it starts,
# as on Windows, where the daemon's own tests skip and say why; where it
# does not, once. Each skip is printed with its reason, and a run fails
# when it leaves a status daemon running. It needs a Python interpreter
# (PYTHON3) and its standard library only: no virtual environment and no
# package. The floor is Python 3.8 by its grammar and a search for newer
# run-time constructs (OldestPythonTest); it has run only on 3.10 here, and
# CI's interpreters are the first others. It runs outside tools/testgate,
# so a failure is not re-run alone. pyright is a third-party tool and is
# not run here; tools/monitor/README.md says how to run it by hand.
PYTHON3 ?= python3
monitor-test:
	$(PYTHON3) -B tools/monitor/runtests.py

# release builds the archives a release ships (pleiades, controller and
# runner for linux, darwin and windows on amd64 and arm64) into dist/, each
# platform's as one archive, with SHA256SUMS beside them and the version
# stamped through internal/buildinfo. It builds and writes files and
# publishes nothing; the tag workflow (.github/workflows/release.yml) calls
# this same target, so there is no CI-only step. make release VERSION=0.3.0.
# VERSION is read by the shell ("$$VERSION"), never expanded by make, so a
# value with $(...) in it is only ever text.
# Signing, an SBOM and provenance are Phase 106c's.
RELEASE_DIR ?= dist
release:
	@test -n "$$VERSION" || { echo "make release: set VERSION, such as make release VERSION=0.3.0" >&2; exit 2; }
	go run ./tools/release -version "$$VERSION" -out "$(RELEASE_DIR)"

# release-notes writes a release's notes, docs/releases/v$VERSION.md, as
# RELEASE_NOTES.md in RELEASE_DIR with every relative link made absolute and
# pinned to the tag, since a release page is not a file view and a relative
# link there points nowhere. REPO is OWNER/NAME. The tag workflow calls it and
# publishes the result as the release body. make release-notes VERSION=0.3.0
# REPO=Subject-Void-LLC/the-pleiades.
release-notes:
	@test -n "$$VERSION" -a -n "$$REPO" || { echo "make release-notes: set VERSION and REPO, such as make release-notes VERSION=0.3.0 REPO=owner/name" >&2; exit 2; }
	v="$${VERSION#v}"; go run ./tools/release -version "$$v" -notes "docs/releases/v$$v.md" -repo "$$REPO" -out "$(RELEASE_DIR)"

# CURRENT_RELEASE is the release line this tree is on, read from
# internal/buildinfo's CurrentRelease constant, which is where the binaries
# read it. It is read only by the targets that use it ("=", not ":=").
CURRENT_RELEASE = $(shell sed -n 's/^const CurrentRelease = "\([0-9][0-9.]*\)"\r\{0,1\}$$/\1/p' internal/buildinfo/buildinfo.go)

# release-dry-run is release stamped <CurrentRelease>-dryrun into a throwaway
# directory under .IGNORE, then checks the list with sha256sum: the whole
# build with nothing left where a tag could pick it up. The binaries read the
# stamp as the release it rehearses (internal/buildinfo.Release).
release-dry-run:
	@test -n "$(CURRENT_RELEASE)" || { echo "could not read CurrentRelease from internal/buildinfo/buildinfo.go" >&2; exit 2; }
	rm -rf .IGNORE/release-dry-run
	VERSION="$(CURRENT_RELEASE)-dryrun" $(MAKE) release RELEASE_DIR=.IGNORE/release-dry-run
	cd .IGNORE/release-dry-run && sha256sum -c SHA256SUMS

# release-fips builds the Linux amd64/arm64 FIPS 140-3 archives (_fips.tar.gz)
# using Go's certified GOFIPS140=v1.0.0 module snapshot beside SHA256SUMS.fips.
RELEASE_FIPS_DIR ?= $(RELEASE_DIR)
release-fips:
	@test -n "$$VERSION" || { echo "make release-fips: set VERSION, such as make release-fips VERSION=0.3.0" >&2; exit 2; }
	go run ./tools/release -fips -version "$$VERSION" -out "$(RELEASE_FIPS_DIR)"

release-fips-dry-run:
	@test -n "$(CURRENT_RELEASE)" || { echo "could not read CurrentRelease from internal/buildinfo/buildinfo.go" >&2; exit 2; }
	rm -rf .IGNORE/release-fips-dry-run
	VERSION="$(CURRENT_RELEASE)-dryrun" $(MAKE) release-fips RELEASE_FIPS_DIR=.IGNORE/release-fips-dry-run
	cd .IGNORE/release-fips-dry-run && sha256sum -c SHA256SUMS.fips

# doctor says what this machine can and cannot verify, and how to fix each
# gap: the Go toolchain, Docker, the pinned tools, the hooks, and which
# optional real-host gates this environment would run.
doctor:
	@go run ./tools/doctor

# test-clean-room runs the container-free packages inside a pinned Go
# container, as an unprivileged user with an empty home, no git identity,
# no tools but the image's, and no lab variables: the nearest thing to a
# stranger's machine this one can produce. It tests a fresh clone of the
# COMMITTED tree, so commit first; uncommitted changes are not in it.
# The module cache lives in a named volume so a second run does not
# download every module again.
CLEAN_ROOM_IMAGE ?= golang:$(patsubst go%,%,$(or $(GO_TOOLCHAIN),$(shell go env GOVERSION)))
test-clean-room:
	@$(SPLIT_PACKAGES); \
	docker volume create pleiades-clean-room-cache >/dev/null; \
	docker run --rm -v pleiades-clean-room-cache:/cache $(CLEAN_ROOM_IMAGE) chown "$$(id -u):$$(id -g)" /cache; \
	docker run --rm --memory=4g --cpus=2 --user "$$(id -u):$$(id -g)" \
		-e HOME=/tmp/home -e GOPATH=/cache/gopath -e GOCACHE=/cache/build -e GOFLAGS=-p=2 \
		-v "$(CURDIR)":/src:ro -v pleiades-clean-room-cache:/cache \
		$(CLEAN_ROOM_IMAGE) sh -c 'mkdir -p /tmp/home && git clone -q /src /tmp/work && cd /tmp/work && go run ./tools/testgate -full -strict '"$$(echo $$fast)"

# gosec-check (tools/gosec-check) wraps gosec with the per-finding waiver
# file (gosec-waivers.json) the Phase 0 CI harness item's pre-existing-
# findings policy requires: every accepted finding is named individually,
# with a written reason, never suppressed by rule ID or directory as a
# whole. See gosec-waivers.json's own header comment.
gosec: tools
	go run ./tools/gosec-check

govulncheck: tools
	govulncheck ./...

# gosec-platforms scans the macOS and Windows builds as gosec scans Linux's:
# a _darwin.go or _windows.go file, or one behind a unix or windows build
# tag, is not in the Linux build gosec reads. The checker is built for this
# machine first, so GOOS reaches only the scan: go run with GOOS set builds
# the other system's binary and tries to run it. The same waivers apply,
# and a waiver no finding of a scan matches fails that scan as stale, so a
# finding in a file only one system builds cannot be waived yet (a waiver
# would need a goos field first).
GOSEC_PLATFORMS ?= darwin windows
gosec-platforms: tools
	@echo "gosec-platforms: building the checker for this machine"; \
	bin="$$(mktemp -d)"; trap 'rm -rf "$$bin"' EXIT; \
	go build -o "$$bin/gosec-check" ./tools/gosec-check || exit 1; \
	for os in $(GOSEC_PLATFORMS); do \
		echo "gosec: GOOS=$$os"; \
		GOOS=$$os CGO_ENABLED=0 "$$bin/gosec-check" || exit 1; \
	done

# govulncheck-platforms runs the scan again as each other operating system a
# release ships for (tools/release), since govulncheck reads only the files
# and calls of the one it is told: a vulnerable call in a _windows.go file is
# in no other scan. One at a time, for the memory each takes. The scheduled
# vulns job and the release run it; a pull request's checks run the first.
VULN_PLATFORMS ?= darwin windows
govulncheck-platforms: tools
	@for os in $(VULN_PLATFORMS); do \
		echo "govulncheck: GOOS=$$os"; \
		GOOS=$$os CGO_ENABLED=0 govulncheck ./... || exit 1; \
	done

# The Section 25 layering rules (PLAN.md's own Enforcement note, and the
# Phase 0 precondition that names it explicitly) as an ordinary go test,
# so it runs as part of `test`/`test-race` too; this target exists for
# running it on its own.
arch:
	go test ./internal/archtest/...

# coverage-check (tools/coverage-check) is the ratchet the Phase 0 CI
# harness item's coverage policy decision describes: no package may
# regress below coverage-floor.json's recorded floor. See that file's own
# header comment for the full policy and why a flat 90% gate is not used
# on day one.
coverage:
	go run ./tools/coverage-check

# tidy-check proves go.mod and go.sum are exactly what `go mod tidy`
# produces, without writing either file. It exists because the tree was
# untidy for the whole life of the AWS and serial work and nothing
# noticed: eight modules the code imports directly (the AWS SDK behind
# pkg/awscloud, go.bug.st/serial behind pkg/serialexec, github.com/pin/tftp
# behind pkg/tftpxfer) sat in the indirect block claiming to be incidental
# transitive pickups, which is exactly the state a branch adding new
# direct imports produces when nobody runs tidy. That misleads anyone
# auditing the dependency surface or deciding which upgrades are this
# project's to own.
#
# `-diff` exits non-zero when a change is needed and prints the diff,
# needing no network beyond the module cache, so this is a gate rather
# than a mutation: CI reports the untidiness and a developer runs
# `go mod tidy` themselves.
tidy-check:
	go mod tidy -diff

# docs-lint (tools/docs-lint) fails the build when a gitignored internal
# document (.SPECIFICATION/, .AGENTS/, PLAN.md, PATTERNS.md,
# IMPLEMENTATION.md) is cited anywhere a real user could see it: docs/,
# the CLI's own --help text, and the packages the documentation
# generation pipeline folds into generated reference pages. No waiver
# file, unlike gosec-check: there is no legitimate reason for a citation
# into a file the shipped binary does not contain.
docs-lint:
	go run ./tools/docs-lint

# docs-gen-check proves the committed docs/reference/ and
# internal/api/wellknown/ trees are exactly what tools/gendocs produces
# from the current source, the same "regenerate and diff" discipline the
# plan's Part 4 Step 6 asks for. It runs the one generator directly rather
# than through `go generate`, for two reasons. First, `go generate ./...`
# would also fire internal/forge/catalogdata/doc.go's directive for
# tools/gencatalog, which rebuilds the pleiades binary and shells out to
# it once per catalog entry: correct, but minutes of work to prove
# something about a different tree. (That directive used to fail outright
# over an already-generated tree, LESSONS_LEARNED.md #69; it now passes
# --skip-existing and is a no-op, so this is a cost argument rather than a
# correctness one.) Second, `go generate` runs a directive in its own
# package's directory, and gendocs writes to repo-root-relative paths:
# invoking it that way wrote a full copy of docs/reference and
# internal/api/wellknown under tools/gendocs/ and left the two trees the
# git diff below inspects untouched. This target passed for as long as it
# regenerated nothing.
docs-gen-check:
	go run ./tools/gendocs
	git diff --exit-code -- docs/reference internal/api/wellknown
	test -z "$$(git ls-files --others --exclude-standard -- docs/reference internal/api/wellknown)"

# schema-compat (tools/schemacompat) holds the generated schemas in
# docs/reference/schemas to the newest release tag at or below this tree's
# release line (internal/buildinfo.CurrentRelease): a change that would break
# a runbook, an API client or a reader of the run report fails, unless the
# tree is on a later minor line and a changelog/*.breaking.md fragment names
# it. On a patch line nothing accepts a break. It runs after docs-gen-check,
# so it reads schemas regenerated from this tree, and it needs the release
# tags (a clone has them; CI's checkout fetches them).
schema-compat:
	go run ./tools/schemacompat

# helm-lint (tools/helm-lint) renders helm/the-pleiades in every arrangement
# it supports, asserts the rendered containers are hardened (two distinct
# probes, a numeric non-root uid, a read-only root filesystem, no capabilities,
# no hostPath, no :latest and no digest), and asserts the configurations the
# chart is supposed to REFUSE really are refused, message and all. Same shape
# as docs-lint above: a small Go tool over one artifact, no waiver file except
# the single written probe exemption in its own source.
#
# It needs the `helm` binary and deliberately fails rather than skipping when
# it is missing, for the reason its own doc comment gives: a check that quietly
# does nothing where its tool is absent reports a pass that proved nothing.
# Nothing here needs a Kubernetes cluster; `helm template` renders offline.
helm-lint:
	go run ./tools/helm-lint

# ci is the whole gate, strict. Its tests are the one pass (test-full:
# -race, the integration tag, coverage and -count=1, through tools/testgate
# -strict, which re-runs nothing and fails on any failure), then
# test-repeat, and its floors come from that pass's own numbers
# (coverage-measured) rather than from another run.
#
# The workflow does not call this target. Its ci job runs ci-remote below
# (every check here that runs no test), and its fast, containers and
# coverage jobs run the tests through ci-fast, ci-containers and
# coverage-measured, split by what a package needs; its nightly job runs
# test-full. So the checks are the same, divided across jobs.
#
# Never make ci tolerant of anything. push-gate is the tolerant twin: the
# same pass without -strict, where a failure that passes re-run alone is
# reported rather than blocking.
# GATE_START_COMMIT and GATE_START_CLEAN are where the gate began, read
# HERE, while make is still parsing this file, and handed to
# tools/gatereceipt twenty minutes later when it writes the receipt.
#
# They exist because the receipt used to name HEAD as it was when that LAST
# recipe line ran. A commit made while the gate was running therefore
# collected a receipt for a tree nothing had examined, and no check at the
# end could catch it: committing leaves the tree clean, so the dirty-tree
# refusal saw a tidy repository and wrote the receipt. That was
# demonstrated on this repository deliberately, and it is easy to hit by
# accident, since a twenty minute gate is exactly when a developer goes and
# tidies a doc. gatereceipt refuses to write a receipt if either value has
# changed by the time the gate ends.
#
# Computed only when a gate is one of the goals, so an ordinary `make
# build` does not pay for two git calls; gatereceipt refuses an empty value
# rather than assuming anything, so a gate reached some other way says so
# instead of certifying a commit nobody looked at.
ifneq ($(filter ci push-gate pr-check,$(MAKECMDGOALS)),)
GATE_START_COMMIT := $(shell git rev-parse HEAD 2>/dev/null)
GATE_START_CLEAN := $(shell test -z "$$(git status --porcelain 2>/dev/null)" && echo yes || echo no)
endif

ci: build devtools vet fmt tidy-check test-full test-repeat gosec gosec-platforms govulncheck coverage-measured docs-lint docs-gen-check schema-compat helm-lint templ-gen-check workflow-lint monitor-test
	@echo "ci: all checks passed"
	@go run ./tools/gatereceipt write --target ci --started-at "$(GATE_START_COMMIT)" --started-clean "$(GATE_START_CLEAN)"

# ci-remote is the static subset .github/workflows/ci.yml's ci job runs:
# every check that is cheap, deterministic and needs no infrastructure. It
# is `ci` minus exactly its three test targets -- test-full, test-repeat
# and coverage-measured -- and it is written as its own explicit prerequisite list
# rather than as a filter over ci's, because a filter would silently drop
# or silently adopt a target added to ci later, and which of those two
# happened would depend on a name.
#
# The three it omits are the ones that run tests, which provision real
# containers (NATS, sshd, Postgres, LocalStack, Toxiproxy); the workflow's
# fast, containers and coverage jobs run them. Everything remaining is a compiler, a scanner, a formatter
# or a generator over the checked-out tree.
#
# What this does not prove, stated here as well as in the workflow because
# this is the line someone will read first: ci-remote does not run one Go
# test. A change that compiles, vets, formats, scans and regenerates
# cleanly passes it while breaking any behavior in this repository. Its one
# test target is monitor-test, tools/monitor's Python suite, which takes
# seconds and reaches no container, so it runs with the static checks. Since
# Phase 118 the tests run in the workflow's other jobs (ci-fast,
# ci-containers, coverage-measured, and test-full nightly); ci-remote is
# only the static half.
#
# devtools is kept rather than dropped with the other test-running
# targets: its `go test -tags devtools ./tools/...` pass is seconds long,
# reaches no container, and is the only thing in this file that compiles
# the tag-gated developer commands at all, so dropping it would stop
# building tools/devcert and tools/uidev anywhere in this workflow.
#
# Its list but govulncheck is CI_REMOTE_STATIC, defined above pr-check,
# which shares it rather than copying it.
ci-remote: $(CI_REMOTE_STATIC) govulncheck
	@echo "ci-remote: all checks passed (no Go tests were run; see this target's comment)"

# push-gate is every check ci runs, in the same order, with test-full
# swapped for push-gate-full: the same one pass without -strict, so a
# failure that passes when re-run alone is reported as contention rather
# than blocking, and one that fails alone fails. Its floors come from that
# pass too (coverage-measured). It ends by writing a receipt through
# tools/gatereceipt, which .githooks/pre-push verifies; the hook does not
# run the gate itself (CLAUDE.md says why). The pull-request CI jobs apply
# the same rule; ci and the nightly job do not.
push-gate: build devtools vet fmt tidy-check push-gate-full test-repeat gosec gosec-platforms govulncheck coverage-measured docs-lint docs-gen-check schema-compat helm-lint templ-gen-check workflow-lint monitor-test
	@echo "push-gate: all checks passed (a failure listed above as passing when re-run alone was tolerated as contention; one that recurs run after run is not contention)"
	@go run ./tools/gatereceipt write --target push-gate --started-at "$(GATE_START_COMMIT)" --started-clean "$(GATE_START_CLEAN)"

# templ-gen regenerates the view layer's templates. templ emits a
# _templ.go beside every .templ, and both are committed.
templ-gen:
	go tool templ generate ./internal/ui/render

# templ-gen-check proves the committed generated files match a fresh run,
# mirroring docs-gen-check's own three-part shape: regenerate, diff, and
# then check for newly created files, which git diff alone is blind to.
templ-gen-check: templ-gen
	git diff --exit-code -- internal/ui/render
	test -z "$$(git ls-files --others --exclude-standard -- internal/ui/render)"

# DRY_RUN is set under make -n (and --dry-run, --just-print, --recon). Make
# puts every single-letter option together in MAKEFLAGS's first word, and the
# leading "-" keeps an empty first word from matching, so a long option such
# as --no-print-directory, which contains an n, does not count.
DRY_RUN := $(findstring n,$(firstword -$(MAKEFLAGS)))

# refuse-dry-run stops `make -n` on a target whose recipe recurses. Make runs
# any recipe line that names $(MAKE) even under -n, so a "dry run" of such a
# target runs for real: `make -n up` stopped the live controller and runner
# when an upgrade was due, and took no backup (FAILURE_PATTERNS.md #284). It
# is an expansion rather than a command, so it fires while make reads the
# recipe, before any line is printed or run; a guard written as a command
# would itself only be printed.
refuse-dry-run = $(if $(DRY_RUN),$(error make -n cannot preview $@: its recipe runs $$(MAKE), which make executes even under -n. Read the recipe in the Makefile instead))

# up brings the compose stack up in one command, running setup first when
# .env does not yet hold a key and a JWT secret.
#
# It asks setup itself whether .env is complete (`setup --check`), rather
# than testing whether the file exists: an operator's .env can hold their
# own settings and no key, and setup adds to such a file rather than
# replacing it. --check exits 0 when .env is complete, 3 when it is not yet,
# and 1 when it cannot be read, which stops here with setup's reason.
#
# In a script, pass the administrator's details through to setup:
#
#   echo "$$PASSWORD" | make up SETUP_FLAGS="--admin-email you@example.com --password-stdin"
#
# The --check runs read nothing, and are given nothing to read: docker
# compose forwards its standard input into a container even with -T, and
# drains it whether or not the container reads it. Without </dev/null the
# check swallowed the password piped in for setup, which then wrote .env and
# failed with "no secret on standard input". The backup release gate found
# that on the first `make up` any test ran.
#
# Then it asks the build it is about to start what that start would do to the
# database (up-plan below), and when the answer is an upgrade of a database
# that holds data, it stops the controller and runner and takes a backup
# first. A backup that fails stops the upgrade: the old build's database is
# left exactly as it was, and restoring that backup is how an upgrade is
# undone.
#
# The last line builds what it starts. Without --build, an upgrade rebuilt
# the controller only by accident (setup shares its image tag, and the check
# above builds setup) and never rebuilt the runner, so a checkout of a new
# release came up as a new controller beside the old build's runner
# (FAILURE_PATTERNS.md #285). Profile services are not started here, so
# they are not built here either; setup and backup build on their own runs.
up: setup-env-check
	$(refuse-dry-run)
	@status=0; \
	docker compose run --rm --build --no-deps -T --user "$$($(SETUP_USER))" setup --check </dev/null >/dev/null 2>&1 || status=$$?; \
	case $$status in \
	  0) ;; \
	  3) $(MAKE) --no-print-directory setup ;; \
	  *) docker compose run --rm --no-deps -T --user "$$($(SETUP_USER))" setup --check </dev/null; exit 1 ;; \
	esac
	@$(MAKE) --no-print-directory up-plan
	docker compose up -d --wait --build

# up-plan runs `controller migrate --plan` from the build `make up` is about
# to start, in the backup service (it has the database's DSN and the stack's
# network), and acts on its exit code:
#
#   0  new or current: nothing to do
#   4  a newer build migrated the database and this one can still serve it,
#      which is what rolling back inside the compatibility window looks like
#   3  starting this build upgrades a database that holds data: stop the
#      controller and runner, so nothing is written after the backup, and
#      take one
#   *  this build cannot use the database, or it could not be read: start
#      nothing, and leave whatever is running as it is
#
# The plan changes nothing. Its /backups and /restore mounts point at the
# setup directory, which exists already, so a first install does not get an
# empty backups directory that Docker created as root.
#
# `make -n up`, `make -n up-plan` and `make -n restore` are refused rather
# than run (refuse-dry-run above): this recipe's one shell line names
# $(MAKE), so make would execute it even under -n, plan and stop included.
up-plan:
	$(refuse-dry-run)
	@status=0; \
	PLEIADES_BACKUP_DIR="$${PLEIADES_SETUP_DIR:-$(CURDIR)}" PLEIADES_RESTORE_DIR="$${PLEIADES_SETUP_DIR:-$(CURDIR)}" \
	  docker compose run --rm --build -T --user "$$($(SETUP_USER))" backup migrate --plan </dev/null || status=$$?; \
	case $$status in \
	  0|4) ;; \
	  3) echo "make up: this build upgrades the database, so it is backed up first."; \
	     docker compose stop controller runner >/dev/null 2>&1 || true; \
	     $(MAKE) --no-print-directory backup || { echo "make up: the backup failed, so the database was NOT upgraded and nothing was started. Fix the backup, or start the previous build again." >&2; exit 1; } ;; \
	  *) echo "make up: this build cannot use the database (see above), so nothing was started." >&2; exit 1 ;; \
	esac

# setup runs the controller's setup command in the compose stack's one-shot
# `setup` service (see the bottom of docker-compose.yml for why it runs on
# the stack's network rather than on this machine), writing .env here.
#
# It stops the controller and runner first. A controller that is running
# keeps using the key it started with, and anything it writes after setup
# replaces a key is written under the old one, which the new key cannot
# read. `make up` starts them again.
#
# To change a setting in an existing .env, name it in SETUP_FLAGS:
#
#   make setup SETUP_FLAGS="--max-outage 2h --force"
#   make setup SETUP_FLAGS="--new-jwt-secret --force"
#   make setup SETUP_FLAGS="--jwks-url https://idp.example.com/keys --force"
#   make setup SETUP_FLAGS="--destroy-existing-encryption-key"
SETUP_FLAGS ?=

# SETUP_USER prints the --user the setup container runs as: this user, so
# .env belongs to whoever ran setup and docker compose can read it back.
# Under rootless Docker a container's root already IS this user, and a
# numeric host uid would map to a different one, so it is 0:0 there.
SETUP_USER = if docker info --format '{{range .SecurityOptions}}{{.}} {{end}}' 2>/dev/null | grep -q rootless; then echo 0:0; else echo "$$(id -u):$$(id -g)"; fi

setup: setup-env-check
	@docker compose stop controller runner >/dev/null 2>&1 || true
	docker compose run --rm --build --user "$$($(SETUP_USER))" setup $(SETUP_FLAGS)

# SETUP_OWNED_VARS are the variables setup writes to, or reads from, .env:
# exactly setup.ComposeVariables(), which internal/setup's
# TestMakefileRefusesEveryVariableSetupOwns holds it to.
SETUP_OWNED_VARS := MASTER_ENCRYPTION_KEY MASTER_ENCRYPTION_KEY_VERSION MASTER_ENCRYPTION_KEY_PREVIOUS MASTER_ENCRYPTION_KEY_PREVIOUS_VERSION ROTATE_ENCRYPTION_KEYS JWT_SECRET JWKS_URL PLEIADES_MAX_OUTAGE PLEIADES_FACTS_DIGEST_KEY PLEIADES_FACTS_DIGEST_KEY_PREVIOUS

# setup-env-check refuses when the shell exports one of those variables.
# docker compose uses a shell variable over the same one in .env, so the
# controller would run with a value setup never wrote and never counted
# against. The test is `$${VAR+set}`, which expands to "set" or to nothing
# and never to the value: a check for a secret must be incapable of
# printing it.
setup-env-check:
	@for v in $(SETUP_OWNED_VARS); do \
	  if eval "[ -n \"\$${$$v+set}\" ]"; then \
	    echo "make: $$v is set in your shell, and docker compose uses it over the one in .env, so the controller would run with a value setup never counted. Run 'unset $$v' and try again." >&2; \
	    exit 1; \
	  fi; \
	done

# down stops the compose stack and removes its containers and network. It
# keeps everything that matters: the database, the broker's stored messages,
# the controller's certificate and .env. `make up` brings the same deployment
# back; `make decom` is the command that removes it.
#
# The setup and backup profiles are named so a one-shot container an
# interrupted command left behind goes too.
down:
	docker compose --profile setup --profile backup down --remove-orphans
	@echo "Stopped. The database, the broker's messages and .env are kept: make up starts this deployment again."

# BACKUP_DIR is where `make backup` writes, and where a restore sets aside
# the database it replaces. It is created at mode 0700 before Docker sees
# it, because a directory Docker creates for a bind mount belongs to root,
# and it reaches compose as an absolute path, because compose reads a bare
# "backups" as the name of a Docker volume rather than a directory.
BACKUP_DIR ?= backups

# BACKUP_DIR_CREATE makes BACKUP_DIR at mode 0700 only when it is missing,
# and leaves one that exists exactly as it is. `install -d -m 700` alone
# also changes the mode of a directory that exists, so it stopped every
# target that used it on a directory this user does not own (one an earlier
# compose run had Docker create as root failed with "cannot change
# permissions"), and quietly took group access away from one an operator
# had shared on purpose.
BACKUP_DIR_CREATE = test -d "$(BACKUP_DIR)" || install -d -m 700 "$(BACKUP_DIR)"

# BACKUP_DIR_WRITABLE stops a target that writes to BACKUP_DIR before any
# container starts, when this user cannot write there. The container runs
# as this user (SETUP_USER), or as a root that rootless Docker maps back to
# this user, so the answer here is the container's answer too.
BACKUP_DIR_WRITABLE = test -w "$(BACKUP_DIR)" || { echo "make $@: this user cannot write to $(BACKUP_DIR), and $@ writes there. Give it back with: sudo chown $$(id -u):$$(id -g) $(BACKUP_DIR), or name another directory with BACKUP_DIR=<dir>." >&2; exit 1; }

# backup writes a backup of the stack's database to BACKUP_DIR, in the
# compose stack's one-shot backup service (see docker-compose.yml for why
# it has its own image). It works whether the stack is running or not:
# PostgreSQL takes a consistent snapshot while the controller keeps
# working, and a stopped stack's database is started for it.
#
# A backup does not hold the master encryption key. Its name carries the
# key's short fingerprint, and restoring it needs both; see the production
# guide's backup section for where to keep each.
backup: setup-env-check
	@$(BACKUP_DIR_CREATE)
	@$(BACKUP_DIR_WRITABLE)
	PLEIADES_BACKUP_DIR="$(abspath $(BACKUP_DIR))" docker compose run --rm --build -T --user "$$($(SETUP_USER))" backup \
	  backup --dir /setup --backups /backups

# restore replaces the stack's database with the backup BACKUP names:
#
#   make restore BACKUP=backups/pleiades-20260918T141707Z-3f9ac21b.dump
#
# It stops the controller and the runner first, since anything they wrote
# during the restore would be lost. The restore itself checks the file, loads
# it into a scratch database, and replaces the live one only once the key in
# .env reads every sealed value in it and its schema is this version's; the
# database it replaces is backed up to BACKUP_DIR first. Then it clears the
# broker, whose queued messages belong to the database that was replaced,
# and brings the stack up with `make up`.
#
# On a machine with no .env, it asks for the backup's key at the terminal
# and writes it to .env. In a script, send the key on standard input:
#
#   echo "$$KEY" | make restore BACKUP=... RESTORE_FLAGS=--key-stdin SETUP_FLAGS=--non-interactive
BACKUP ?=
RESTORE_FLAGS ?=

restore: setup-env-check
	$(refuse-dry-run)
	@test -n "$(BACKUP)" || { echo "make restore: name the backup to restore: make restore BACKUP=$(BACKUP_DIR)/<file>.dump" >&2; exit 2; }
	@test -f "$(BACKUP)" || { echo "make restore: there is no file $(BACKUP)" >&2; exit 2; }
	@$(BACKUP_DIR_CREATE)
	@$(BACKUP_DIR_WRITABLE)
	@docker compose stop controller runner >/dev/null 2>&1 || true
	@status=0; \
	PLEIADES_BACKUP_DIR="$(abspath $(BACKUP_DIR))" PLEIADES_RESTORE_DIR="$(abspath $(dir $(BACKUP)))" \
	  docker compose run --rm --build --user "$$($(SETUP_USER))" backup \
	  restore --dir /setup --backups /backups --from /restore --file "$(notdir $(BACKUP))" $(RESTORE_FLAGS) || status=$$?; \
	if [ $$status -ne 0 ]; then \
	  echo "make restore: nothing was restored, and the controller and runner are stopped. make up starts them again as they were." >&2; \
	  exit $$status; \
	fi
	docker compose down --volumes nats
	@$(MAKE) --no-print-directory up

# decom removes this deployment for good: its containers, its network, its
# volumes (the database, the broker's messages, the controller's data) and
# .env, which holds the master encryption key. It keeps BACKUP_DIR, the
# images and this checkout.
#
# It shows what it removes and what it keeps, including the newest backup
# and the key that backup needs, and goes on only when you type
# "decommission <the key's fingerprint>". The key is deleted with .env, so
# that is the moment to be sure a copy of it is kept somewhere else. Without
# a terminal it goes on only with:
#
#   make decom DECOM_FLAGS=--destroy-deployment
#
# The volumes go before .env does: if removing them fails, the key that
# reads them is still there.
DECOM_FLAGS ?=

decom:
	@$(BACKUP_DIR_CREATE)
	@PLEIADES_BACKUP_DIR="$(abspath $(BACKUP_DIR))" docker compose run --rm --build --no-deps --user "$$($(SETUP_USER))" backup \
	  decommission --dir /setup --backups /backups $(DECOM_FLAGS)
	docker compose --profile setup --profile backup down --volumes --remove-orphans
	rm -f -- "$${PLEIADES_SETUP_DIR:-.}/.env"
	@echo "Removed. $(BACKUP_DIR), the images and this checkout are kept."

# dev-cert writes a throwaway serving certificate into .dev-certs/, which
# is gitignored.
#
# Nothing requires it any more. The controller provisions its own
# self-signed certificate when an operator has configured none, so
# neither `make up` nor `make ui-dev` needs a certificate made first. This target was kept rather than deleted because it
# covers the OTHER arrangement, the one a real deployment uses: a
# certificate handed to the controller through TLS_CERT_FILE and
# TLS_KEY_FILE. That path deserves a way to be exercised locally, and this
# is it:
#
#   make dev-cert
#   TLS_CERT_FILE=$$PWD/.dev-certs/cert.pem \
#     TLS_KEY_FILE=$$PWD/.dev-certs/key.pem ./controller
#
# Invoked by file path because tools/devcert carries //go:build devtools,
# the same convention ui-dev below uses; `go run` on a named file ignores
# build constraints, while `make ci` compiles and vets both tools through
# the devtools target above. It calls internal/tlscert's one generator, the
# same code the controller, `make ui-dev` and tests/e2e all use, rather
# than a fourth lookalike.
#
# The pair lands at mode 0600. It used to land at 0644, because devcert's
# -container-readable flag defaulted to true and this target never said
# otherwise, so `make dev-cert` left a world-readable PRIVATE KEY on disk
# with nobody having asked for one. The flag still exists, because the
# case it covers is real (a container running as another UID cannot read a
# 0600 key through a bind mount), but it is now something you ask for:
#
#   make dev-cert DEV_CERT_FLAGS=-container-readable
DEV_CERT_DIR ?= .dev-certs
DEV_CERT_FLAGS ?=

dev-cert:
	go run tools/devcert/main.go -dir $(DEV_CERT_DIR) $(DEV_CERT_FLAGS)

# ui-dev boots the real controller against a throwaway database and prints
# a sign-in token, so the web UI can be looked at without a cluster. It runs
# the shipped binary rather than a harness: a development server that wired
# its own router could show a UI the real composition root does not serve.
#
# Invoked by file path because tools/uidev carries //go:build devtools,
# which keeps it out of the default build and out of gosec's judgement of
# shipped server code while still letting the devtools target above compile
# and vet it.
#
# Ctrl-C stops it. The controller is started with Pdeathsig, so it cannot
# outlive this process even if the terminal is closed or the task is killed;
# ui-stop below exists for the case where an earlier run predates that.
#
# PLEIADES_UI_ADDR=:8081 make ui-dev  runs a second instance alongside a
# first: each picks its own NATS port and its own container name.
ui-dev:
	go run tools/uidev/main.go

# ui-stop clears anything a previous run left behind.
#
# It is a separate target rather than "make ui-dev stop" because make has no
# positional arguments: a trailing word is parsed as a second target to
# build, so `make ui-dev stop` runs ui-dev and then fails looking for a rule
# named stop. This does the same job with a name make can actually reach.
# The bracket in [t]ools stops the pattern matching this rule's own command
# line -- without it, pkill finds the shell running it and make terminates
# itself, which is a memorable way to learn how pkill -f works.
ui-stop:
	-@pkill -f '[t]ools/uidev/main.go' 2>/dev/null || true
	-@pkill -f '[p]leiades-uidev-.*/controller' 2>/dev/null || true
	-@docker rm -f $$(docker ps -aq --filter name=pleiades-uidev) >/dev/null 2>&1 || true
	-@rm -rf /tmp/pleiades-uidev-* 2>/dev/null || true
	@echo "ui-stop: development server, broker and scratch directories cleared"

# break-glass returns this machine to the state every test assumes it starts
# from: no throwaway kind cluster, no compose project holding a database from
# a previous run, no containers left by a test binary that was killed before
# its cleanup ran.
#
# It is the recovery path for a class of failure that does not look like one.
# Leftover infrastructure does not announce itself; it surfaces later as a
# test failing at whichever assertion touched the stale state, which reads as
# a defect in whatever that assertion was about. Reach for this the moment a
# gate fails in a way that does not match the code you changed.
#
# NOT `docker system prune`, and the tool's own doc comment says why at
# length: prune is defined by what is unused, which is a fact about the daemon
# rather than about this repository, so it takes a developer's long-lived
# clusters and images with exactly the same confidence it takes ours. Every
# removal here is positively attributed to this repository first, and anything
# else is listed and left.
#
# It refuses to run while a test run is live, because cleaning up underneath
# one is how this tool came to exist. Flags:
#
#   make break-glass BREAK_GLASS_FLAGS=-n        say what would go, remove nothing
#   make break-glass BREAK_GLASS_FLAGS=-images   also drop the built images
#   make break-glass BREAK_GLASS_FLAGS=-force    clean anyway, breaking that run
#
# Invoked by file path, like dev-cert above: the tool carries //go:build
# devtools, which keeps a destructive maintenance command out of the default
# build and out of gosec's judgement of shipped code, while `make devtools`
# still compiles and vets it.
BREAK_GLASS_FLAGS ?=

break-glass:
	go run tools/breakglass/main.go $(BREAK_GLASS_FLAGS)

# image-scan scans the two images this repository builds for known
# vulnerabilities in what the BASE IMAGE ships, which is the gap neither Go
# scanner can see.
#
# gosec reads this project's Go source and govulncheck reads its module
# graph. Neither has any view of glibc, OpenSSL, zlib or the CA bundle that
# come from gcr.io/distroless/base-debian12, and those are pinned by digest,
# which means they are frozen and will age. Nothing else in this repository
# would ever notice that the pinned base had acquired a CVE.
#
# DELIBERATELY NOT PART OF ci, for two reasons that are about ci rather than
# about scanning. Nothing in ci builds an image, so there would be nothing
# to scan without adding an image build to every run. And trivy resolves
# findings against a vulnerability database it downloads at first use, so
# wiring it into ci would add a second live-network dependency to a target
# that has exactly one today, on a repository whose documentation promises
# an air-gapped install path.
#
# Run it after building the images:
#
#   docker build -f Dockerfile.controller -t pleiades/controller:dev .
#   make image-scan
#
# IMAGE_SCAN_SEVERITY selects what fails the run. The default stops at HIGH
# and CRITICAL because a distroless base reports a long tail of LOW findings
# in packages nothing in these images calls, and a gate that is always red
# is a gate nobody reads.
IMAGE_SCAN_SEVERITY ?= HIGH,CRITICAL
IMAGE_SCAN_IMAGES ?= pleiades/controller:dev pleiades/runner:dev

image-scan: image-tools
	@for image in $(IMAGE_SCAN_IMAGES); do \
		echo "image-scan: $$image"; \
		trivy image --quiet --scanners vuln --severity $(IMAGE_SCAN_SEVERITY) --exit-code 1 "$$image" || exit 1; \
	done
	@echo "image-scan: no $(IMAGE_SCAN_SEVERITY) vulnerabilities in $(IMAGE_SCAN_IMAGES)"
