# CI lessons

The rules drawn from failures in `make pr-check` and in GitHub Actions, each with the
[FAILURE_PATTERNS.md](FAILURE_PATTERNS.md) entries behind it. Read them before writing a test that starts a
container, opens a port, waits on timing, or touches the file system, and before opening a pull request.

The failures themselves are counted by `tools/failures`, in two local ledgers: one for `make pr-check` runs
(written by every run) and one for GitHub Actions runs (`go run ./tools/failures record-actions -pr N`).
`go run ./tools/failures report` maps the crossover. A test that fails only in Actions is a hole in the
pre-push gate, and the report says when pr-check did not test its package at that commit (the 631 shape). One
that fails only in `pr-check` is this machine's environment. One called contention run after run needs a look,
not another rerun. `go run ./tools/failures watch-pr -pr N` follows a pull request's checks and records its run
when they finish. No FAILURE_PATTERNS title carries a `[ci]` marker, so the ledgers, not the titles, say which
failures CI found.

Append a rule when a diagnosis teaches one; name the failure patterns it comes from. Never renumber.

## Before the pull request

1. **A change to a shared package's behavior needs its consumers' tests too.** `pr-check` runs the packages a
   branch changes (and a fixed census), not the packages that import them, so a consumer's assertion about the
   old behavior breaks only in CI. Until the scope selects reverse dependents, look for them yourself
   (go_symbol_references) and run them. FAILURE_PATTERNS 559, 631.
2. **`tests/e2e` runs only in CI.** A change that grows what the images build from (source, test data, a new
   top-level directory) is measured there against the build context's ceiling. Keep what no build reads out of
   the context rather than raising the ceiling. FAILURE_PATTERNS 630.
3. **A file-system assumption is a Windows bug until the Windows leg says otherwise.** Mode bits, "not found",
   symbolic links and path case all answer differently there; read the answer the way that system keeps it,
   and confirm absence with `Lstat`. A `Mode().Perm()` comparison gets its Windows answer when it is written.
   FAILURE_PATTERNS 544, 567, 615, 616, 628, 635, 636.
4. **A pass of `pr-check` is a pass of every leg at one commit on a clean tree.** A file left in the tree (even
   a moved, ignored one under a new name) costs the receipt; an unreachable machine costs the leg. A machine
   check makes room from its own trees and build cache before it refuses a full disk; what it refuses then is
   not its to remove. Clear the cause and run again rather than pushing around it. `make pr-check LEGS=bsd` runs
   one part again and keeps the rest; every record is stamped with its commit and tree, so the receipt still needs
   them all at one commit on a clean tree. LESSONS_LEARNED 271.
14. **A new leg runs once for real, through the command `pr-check` will use, before `pr-check` counts on it.** A
    leg's stand-in tests prove its parts; only the real machine shows which binary, OS build and tool version they
    meet. A leg drives its machine with a build its own run made, named by the check's own identity, never a
    literal tool name in shared code. FAILURE_PATTERNS 526, 675, 676.
16. **An edit to a file that holds a waived gosec finding runs `make gosec` before the commit.** A waiver is keyed by
    file and line, so lines added above the waived call move the finding, and the gate stops on an unwaived finding
    and a stale waiver. Review the waiver's reason again when you move it. FAILURE_PATTERNS 685.
17. **A lab VM kept only for checks is cleaned before every run, not refused.** Runs killed when a gate is
    interrupted leave Go's work and test folders behind, and that is the normal case. The check clears the login's
    Go build cache and those folders before each run (this refines 4 for such machines); a machine someone else
    uses is still left alone. FAILURE_PATTERNS 537, 688.
26. **A test tells how a command ran by asking the shell, not a device file.** `/dev/stdin`, `/dev/fd` and `/proc`
    have Linux's shape; FreeBSD's `/dev/stdin` is not a pipe without fdescfs mounted, so `[ -p /dev/stdin ]` read
    every command as detached on the FreeBSD leg, and the tests had reached `main` that way. Read what the shell
    itself holds (`$0`, a file the test wrote), and give the probe a control that reads both answers.
    FAILURE_PATTERNS 505, 906.
32. **A list a job sets for the tests to read is checked against the names the tests know.** A name that matches
    nothing turns its check off and says nothing: `PLEIADES_TEST_REQUIRE` listing a typo required nothing. Register
    a new need in `need.Names` when a test first calls `Require` with it; `Require` fails on an unknown name in the
    list, and `need`'s tests parse the module's `Require` calls and `ci.yml`'s lists. FAILURE_PATTERNS 930, 1047.
33. **A CI cache is keyed on what its entry holds, or saved only when it holds everything its key names.** A save that
    runs only on a miss makes an incomplete entry a permanent hit: a leftover temporary file, or a file only another
    shard fetches, is saved once under the key and never refilled. Keep temporary files out of a cached directory, and
    add the shard to a key when what is saved differs by shard. FAILURE_PATTERNS 1049.
34. **A schema change is tested against the previous release's database, not only the new one.** The upgrade runs this
    build's code (the backup and its encrypted-column census) against the old database before migrating it, so every
    table and column that code names may be absent there. Only `tests/e2e`'s upgrade gate runs that path, and it runs
    in CI, not in `pr-check`. Give code that runs before migrations a unit test on a database made before the change
    (`TestOpenExisting_AColumnTheSchemaLacksReadsAsEmpty`). FAILURE_PATTERNS 1273.
35. **Wait for the runs of the pushed commit, not for the pull request's rollup.** Right after a push the rollup can
    still list the previous commit's finished checks, and reads green for a commit CI has not run. Filter the runs by
    the pushed head SHA (`gh run list` with `headSha` in its `--json` fields) and wait until those exist and finish. FAILURE_PATTERNS 1173, 1275.
36. **A test that names an identifier one OS lacks carries that OS's build line from its first commit.** `syscall.Stat_t`
    does not exist on Windows, so a runtime skip beside it cannot stop the compile error, and the package fails
    pr-check's Windows vet. Start a test that reads `/proc` or `syscall.Stat_t` with `//go:build linux`, or put the
    identifier behind a build-tagged helper pair. FAILURE_PATTERNS 185, 1287.
37. **A parser of another system's tool output gets an internal test that feeds it crafted answers.** The tools on this
    machine reach only the branches their own output takes (no extended attributes listed here, no malformed answers),
    so a package floored at 100% falls under its floor at pr-check's coverage step. Cover each branch with a crafted
    answer, and measure the package against its floor before the gate. FAILURE_PATTERNS 731, 796, 1290.
39. **A new published schema, generated page or CLI command has a checker of its own, outside the packages it
    changes.** A file added under `docs/reference/schemas` needs a row in `tools/schemacompat`'s contracts table
    (`make schema-compat` names an unclassified file); anything the reference pages are generated from needs `make
    docs-gen-check`; a command or help text needs the help golden. Running the changed packages whole reaches none of
    the first two, so run each before `pr-check`, and name each in the brief of whoever builds the change.
    FAILURE_PATTERNS 661, 1311, 1322; LESSONS_LEARNED 462, 465.
42. **A test that reads the whole module's source runs on every `pr-check`, whatever the branch changes.** Such a
    test imports none of the packages it reads, so the changed-package scope and its direct-importer rule never
    select it, and a line added anywhere fails it first in CI. Its package goes in `PR_CHECK_ALWAYS` in the commit
    that adds the test. `internal/testsupport/need`'s registry test was outside that list, and a `Require` call
    given a sentence as its need failed `fast` after `pr-check` and `branch-containers` had passed. A skip names a
    need registered in `need.Names` (rule 32); the reason goes in the message, not the name. The list is kept by
    hand: no rule yet finds the other module-wide readers outside it, and they have not been counted. A case of
    rule 1 that no import shows. FAILURE_PATTERNS 631, 756, 1047, 1368.
43. **A `pr-check` pass is read leg by leg, since a leg with no machine set up does not fail it.** A leg whose
    settings file is missing (`tests/mac/.env`, `tests/bsd/.env`, `tests/win/.env`) records `not-run` at its
    `settings` step, and the run's verdict is still `pass`, so the tool does not hold rule 4. Before trusting a pass
    for a branch that changes code a machine leg covers, read the legs (`go run ./tools/prreport -leg mac`, or
    `-json`), and say in the pull request which legs did not run. CI tests nothing on FreeBSD or Windows.
    FAILURE_PATTERNS 1380; LESSONS_LEARNED 417, 464.

## Tests that do not fail by luck

5. **Never release a port and use it again.** Another process takes it in between; hold the listener, or ask
   Docker for the mapping. `internal/archtest` refuses the released-port shape. FAILURE_PATTERNS 123, 478, 601,
   607, 622.
6. **A timing assertion needs a margin no scheduler stall on the slowest leg reaches:** seconds, not a small
   ratio of milliseconds. The 2 GB Windows VM and a loaded CI runner stall goroutines for hundreds of
   milliseconds. FAILURE_PATTERNS 632.
7. **A goroutine choosing between "the context ended" and "the call is over" can pick either when both are
   ready.** Stop the watcher before the call returns (`context.AfterFunc` and its stop, or a stop that waits),
   and when one such watcher is fixed, sweep every watcher of that shape. A race like this fails once in CI and
   never in hundreds of local runs; reproduce it by delaying the goroutine (one CPU), not by loading the
   machine. FAILURE_PATTERNS 352, 633.
15. **A test of a protection has a control that shows the hazard without it, and every new case is seen to
    fail.** A fake that never answers can let a case pass by accident; an edit made by a script asserts its anchor
    matched before it writes. FAILURE_PATTERNS 436, 671, 679.
18. **A test asks for the capability it needs, not for a sign of it.** Skip on `docker info` failing and `docker
    compose version` failing, not on a missing `docker` binary; read Go's race detector platforms, not
    `CGO_ENABLED`. Installing a tool on a check machine changes which tests run there, and every proxy check is
    then wrong in a new way. FAILURE_PATTERNS 502, 683, 684.
19. **A test comparing two timings takes each side's fastest of interleaved rounds.** An average of calls in a row
    puts one stall on one side. A sweep for this class searches by shape (two measured durations compared), not by
    the names the last fix touched. FAILURE_PATTERNS 422, 687.
20. **A test that runs make clears what a parent make exports.** `MAKEFLAGS` and its kin reach the child through
    `go test` when the gate itself was started by make, and change what the child prints and does. FAILURE_PATTERNS
    686.
25. **A check that a planted value is absent from text holding random IDs plants a value the IDs cannot spell.** A
    substring search for `0644` over an entry carrying a random hex run ID finds it a few times in a thousand runs,
    with nothing leaked. Plant letters outside the random alphabet, and have the helper refuse a planted value made
    only of that alphabet. FAILURE_PATTERNS 236, 890.
30. **A file a test downloads comes from a cache named by its digest, never from the publisher on every run.** A pin
    fixes the bytes, not the server's availability. Pin the file in `internal/testsupport/pins.go` and fetch it with
    `testsupport.Download`, which checks the SHA-256 on every use, skips as `needs <what>` on a cold cache with no
    network, and fails where `PLEIADES_TEST_REQUIRE` names the need; a CI job that counts on the test requires it.
    FAILURE_PATTERNS 1045, 1048.
31. **A goleak snapshot is taken after a round trip with the far side, not when the connecting call returns.** The
    return proves the caller's side is set up; an in-process server starts its own goroutines on its own schedule, and
    one that starts after the snapshot reads as the test's leak. Order the snapshot after a call the far side answers
    only once it is set up, rather than ignoring its goroutine by name. Reproduce by delaying the far side's goroutine,
    as in 7. FAILURE_PATTERNS 169, 1046.
38. **An image a test builds pins every package it installs, the ones a pinned package brings included.** A pinned
    package's own dependencies resolve to the newest release on the day of the build, so a runner's fresh image and a
    cached local one are different images, and a new upstream release fails an unrelated pull request. List the whole
    resolved set (`pip list` in a verified image) with exact versions, raise it on purpose, and when a test fails in a
    package the branch does not touch, compare the fresh image's package versions with the cached one's first.
    FAILURE_PATTERNS 917, 1300.
40. **A test that asserts an order asserts one the product chose, and a test over random IDs is run several times
    before it is believed.** A list printed in the order a store or inventory returns it is in the order of its
    random IDs: a test naming two hosts in one order passes half the time, passes the local gate, and fails in the
    pull request, and a re-run alone is only another flip. Sort in the product (by name, or whatever a reader would
    look for), so a wrong order fails every time; a test that iterates a map passes in every order. FAILURE_PATTERNS
    962, 972, 1329.

## Docker Desktop on this machine

8. **Each Docker step a fixture leans on has its own transient failure under load**: the credential helper
   during a build or pull, port publishing, a published port forwarded through the wrong network, a container
   slow to report ready. Retry each on its own named error and nothing else; a failure that passes alone is
   contention only until it repeats, and CI's `repeats` job fails it once three of the last 30 CI runs
   tolerated it (`make ci-repeats`). FAILURE_PATTERNS 61, 575, 601, 622, 629.
9. **Clean Docker only when nothing is using it**, and never the cached test images or named volumes (the
   docker-clean skill and the docker-cleaner agent hold the procedure).
28. **A published port that refuses while the server says it listens is a lost bind until `make doctor` says
    otherwise, not contention.** Docker Desktop on Linux picks a container's host port from 32768 up without seeing
    the tests' sockets, and its forwarder cannot bind a port a test's own socket already holds (the kernel hands out
    ephemeral ports from the same range). It logs a warning in its own host-side logs and never retries, so the port
    refuses for the container's life while inspect still reports it, and the test passes alone because alone it
    holds few sockets. `make doctor` names the fix (an ephemeral port range below 32768); `internal/testsupport`'s
    greeting waits fail at once with `ErrPublishedPortLost` when a socket of ours holds the port. A native engine,
    as on CI, picks another port. Read the engine's own logs before calling any such failure contention.
    FAILURE_PATTERNS 470, 471, 481, 483; LESSONS_LEARNED 401.

## Reading a failure

10. **Read why it failed before calling it contention**: the first failure's own output, not the verdict line.
    The same test re-run alone can pass for a real race (633). Ask whether it has failed this way before
    (the ci-triager agent matches FAILURE_PATTERNS; `tools/failures report` counts recurrences).
11. **A required check that fails because another job did (`coverage` after a shard) has no cause of its own.**
    Fix the job it waits on.
12. **A fixture git ignores exists only in the tree that wrote it.** The machine legs test the committed tree, so
    they find it before CI does; `internal/archtest`'s `TestNoTestdataFileIsIgnored` refuses one under any
    `testdata` directory. Name a captured log `.txt`, or add an exception. FAILURE_PATTERNS 401, 634.
13. **A failure whose record holds no cause is unexplained, not contention.** The run record keeps 400 lines of a
    failure's output because a test that logs its own teardown buries its assertion far from the end. When the
    record still holds only teardown, run the test alone with its full output before naming a cause, and record
    what that run showed. FAILURE_PATTERNS 414, 668.
21. **When dozens of tests in one package fail with ordinary-looking errors, read the package's first failure.** A
    shared fixture built once (behind a `sync.Once`) reports its cause only in the first test, and every later test
    fails on what the fixture left out. FAILURE_PATTERNS 682.
22. **A build failure with no compiler output is unexplained, not real and not contention.** Record what the
    machine had free when it happened, then build the package alone on the same tree before naming a cause.
    FAILURE_PATTERNS 537, 690.
23. **A container test that leans on the host runs on a native engine before the pull request.** Docker Desktop is a VM;
    CI's runners are not. Host networking, the Docker socket, namespaces, PAM and cgroups behave differently, and
    pr-check does not run container packages by default. After `make pr-check` and `git push`, `make
    branch-containers` runs the branch's changed container packages on the runners (a dispatch of CI's
    branch-containers job, receipt in `.git/pleiades-branch-ci.json`); open the pull request only when it passes. It
    covers the container packages the branch changes, not the ones that only import a changed package (FAILURE_PATTERNS
    631 is still open), and nothing reads the receipt yet: the rule is remembered, not enforced. A change that narrows what pr-check selects names what it still runs, and keeps `PR_CHECK_ALWAYS`. FAILURE_PATTERNS 426, 446, 538, 755, 756; LESSONS 365.
24. **A failure only a leg you cannot reach has shown is mitigated narrowly and counted, and its cause stays unproven.**
    Retry only on the exact error, a bounded number of times, and only while the precondition still holds; count each
    retry and have a test log the count, so testgate prints it as a `note: ` line in every pass. A count of zero says
    the race did not recur in that run, not that the cause is gone; the failure pattern stays open until a run
    reproduces it. FAILURE_PATTERNS 448, 842.
27. **A govulncheck failure on a commit that already passed is a new advisory, not a regression.** The scan reads a
    live database, so a pull request's green govulncheck holds for the day it ran; main's push run and the scheduled
    `vulns` job are where a later advisory shows. Read the trace, take the released fix as its own commit on the
    branch in hand, and report it as a security finding. A rerun cannot turn it green, and `main` stays red until the
    fix merges. FAILURE_PATTERNS 552, 938.
29. **A failure only CI shows is unreproducible only on the runner's own versions.** Before ruling a CI-only failure
    out by local runs, read from the job log the versions the runner ran (the container engine, the runner image, the
    kernel, the toolchain) and set them beside this machine's. Where they differ, read the dependency's changes
    between the two and reproduce on the runner's version; a `docker:<version>-dind` container runs a given engine
    version. A `container.prune` check failed in CI on Docker Engine 28.0.4 from a bug fixed in 28.3.0, and 300 runs on
    29.8.0 here could never fail; a TFTP timeout came from the macOS kernel's port choice, which no Linux run could
    show. FAILURE_PATTERNS 448, 560; LESSONS_LEARNED 406.
41. **A gosec "could not type-check" with `undefined:` errors under `# command-line-arguments`, on code that builds,
    is the checkout's path, not the branch.** gosec hands a package to go/packages as absolute file paths, and a
    list over 16,383 characters is split and each part type-checked alone; `internal/ent`'s 180 files pass that
    from a worktree with a long name. Run the gate from a checkout with a short path, and do not shorten the path
    with a symlink or temporary directory named afresh on each run: that misses the build cache every time and can
    fill the machine's memory. After a gate is stopped, look for leftover `go list` and compile processes and read
    the free memory before starting the next one, or the memory floor stops it. Open until gosec-check has a real
    fix. (39 and 40 are in pull request #217.) FAILURE_PATTERNS 997, 1157, 1337, 1340; LESSONS 467.
