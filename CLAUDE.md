# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

**Always read and use `.AGENTS/AGENTS.md` first.** It is the canonical, authoritative rules
file for this repository (writing style, licensing, doc-comment requirements, testing
policy, Go conventions, the LSP-over-grep tooling mandate, and the architecture
mismatch/map verification protocol). Everything below is a supplement for orientation,
not a replacement for it.

**`HANDOFF_DOCUMENT.md`, `LESSONS_LEARNED.md`, and `FAILURE_PATTERNS.md` are each a short index; a
`*_ARCHIVE.md` sibling holds the full history.** Read the tracked file, not the archive, by default.
Open an archive only when you need a specific past entry's full detail (a prior session's writeup, a
rule's full reasoning, a bug's full symptom/fix). See `.AGENTS/AGENTS.md`'s Mandatory Documentation
Rules for how to append to both correctly.

## What this is

Pleiades (module `github.com/Subject-Void-LLC/the-pleiades`) is an object-oriented,
strongly typed automation mesh that also runs Ansible. Ansible support is a migration
on-ramp: a playbook lands unchanged, then converts to native typed collections over time.
It targets the same problem AWX/Ansible Automation Platform does (RBAC, audit trail,
scheduler, multi-user), not a single-laptop CLI replacement.

Read `docs/01-start-here.md` before assuming any feature works end to end. This is a
pre-1.0 project and the honest state is not what the docs' introductions might imply:

- **Crawl tier (the `pleiades` CLI) is real.** Single static binary, no server/DB/broker,
  connects over real SSH, genuinely executes `ssh_exec` against real devices. `pleiades adhoc
  <hosts> <method> key=value ...` runs one method with no runbook, through the same pipeline
  as `run` (`cmd/pleiades/run_pipeline.go`), and `run --json`/`adhoc --json` print that
  pipeline's report model as one JSON document (Phase 113). For an agent, `adhoc ... --json` is
  the way to call a method once; do not write a throwaway runbook for it. `pleiades doc --create-skill`
  (`cmd/pleiades/doc_skill.go`) writes `SKILL.md`, a skill teaching an agent those commands, the runbook rules and
  every built-in method from the live registry; external Collections are left out, since their text would become
  instructions an agent follows, and it replaces only a `SKILL.md` it wrote.
- **Walk tier's control plane is real and tested**: data layer, event bus, distributed
  locking, leader election, envelope encryption, inventory factory, RBAC, the CEL
  conditional engine, the workflow DAG builder, the HATEOAS API gateway, job dispatcher.
- **Walk tier's distributed execution plane reaches real devices as of Phase 16.**
  `internal/adapters/native/adapter.go`'s `Execute` resolves the dispatched runbook to a real
  compiled DAG and runs it through the same `engine.Executor` stack the Crawl-tier CLI uses,
  scoped to the one device the dispatch names, over the same real SSH transport. A Collection
  method runs inside a per-task subprocess (`ipc_parent.go`/`ipc_child.go`) so a secret crosses
  a real process boundary on stdin, never argv or the environment (PLAN.md Section 17.5). Proven
  end to end against real NATS and real `sshd` containers by
  `cmd/runner/ssh_mesh_release_gate_test.go`. Two honest caveats: the Controller resolves a
  device's credential and attaches it to the dispatch payload, so a secret rides the one
  JetStream stream and can persist there for up to its retention window; and PLAN.md Section
  17.4's full `CredentialStore` (rotation, Vault, PFX) is still unbuilt, with the Controller
  using the same file-backed store the Crawl tier does for per-device credentials.
- **Credential types and the injector engine are real (Phase 22).** A type is data
  (`internal/credtype`), an AWX export decodes into it with no translation layer, and its
  injectors are rendered by the one shared template engine (`internal/render`) and injected
  at fan-out into env vars, extra vars and generated files. Bound credentials reach a real
  `ansible-playbook` in a real container, proven by
  `cmd/runner/ansible_injection_release_gate_test.go` and by
  `tests/e2e/credential_injection_test.go` through the real binaries. Four caveats, each
  enforced rather than merely stated: `env` and `file` injectors are refused on the native
  Go path (Section 29.4 keeps the stricter rule there) at bind time and again at run time;
  one external secret source is implemented (`file`) and eight are declared-not-implemented;
  a prompted credential input is never stored, so such a job cannot be relaunched; and the
  one-per-kind binding rule is application-enforced, not a database constraint. The
  JetStream caveat above gets **larger in volume and identical in kind**: a template
  binding a cloud credential plus two file-generating ones puts several more secrets on
  the same message, including whole PEM bodies.
- **Named secrets are real on the Crawl tier (Phase 129a).** `pleiades add-secret <name> --field f`
  stores a value no device's login holds (a shared IKE key, a CA passphrase) in the credential file's
  `secrets:` section; a runbook names it `{{ secret.<name>.<field> }}` only in a parameter declaring
  `collection.Param.SecretRefs` (`net.ios.config`'s `lines`, every `prompts` answer), which the engine never
  renders and the method resolves through `sdk.NamedSecrets` just before the device reads it. Every named
  secret is masked by value in every run (`engine.WithKnownSecrets`), `net.ios.command`'s stdout is masked,
  and `validate` warns on a key written out. A Runner and an external Collection cannot resolve one yet
  (`sdk.ErrNoNamedSecrets`). Proven live by `TestCLI_ANamedSecretKeysAnIKEv2TunnelAndNeverShows`.
- **Stored facts are sealed at rest on both tiers (Phase 41).** The Crawl tier seals each line of `.pleiades/facts` under a
  key derived from the project master key, bound to the device, file and offset (`internal/facts/atrest.go`); a project
  with no master key stores and reads no facts, and a file from before sealing is refused (`facts.ErrUnsealed`). On the
  Controller a fact row is found by `key_token` (an HMAC of its name bound to the device), its name and value are sealed
  together under the master key with the token as associated data (`internal/crypto/fact_hook.go`), and the change hash
  and the history chain are keyed too (`(*facts.Keys).ChainHash`); token, hash and chain keys derive from
  `PLEIADES_FACTS_DIGEST_KEY`, without which the Controller stores no facts and the facts routes answer 503. A Runner
  seals each `job.facts` batch to the Controller's public key on its dispatch (`sealed.PurposeFactBatch`); a dispatch
  with no key publishes no facts. Three things to say plainly: provenance (job, task, method, Runner), counts, times and
  sizes stay readable in the database and on the stream; the sealing migration is a contract (`internal/ent/migrate`'s
  `compat.go`, refused by `guard.go` while an older Controller's heartbeat is live, and the schema itself refuses a
  pre-sealing build's writes), so Controllers cannot be rolled one at a time across it; and the facts key is changed by
  setting the old one as `PLEIADES_FACTS_DIGEST_KEY_PREVIOUS`, which re-keys each device's history in one transaction
  (`internal/facts/entstore/rekey.go`). A device whose history does not verify is refused under the new key until it is
  repaired: `controller facts inspect` reports each device's state and its repairs act on one (#220).
- **Module catalog: 273 registered FQCNs; 271 implemented, 2 declared-not-implemented (2026-11-16).** These counts
  and every per-method status come from the generated
  `docs/reference/schemas/module-catalog.json`, which `tools/gendocs` builds from the real registry
  and which is authoritative over any hand-written tally in this file - read it rather than trusting
  this paragraph, which has gone stale before. By namespace, implemented: `virt` 83, `container` 37, `net` 37,
  `svc` 16, `file` 14, `win` 12, `ai` 11, `pkg` 9, `db` 6, `identity` 6, `wait` 8, `cloud` 4, `build` 3, `edge` 3, `exec` 3, `fw` 3, `scan` 3, `archive` 2, `fs` 2, `gate` 2,
  `http` 3, `pleiades` 3, `facts` 1. The `svc` group is the 6 `svc.systemd.*`
  methods, the 5 `svc.windows.*` ones, and the 5 generic `svc.*` ones that resolve a device's
  service manager and dispatch to whichever applies, all built on `pkg/remotesvc`. The `net` group
  is `net.ssh.ping`, the 4 `net.catalyst.*` methods, and, as of Phase 86.5, `net.cli.command` and
  `net.cli.config` (generic, built on `pkg/netcli.FromPrompt` against a device's own declared
  `cli_prompt` property) plus 4 Cisco-specific ones on `pkg/netcli.IOS`'s real paging,
  configuration-mode and error conventions, every one verified directly against a real Cisco IOS XE
  device: `net.ios.config`, and the follow-on `net.ios.facts` (parses `show version`/`show
  inventory`/`show ip interface brief`, and is the ONLY fact gatherer a Cisco device has, since
  `facts.gather` requires `FactGathererCapable` which no Cisco device type declares),
  `net.ios.ping` (pings FROM the device, a different question from `net.ssh.ping`'s "can this
  platform reach the device"), and `net.ios.save` (`write memory`). `net.ios.command` (2026-10-20)
  runs one exec-mode command and, like `net.cli.command`, answers the questions it asks
  (`prompts:` written by the author, `refuse:`, `expect_disconnect:` for a reload) through
  `pkg/netcli.Session.Dialog`, reading the parameters in `pkg/clidialog`; `ask:` hands a question
  nobody listed to a model (`pkg/aitask.Chooser`, Crawl tier only), which picks one of the
  author's own answers by id or refuses and never types its own. It is proven against a scripted
  switch, not yet a real one. Two families are not terminal sessions at all. `net.netconf.config`
  (Phase 74a) and `net.netconf.facts` speak RFC 6241 NETCONF over an SSH subsystem channel
  (`pkg/netconf`, implementing the shared `pkg/datastore` port), so a rejected element comes back as a
  structured error carrying the device's own error-tag and the XPath it objected to, rather than as a
  line of vendor text; parameter names are `ansible.netcommon.netconf_config`'s. `net.netconf.config` reads
  what an edit can touch before and after it (`netconf.EditFilter`, with-defaults explicit), so `changed` is
  read, records the undo of what it creates before the edit (a removal built only from the task's own content;
  a change to what was there records none, since its undo would keep device-read configuration in the journal;
  `pkg/yangdoc` is the canonical form RESTCONF shares), and checks only with
  `candidate_check: true` through a locked candidate (`Session.LimitToCheck`), from the CLI only
  (`sdk.StagedChecks`), on a server the conformance suite qualified: Netopeer2 alone, not yet IOS XE. `net.restconf.config`
  and `net.restconf.facts` (Phase 74b) speak RFC 8040 RESTCONF over HTTPS (`pkg/restconf`) to a
  `generic_restconf` device: change detection by reading before and after, an exact recorded undo for
  a create, secret references in content; `wait.restconf` and `wait.netconf` wait for each listener.
  Both families discover the device's YANG library on every session, and the `yang.*` facts are
  protocol-neutral (each protocol's own modules go in `netconf.modules`/`restconf.modules`). `net.yang.schema` saves
  modules' YANG source into the project over either (NETCONF's get-schema, else RESTCONF's library URL at the device's
  own origin, chosen at plan time or by `via:`, `Manifest.AlternativeParam`), masked by known secret values only, never
  by the configuration masker; proven on Netopeer2, not on a Cisco device or the Walk tier. RESTCONF is
  proven on a real Catalyst 8000V by `TestCLI_RESTCONFFromDayZeroToDayN` (2026-11-15), NETCONF by
  `TestCLI_NETCONFAndRESTCONFFromDayZeroToDayN`; neither on the Walk tier. gNMI (Phase 74c) is the third:
  `net.gnmi.facts`, `net.gnmi.config` (after `nokia.grpc.gnmi_config`: deletes, replaces and updates as one Set,
  every path read before and after, the exact undo of the highest node a create made) and `wait.gnmi`, over
  `pkg/gnmi` (Capabilities, Get, Set, Subscribe ONCE/POLL/STREAM, and gNOI System.Time, File.Stat and
  CertificateManagement.GetCertificates, read-only) to a `generic_gnmi` device (`GNMICapable`, the `gnmi`
  transport), a type of its own beside `generic_grpc` because gNMI's credential is username and password
  metadata where `generic_grpc`'s probe sends a bearer token. TLS is `pkg/devicetls`'s; plaintext gRPC
  (`grpc_plaintext`) and a credential over it (`grpc_allow_plaintext_credentials`) are two explicit flags, warned
  about on every use. Its `yang.*` facts come from Capabilities, which is no YANG library, so
  `yang.completeness` is always partial and no `yang.modules_digest` is recorded (`gnmi.models_digest` is its
  own). Proven on a real Nokia SR Linux 26.7.2 in a container by `TestCLI_GNMIFromDayZeroToDayN` and
  `pkg/gnmi/gnmilive`, which also holds the client to Stratum's stratum_bmv2; not on the Walk tier.
  **The short and decision-relevant list is what is NOT implemented, both of them:**
  `net.junos.config` and `net.eos.config`, which need a `JunosCapable`/`AristaEOSCapable` device
  type that does not exist yet (Phase 74d). (`file.template` is implemented: the engine renders the
  template through `internal/render` and hands the method the rendered bytes, since a Collection may
  not import `internal/`; the method then writes them exactly as `file.copy` does.)
  Each returns an explicit "declared but not implemented" error rather than a silent
  no-op, though that error is a backstop rather than the mechanism: the dispatcher refuses any
  method whose `Status` is not `StatusImplemented` before its body is ever called
  (`internal/engine/collection_action.go`).
  `exec.command` was the first write-capable method and the first built on `pkg/remoteexec`,
  the shared SSH execution primitive a Collection may import (a Collection may import only
  `pkg/`, so `internal/transport/ssh` is unreachable from one and is now a thin adapter over
  the same primitive). Every implemented method declares `collection.Reversibility` (a bool plus
  a required reason when false, enforced at registration), and a run that changes something emits
  the concrete reversing instruction via `sdk.RecordInverse` as an `inverse` stat holding an FQCN
  and resolved params. The method declares on `Reversibility.Inverses` (`sdk.InverseSpec`) which
  of its undo's params are identifiers the journal may keep (`Record`); only those reach the
  journal's `inverse_params`, and everything else is withheld. **Rollback is real (Phase 40) on
  both tiers**, planned by one pure planner (`internal/rollback`): `pleiades rollback <run-id>`
  (plus `pleiades journal list|show`, a strict journal reader, and `.pleiades/run.lock`) and
  `POST /jobs/{id}/rollback`, whose job dispatches on its own subject
  (`topology.RollbackSubject`, durable `runner-rollback`) so a Runner that predates it never
  runs the undone runbook in its place. It refuses as a whole before contact unless each gap is
  accepted by name (`--leave`, `--allow-partial`, `--allow-unknown`, `--despite-run`), resumes a
  rollback that stopped partway, and holds each recorded undo to the method's declaration (and,
  on the Walk tier, to the runbook the job ran, on the Controller and again on the Runner). A
  task's `rollback:` list (not hashed into `DAG.Version`, so it can be written after a failure)
  wins over a recorded undo. External Collections' recorded undos are never replayed. A block's
  `rollback_on_failure: true` undoes its own completed tasks on a device inside the run, newest first, before its
  rescue (`internal/engine/rollback_on_failure.go`), journaled as `<node>.undo[k]` with `RollbackOf` naming the run
  itself, which the planner reads as already undone; `validate` refuses it over a task whose undo is not exact.
- **The scheduler is real (Phase 23), and since Phase 21's C1 seam it schedules more than
  templates.** A schedule is an RFC 5545 recurrence attached to a `launchable.Target`: one row
  in the `launchables` table standing for a job template or for a project whose run is a sync,
  with `internal/launchable` holding the open registry of those TYPES. That is a different axis
  from `launch.Kind`, which says which ENGINE runs a definition, and conflating the two is what
  left a project unschedulable for three phases (LESSONS 208,
  `.SPECIFICATION/AWX_PARITY_ROADMAP.md` section 1.1). Both sorts fire through one
  `Scanner.fire` and one `launchable.Router` (a map lookup, never a type switch; asserted by
  `internal/archtest`), each type's launcher being composed in `cmd/controller`: the Dispatcher
  for a template, `internal/project`'s Runner for a sync. Writing a schedule requires the scope
  the target's own type declares (`runbook:execute`, `project:write`), not merely
  `schedule:write`, which was a real hole (FAILURE_PATTERNS 268), and every refusal a type can
  make is made at the write through `Preflight` rather than discovered unattended. The API field
  is AWX's `unified_job_template`, with `template` kept as a deprecated write alias.
  `internal/schedule/rrule` is a
  hand-rolled, deliberately bounded engine (no new dependency, following `pkg/filters/cron.go`),
  and its AWX parity is *earned rather than claimed*: `tools/genrrulefixtures` generates golden
  occurrence vectors from python-dateutil, the library AWX itself schedules on, and Python is
  never a build or CI dependency. `internal/schedule.Scanner` gates on the
  `pleiades-scheduler-leader` lease `cmd/controller` had elected and ignored since Phase 4, taking
  `isLeader func() bool` exactly as `dispatch.Reaper` does, so the package imports neither
  `internal/election` nor `internal/lock` (asserted by `internal/archtest`). Firing goes through
  each type's own launcher, which for a template is the same `LaunchTemplate` a manual launch
  takes. Five things are worth knowing before describing it: the recurrence grammar is a bounded
  subset refused at *save* time, not run time; missed runs are **coalesced** to one, with a
  durable `skipped` row for each that did not happen; a schedule fires once because of a unique
  index on `(schedule, occurrence_at)` claimed before launching, **not** because of leader
  election, whose two-second fencing-token-less lease cannot promise it; a template bound to a
  prompted credential, or a saved configuration answering a survey password, is refused outright,
  because neither value is stored and replaying one unattended forever is worse than doing it
  once; and a target already running (a project mid-sync) is a **skip** carrying
  `already_running`, never a failure, since a failure would be retried for as long as the first
  run lasts.
- **Check mode is real for 253 of the 271 implemented methods (Phase 46; counts from the generated catalog, 2026-11-16).** `pleiades run --mode
  check` runs each task's declared `Descriptor.Check` (`collection.ModeCheck`; the
  manifest's `SupportsCheck` must agree, enforced by `Register`) and names every other
  task as unchecked, ending non-zero. The engine refuses a check result carrying an
  `inverse` stat, never journals a check, and admits simulate-locked devices only in check
  mode (`engine.LifecycleAdmitsIn`, shared with `validate.LifecycleRule`). Most methods
  predict through one body shared with `Invoke` that branches on the mode after the same
  reads and refusals; read-only ones set `Check` to their own `Invoke`. A method that
  checks only some calls answers the rest with `collection.CannotCheck`, and when the
  params alone decide (`exec.command`/`exec.shell` guards, `http.request`'s method) also
  sets `Descriptor.CheckCall`, which validation calls to refuse `check_mode` on such a
  call. The eighteen methods with no check (`container.exec`, `net.cli.*`, `net.ios.command`,
  `net.restconf.config`, `net.gnmi.config`, `virt.clab.node.exec`, `virt.clab.vxlan.delete` and the ten waits, `http.wait`,
  `wait.netconf`, `wait.restconf`, `wait.gnmi` and `wait.snmp` among them; twelve of them re-confirmed in C2c, 2026-11-02, when nine others gained a check, and `net.netconf.config`, then the thirteenth, gained its gated check through the candidate on 2026-11-16) each carry
  `Manifest.NoCheckReason`, which `internal/archtest` requires of every built-in without
  check support. The generated module catalog's `supportsCheck` is the authority. The
  Walk tier runs checks too: the runbook launch kind's `mode` field (`launch.ModeField`, a
  `TypeChoice`) is resolved by its own narrowing rule (`launch.resolveMode`: a check at any
  layer wins without the template opening the field, execute beneath a check is refused),
  `POST /templates/{id}/check` forces it, and a check is published on its own subject
  (`topology.CheckSubject`, durable `runner-check`) that only a check-aware Runner reads,
  through `routing.CheckOnly`, so an old Runner never runs one for real. The job shows its
  mode (`dispatch.Job.Mode`) and, once finished, whether the check was complete
  (`dispatch.Job.CheckCoverage`, from each device's unchecked count, which the Runner
  reports through `wire.Outcome`, the second return of every execution adapter). The check
  route needs `runbook:check` (`auth.ScopeRunbookCheck`, implied by `runbook:execute` in
  `Identity.HasScope`); a check launched without `runbook:execute` never runs an external
  program's Check (`dispatch.Job.ExternalChecks` to `wire.DispatchPayload.ExternalChecks`
  to `engine.WithExternalChecks`, off by default). Phase 35's conversion classes (observe, asserted,
  imperative) are cross-checked against each method's check support, disagreements listed with a
  reason in `internal/forge/playbook`'s `reviewedCheckClass`. A runbook, block or task
  can ask for a check with Ansible's `check_mode: true` (`engine.CheckModeFlag`, copied
  down by the builder, resolved per task by the one shared `engine.TaskMode`); `false`
  is refused at parse, and validation refuses it on an uncheckable action or when a real
  task's condition reads a checked task's result. An unknown top-level runbook key is
  refused (`engine.RunbookKeys`, FAILURE_PATTERNS 252). A check from an external program is
  never run against a simulate-locked device (`collection.Descriptor.Provider`, set only by
  the loader; FAILURE_PATTERNS 253): it is reported unchecked there. The engine stamps
  `predicted: true` (`sdk.StatPredicted`, and `sdk.DiffPredicted` in the diff) on every
  check result and refuses it on a real one; an incomplete check exits 3 and
  `--allow-unchecked <method>` accepts named gaps.
- **Network change verification is real on the Crawl tier (Phase 127b).** `net.batfish.check` holds candidate
  configurations (`frr`, `cisco_ios`; masked by `pkg/netcfg` first) to a `batfish` device's model through
  `pkg/batfish` (Batfish's REST API from Go), with assertions, link-down scenarios and a fail-closed refusal of
  every unrecognised line and every feature measured to be parsed but not modelled (`coverage.go`: Cisco GLBP,
  IP SLA, SLA tracking, BFD, NHRP, and IOS XE's `Mgmt-intf` management VRF, whose interfaces Batfish
  deactivates), each accepted only by name with a reason. Proven on a real IOS XE router's own running
  configuration by `TestCLI_BatfishModelsARealIOSXERunningConfig` (the CML sandbox, over Telnet). `net.frr.*` (through `vtysh` and
  `frr-reload.py`), `wait.routes`, `net.trace` and `net.ovs.*` apply and verify; `pleiades import-containerlab`
  reads a lab's `topology-data.json`. FRR and Open vSwitch are `generic_ssh` devices granted `FRRCapable` and
  `OpenVSwitchCapable` by onboarding. Proven against real FRR, Open vSwitch and Batfish containers
  (`testsupport.StartNetLab`, whose networks are named so the management one sorts first: Docker Desktop
  forwards a published port through the first-named network). Arista EOS and Junos formats wait for Phase 74d.
  Since Phase 129b a CML lab's link can be failed and captured: `virt.cml.link.stop`/`start` (each the other's undo) and
  `virt.cml.capture.start`/`stop` (the pcap written into the project through `sdk.ProjectFileWriter`), and
  `net.pcap.summary` (deviceless, on `pkg/pcapsum`, stdlib plus `x/net/http2/hpack`) counts it as encrypted, key exchange
  or cleartext per address pair, reading each TCP connection by its bytes (SSH after NEWKEYS and TLS application data
  encrypted unless they read as text, which catches TLS NULL suites and the SSH none cipher; HTTP/1.x, HTTP/2 and gRPC
  in the clear named, with credential headers flagged by name, never value, HTTP/2's through a bounded HPACK decode).
  Credentials are searched in HTTP/1.x and HTTP/2 headers only: Telnet, FTP, SNMP communities and URL query strings
  are not, so `cleartext_credentials` 0 is not proof none crossed; `headers_unread` counts what could not be
  searched. IPsec is `protocols.esp`, not `encrypted`. Proven live by the CML secrets gate; SSH, TLS, HTTP/1.1 and
  gRPC by real sessions in `pkg/pcapsum`'s tests. The GNS3 equivalents are not built (work set aside in a stash).
- **An external Collection defines capabilities as data (Phase 127a).** `pkg/capability.DataDefinition`,
  registered by the loader, granted by the program's read-only probe at onboarding (Crawl tier only) or by an
  admin's assertion (`pleiades grant-capability`, `POST /inventory/devices/{name}/capabilities`, scope
  `inventory:assert`), and recorded in the one reserved `granted` property.
- **SSH connections persist between a device's tasks by default.** `pkg/remoteexec.Pool`
  lends connections through `sdk.Connect` whenever the method's `RunbookContext` implements
  `sdk.ConnectionPooler`, so no Collection changes to take part. Crawl: `pleiades run
  --persist-connections` (default on). Walk: the runbook launch field `persist_connections`
  (`on`/`off`) and `wire.DispatchPayload.PersistConnections` (absent means off), honored by one
  session child per dispatch (`--internal-collection-session`,
  `internal/adapters/native/ipc_session.go`; `pkg/external.ServeChild` is unchanged). The device
  ladder is the `persist_connections` property through `engine.PersistFor`, and off at either
  ladder wins. Reuse is refused on a key mismatch (address, credential identity, host key mode,
  known_hosts path), any change to the known_hosts content, a failed keepalive, or a tainted
  connection (a shell, subsystem, streamed process or cut-off command). A method whose manifest
  sets `EndsLoginSession` (the six identity methods, `pleiades.builtin.connection.reset`) closes
  it after a real run. `net.ssh.ping`, `wait.connection` (`sdk.ConnectFresh`: its question is the login
  itself) and the transport actions never pool. Every command a `Conn` sends reaches `/bin/sh`, whatever the
  account's login shell (`pkg/remoteexec/shline`: one single-quoted word of `\0NNN` escapes every login shell passes
  on unchanged, owner decision 2026-11-03, `ssh_exec` included); `Conn.Raw()` sends as written only for a device
  `inventory.ExecIsPOSIX` says is not a POSIX shell (a network CLI, or onboarding's `shell: no posix sh`; the value an older onboarding wrote, `not posix`, is read as unrecorded). A NUL is
  refused. `PLEIADES_TEST_LOGIN_SHELL=fish|tcsh|zsh` runs the sshd-backed suites under that login shell, and
  `internal/archtest` keeps SSH sessions inside `pkg/remoteexec`.
- **Generic device types are real (Phase 111).** `generic_ssh`, `generic_netconf`, `generic_restconf`,
  `generic_gnmi`, `generic_snmp`, `generic_http` and `generic_grpc` (`internal/inventory/devices/generic`) take their capabilities beyond a small baseline
  from the device: `internal/inventory/onboard` probes it over its protocol (one prober per type on a
  `pkg/registry`) and records the result in the reserved `discovered` property
  (`pkg/inventory.DiscoveredProperty`), which only `record.Base.RecordDiscovery` writes and every other
  write path refuses (`add-host --set`, `hosts.yaml`, sync create and update, `AddInfo`/`RemoveInfo`).
  A generic device starts `discovered` (`record.InitialState`), which runs nothing. CLI `pleiades onboard`;
  Controller `POST /inventory/devices/{name}/onboard`, scope `inventory:onboard`, which `inventory:write`
  does not imply. The SSH probe grants the Linux capabilities only for a Linux kernel, and a FreeBSD
  or Darwin kernel POSIX file access alone (proven by `TestCLI_FreeBSDFileChecksMatchTheirRealRuns`, and
  on macOS by the file packages' tests and `make mac-check`'s own shipping through `file.copy`).
  `http.request` with a path `url` calls a device's own API with the device's credential
  (`pkg/httpapi`). A device's TLS is its own (`pkg/devicetls`): a pinned `tls_ca_pem`, `tls_server_name`,
  mutual TLS from the stored certificate, and for an old device TLS 1.0/1.1, legacy cipher suites or a
  credential over plain HTTP, each behind its own explicit per-device flag and warned about on every
  onboard and run (`sdk.StatWarnings`); `internal/archtest` keeps every weak version or suite name inside
  `pkg/devicetls`. **Walk tier:** a Runner rebuilds each dispatched device as its real type
  (`record.LookupType`) from `wire.DispatchPayload.DeviceType` and `DeviceProperties`, which carry only
  the keys that type declares its accessors read (`record.RegisterDispatchProperties`, held equal to the
  code by `internal/archtest` and refused if a key names a secret) plus its discovery; an older
  Controller's payload falls back to `pkg/external.Device`.
- **SNMP is real on the Crawl tier (Phase 97).** `pkg/snmp` (on `github.com/gosnmp/gosnmp`, not a
  `transport.Transport`) is the one client: GET, GETNEXT, GETBULK, a bounded walk and SET over SNMPv1, v2c and v3
  USM, built per device by `snmp.ClientFor` from `generic_snmp`'s record (`snmp.Parse`) and the SNMP family of its
  credential. SNMPv3 is the default; `snmp_version` 1 or 2c needs `snmp_allow_cleartext_community: true` and
  MD5 or DES `snmp_allow_legacy_algorithms: true`, each refused when it allows nothing and warned about on every
  onboarding and run (`snmp.Settings.Warnings`). Every USM auth protocol and every privacy protocol but 3DES (both
  AES-192/256 key extensions) is proven against net-snmp 5.9.4 (`pkg/snmp/snmplive`, `testsupport.StartSNMPD`);
  3DES is refused before anything is sent (`snmp.ErrUnsupportedPrivacy`): gosnmp and net-snmp lack it. Methods:
  `net.snmp.facts` (facts only over authenticated SNMPv3), `net.snmp.get` (one bound over all of a task's walks;
  the security tables under `snmpModules` never read), `net.snmp.set` (read before, read back, its undo recorded
  before the SET; `snmpModules` refused at run time; `secret: true` records no undo) and `wait.snmp`. A rollback
  never renders a recorded undo's params (`engine.Undo.Literal`, set by `rollback.Runbook`). Each declares `collection.Manifest.UsesSNMPCredential`, the
  one thing that puts a device's own SNMP family on a Controller's dispatch (`internal/dispatch/inject_snmp.go`).
  OIDs are numeric or from a small curated name table (`snmp.ParseOID`), not a MIB compiler. Proven end to end by
  `TestCLI_SNMPFromDayZeroToDayN`; not on the Walk tier, and no real legacy device yet.
- **Kubernetes clusters are devices; no Kubernetes method exists yet (Phase 119c).** `kubernetes_cluster`
  (`internal/inventory/devices/kubernetes`) is reached through `pkg/kubeapi`, the one package allowed to import
  client-go (`internal/archtest`), built from the record and its credential alone: no kubeconfig loading, no
  in-cluster config, no `KUBECONFIG`. `pleiades import-kubeconfig` and `POST /inventory/kubeconfig-imports` refuse
  exec, auth-provider, file references, skip-verify, proxies and impersonation by name. Onboarding records the
  version, every kind at every served version, the credential's SelfSubjectRulesReview, nodes, and each node's
  container (`node_engine_host`, proved by machine ID). A cluster takes only its own credential: a template's
  machine credential never reaches one (`record.RegisterOwnCredentialType`), and a bound `kubernetes_bearer_token`
  or `pleiades_kubernetes_client_certificate` (a code target in `internal/credtype`, injectors `{}` as AWX exports)
  becomes the secrets of the cluster whose API server its host names on the native path and AWX's `K8S_AUTH_*`
  environment on the Ansible path (`dispatch.ApplyInjection`). EKS tokens are minted in Go
  (`awscloud.EKSToken`). A `route` reaches a cluster for onboarding and Crawl runs (`sdk.Router`), never from a
  Runner. Clusters take a shared lease. `validate`'s `KubernetesKindRule` reads a parameter declaring
  `collection.ParamFormatKubernetesManifest`, which no method does until 119g.
- **Task params render, targets can come from data, and every method says where it runs (Phase
  117a).** A string in `params` holding `{{ }}` renders when its node dispatches
  (`internal/engine/render_params.go`, through the one `internal/render` engine each composition root
  hands in with `engine.WithRenderer`), reading `vars` (run/launch variables, never an injected secret),
  `nodes` and `result.<register>` (a register one device wrote; conditions have the same `result` root);
  a one-expression value keeps its type. A
  rendered `params.target` needs a literal `within:` and resolves to device names inside it only
  (`resolveBounded`). `collection.ExecutionContext` has `Site` (target, controller, hybrid) and `Device`
  (required, optional with `Descriptor.DeviceCall`, none); a call needing no device skips `hosts:` and
  runs once with no credential (`engine.TaskTarget`). `collection.Param.Format` (`command`, `url`) holds a
  rendered value to `| quote`/`| cli_token` or a fixed host, checked by `validate`'s `TemplateRule` and
  again at render. `pleiades run --extra-vars`/`-e`. **Walk caveat:** a Runner still runs every task
  against its one dispatched device (Phase 117b builds segmented dispatch), and the Runner's per-task child
  refuses a call with no device.
- **Plan-time checking covers transports and capabilities.** Since Phase 75
  `pleiades validate` refuses a task whose device reaches none of its method's `SupportedTransports`
  (`internal/validate`'s `TransportRule` and the engine's run-time gate share
  `collection.CheckTransports`; the vocabulary and the capability reaching each transport are
  `pkg/capability`'s `ReachedBy`, and `collection.Register` refuses an unknown name). The generic
  `pkg.*`/`svc.*` dispatchers declare the union of their concrete methods' transports and re-check
  the concrete one. Required capabilities, and for a method serving more than one kind of device its
  `Manifest.Alternatives` (`wait.routes`: FRR or Cisco IOS), are checked by `collection.Admits` at plan time
  (`CapabilityRule`, which also keeps the legacy `engine.ActionCapability` check for `ssh_exec`,
  `winrm_exec` and the other four transport actions), at a Controller's admission of each device
  (`dispatch.methodsAdmit`, with the transports, for every method the runbook names that the
  Controller knows: it links no Collection, so it reads the module catalog it embeds through
  `collection.ManifestOf`, as its rollback planner does through `BuiltinManifest`; not asked of a
  rollback job's devices), and by the engine before the method runs (Phase 117b). A task with a
  `when:` of its own (`engine.DAG.Conditional`) is left out of the plan-time and admission checks,
  transports included, and checked by the engine where its condition holds. `WindowsShellCapable`
  is a child of `CommandExecCapable`; the transport check is what keeps SSH-only `exec.command` off
  a Windows server.
- **One circuit breaker, `pkg/breaker` (Phase 75).** `pkg/remoteexec` (SSH, telnet, serial-over-TCP)
  and `pkg/winrmexec` share it (the WinRM path's one breaker lives in `pkg/winrmexec`;
  `internal/transport/winrm` has none of its own); every platform instance is an unexported field, and
  `internal/archtest`'s `TestNoPlatformCircuitIsReachable` refuses one anywhere a Collection could
  reach. Only a network failure counts: a refused credential (SSH's "unable to authenticate", a
  WinRM 401 or TLS alert) and an SSH host key known_hosts refuses (unknown, changed or revoked) are
  neither retried nor counted, and not taken as proof of health either: `breaker.RecordRefusal` keeps a
  failure streak and an open circuit as they are, and hands a half-open probe to the next caller
  (FAILURE_PATTERNS 1230; a WinRM certificate this side refuses is the same). The half-open probe is leased, so a lost
  one is reissued after a cooldown (FAILURE_PATTERNS 146, 398). Since Phase 112 WinRM's breaker lives
  in `pkg/winrmexec` (one circuit per address and port, shared by `winrm_exec` and every Collection
  calling `winrmexec.Execute`, so each failure is counted once), and the waits (`wait.connection`,
  `win.reboot`, `exec.winrm.shell`'s reconnect) go through `winrmexec.Waiter`, neither counted nor
  refused (`TestOnlyWaitsUseTheUncountedWinRMEntry`), which sends the credential only once the
  listener answers, stops at the first refusal and closes the circuit on success.
- **The web UI (`web/`) is a mockup.** Five of six routes render hardcoded content; the
  sixth (SSE log viewer) has three defects that stop it reaching a real Controller. This is a
  different thing from `internal/ui`, the server-rendered view registry the Controller actually
  serves, where most views are real; do not conflate the two when describing UI status.

When touching any of the above, do not describe it as more finished than it is - see
`docs/01-start-here.md#implementation-status` for the generated, current matrix.

## Common commands

```bash
make doctor          # what this machine can and cannot verify, and the command that fixes each gap; start here
make ci              # the whole strict gate: build vet fmt test-full test-repeat gosec gosec-platforms govulncheck coverage-measured docs-lint docs-gen-check helm-lint templ-gen-check workflow-lint
make test-full       # the one test pass (Phase 118): -race, -tags integration, -cover, -count=1, strict; records coverage in .coverage/
make ci-fast         # every container-free package, tolerant, then test-repeat: the fast loop, needs no Docker (a CI job)
make ci-containers SHARD=k/n  # one shard of the container packages (a CI job)
make cover-changed   # before a commit: the changed container-free packages' tests once, their coverage floors, and the added lines no test of theirs runs (11 to 28 seconds for three to five tool packages here)
make pr-check        # before every push to a pull request: what its required jobs run, for the packages the branch changes
make mac-check       # the branch's container-free packages on a real Mac (PLEIADES_MAC in tests/mac/.env), through pleiades; pr-check runs it when a Mac is named
make bsd-check       # the same on a FreeBSD machine a project manages (tests/bsd/.env), and make win-check on a Windows one (tests/win/.env, no -race); a VM one is started and shut down again around the run, its variable data on a second disk (PLEIADES_BSD_DATA, PLEIADES_WINRM_DATA), and pr-check runs them one at a time beside the Linux passes
make coverage-measured # the floors, from the coverage test-full or the CI jobs recorded, not from another run
make test-clean-room # the fast tier in a pinned Go container with no host tools, home or git identity: "works for others"
make ci-remote       # the static checks: `ci` minus every test target
make workflow-lint   # actionlint (pinned) over .github/workflows
make image-lock      # record in tools/testimages/images.lock the exact copy of each tagged test image; MOVE=yes moves them all
make build            # go build ./...
make test             # go test ./...
make test-race        # go test -race ./...   (required before calling anything "verified" per RULE 0)
make fmt               # gofmt -l check, hard failure on any unformatted file (excludes .claude/)
make fmt-fix           # gofmt -w, actually fixes it
make vet
make gosec             # go run ./tools/gosec-check - wraps gosec with gosec-waivers.json's per-finding waivers
make govulncheck
make coverage           # go run ./tools/coverage-check - ratchet against coverage-floor.json, not a flat 90% gate
make arch               # go test ./internal/archtest/...  - Section 25 layering rules as a real test
make docs-lint          # go run ./tools/docs-lint - fails if a gitignored internal doc is cited anywhere a user could see it
make docs-gen-check     # regenerates docs/reference and internal/api/wellknown, fails on any diff or untracked file
make tools              # installs gosec/govulncheck/actionlint at the Makefile's pinned versions; no-op when already correct
make hooks              # once per clone: point core.hooksPath at .githooks, enabling all three hooks below
make lsp                # verify gopls answers over MCP for this module (the agent's LSP tooling)
make commitgate         # go run ./tools/commitgate: the commit-time gate, against whatever is staged right now
make push-gate           # everything `ci` runs, with test-full's tolerant twin: a failure that passes re-run alone is reported, not blocking
```

**Tests run in GitHub Actions again (Phase 118), split by what they need.** Until then the
workflow ran no tests, because `make ci` never went green on a hosted runner: it ran the
suite three and a half times in one job (test-race, test-repeat, test-integration, which
reran every ordinary test under the tag, and a fourth run inside `tools/coverage-check`),
pulled every image anonymously from Docker Hub, and ran on two cores. Now `ci.yml` has
jobs `ci` (`make ci-remote` on three operating systems), `fast` (`make ci-fast` on Ubuntu)
and `fast-macos` (the same, in three shards through `make ci-fast FAST_SHARD=k/3`, since a
macOS runner fits one package at a time and the tier unsplit took 59 of its 60 minutes; advisory
until it has passed once, and jobs of its own so they cannot decide whether `coverage` runs), `containers` (`make ci-containers`,
six shards, images restored from a cache keyed on `tools/testimages`' list and its `images.lock`, with an
optional read-only `DOCKERHUB_TOKEN` and no LocalStack, whose tests skip there as
`needs localstack`; `tests/e2e` is timed in `tools/testgate/durations.json` test by test and
dealt to the shards that way, since whole it was fourteen minutes no shard count could beat,
and a failed e2e test's full, masked Controller and Runner logs are uploaded as
`test-logs-containers-<shard>`, through `PLEIADES_TEST_ARTIFACTS`), `coverage` (`make
coverage-measured` over the numbers those jobs uploaded, which runs and fails rather than
being skipped when one of them failed, since GitHub counts a skipped required check as
passed), `nightly` (`make test-full`, strict, no tolerance), `vulns`
(`make govulncheck` on the schedule, since an advisory lands without any code changing), `newest-runners`
(on the schedule, build, vet and the monitor tests only, on the images `ubuntu-latest`, `macos-latest` and
`windows-latest` name today, while every other job runs on a named image such as `macos-26`; it fails when
`macos-latest` or `windows-latest` is newer than the pins, and its failures open their own issue through
`alert-runners`, so the pins move on purpose rather than when GitHub moves a label), `repeats`
(`make ci-repeats`: `fast` and `containers` keep their tolerant pass's testgate record as a `testgate-record-*`
artifact for 30 days, and `tools/failures repeats` fails a test this run tolerated as contention when two of the last
30 CI runs, `main`'s or a pull request's, tolerated it too, since a real concurrency bug passes alone exactly as
contention does; a run that kept no record is named and not counted, and an unreadable history fails), `required`
(passes only when `ci`, `fast`, `containers`, `coverage` and `repeats` did: the one check a merge rule needs to name;
a run that skips it names it something else, since GitHub takes a skipped check as passed), `alert`
(`.github/scripts/ci-alert.sh`: an issue opened when the scheduled run or `main`'s own fails, and closed
when one passes), and
`branch-plan` and `branch-containers`, which only a dispatch with `packages` runs (`make
ci-branch-plan` checks the packages and sizes the shards with `testgate -shards-for`, then `make
ci-containers` runs them; see `make branch-containers` below). The
experimental `winrm` job was cut on 2026-10-29 (it had never passed and blocked nothing; the
lab's win-check VM is the WinRM target the pre-push gate tests). Every job is a
make target, so there is still no CI-only step. Every test job runs `tools/testgate`, which holds
the runner to the same memory and disk policy as every other machine (`tools/internal/headroom`,
below). The pull-request jobs use push-gate's
rule (a failure that passes re-run alone is contention, named in the job summary); the
nightly job does not, so a real concurrency bug that the rule cannot tell from contention
is still counted. Every `tools/testgate` run ends with a skip ledger (each skipped test and
its reason), because a skipped gate and a passing one used to print the same nothing, and on
GitHub writes it to the job summary with every failure and its output, pass or fail, since a
job's log needs admin rights to read. Test output is masked through `internal/redact` (by the
value of any secret-named environment variable, and by shape) before it is printed or written.

**One test pass instead of three.** `make test-full` runs `go test -tags integration -race
-cover -count=1` once, through `tools/testgate`, container-free packages together and
container packages `DOCKER_TEST_PARALLELISM` at a time, and writes each package's coverage
to `.coverage/`; `make coverage-measured` checks the floors from those numbers and fails a
floored package with no number (its tests failed or never ran). Each file also records what
each package's tests skipped for lacking (`testsupport.Require`'s `needs <what>:` skips), and
a package below its floor that lacked something is held to the lower floor `coverage-floor.json`
records for that under `without`, and named as unchecked when it has none: a floor recorded where
LocalStack ran cannot be checked by a run without it. It is safe only while no
file is tagged `!integration`, which `tools/internal/flakegate`'s
`TestNothingIsExcludedByTheIntegrationTag` holds true. The old `test-race`,
`test-integration` and `coverage` targets stay for a developer who wants one alone.

**One memory and disk policy, wherever the tests run (2026-10-29).** `tools/testgate` is the
one command every environment runs the tests through (this WSL host, the Mac, the FreeBSD and
Windows lab VMs, and a CI runner), so the policy lives there, in `tools/internal/headroom`, and
each machine is held to the same numbers rather than to a guess of its own. Before anything
builds, the run refuses a disk under 4 GB free where it builds or writes, naming what frees
space; it reads the machine's memory (and a cgroup limit it runs under, such as `capped`'s) and
lowers `-p` to what that memory fits, 1200 MB a package after the 1 GB the machine keeps, never
under 1; it sets `GOMEMLIMIT` to the package budget for every Go process it starts unless the
caller set one; a sampler reads the machine every five seconds, charges each running package
with the fall it sees, and stops the run (SIGTERM to go test's own process group, SIGKILL
thirty seconds later) when the memory free goes under 700 MB or the swap in use grows 3 GB past
where it began; and an interrupt to testgate stops the run the same way. A run stopped this way
reaches no verdict (its failures are the stop's, so none is re-run alone or counted) and its
record says why. Every record carries `headroom` (the memory and disk as the run began, the
lowest memory seen, the swap grown, the `-p` asked and used, each package's cost, and the stop
reason), and each pass ends with one line saying the same, so a kill or a build failure with no
compiler output (FAILURE_PATTERNS 690) is read from numbers rather than guessed. The budget's
numbers are measured and each says where it came from (`headroom.go`); move them from a run's
`package_mb`, not by feel. What each unit has needed rides with the tests in
`tools/testgate/resources.json`: for every package (and every test of `tests/e2e`, which the
shards divide) the seconds, memory and disk it took, least and most, over the runs that measured
it, with the host and the date. `make resources-record` folds a gate's measurements in, a lab leg's under its own machine; pr-check's
`resources` step and `make coverage-measured` hold a run to it (`testgate -resources-check`: an
unknown unit is named, and fails once the manifest says `complete`); and a local pass packs its
`-p` by the most memory the manifest records for its packages rather than a flat budget. Sharding
still balances by `durations.json` until the manifest has CI's numbers. What a CI runner, a lab VM and this machine do about disk before
the run differs (CI deletes unused toolchains, a lab VM clears its login's Go caches and
`go-build` leftovers, the Mac drops each run's build cache when it ends); what they do once the
run starts is now the same. The monitor's watchdog (`tools/monitor`) stays as the outer guard
around the whole `make` here.

**The gate is GitHub Actions (since 2026-10-13), not a local run.** A change reaches `main`
only by merging a pull request, and that pull request's checks are the gate: the repository's
ruleset ("Main Branch Guardrails") requires a pull request and requires the one check `required`
to pass (since 2026-12-17), reported by GitHub Actions itself, and it refuses deleting or
force-pushing `main`. That job passes only when `ci`, `fast`, `containers` (every shard),
`coverage` and `repeats` did, so a job is renamed, split or added in `ci.yml` alone; keep the name `required` and
its `needs` list. The
repository is public, so hosted runners cost nothing, and a pull request's checks finish in
about half an hour where `make push-gate` takes about an hour and a half here and has run this
machine out of memory. `make push-gate` and `make ci` stay for a developer who wants them
and for the refs below that still need a receipt. The schedule-only jobs (`nightly`,
`vulns` and `newest-runners`) never run on a pull request; dispatch the workflow on its branch when a change
touches them.

**Before every push to a pull request, run `make pr-check`; before opening one, `make branch-containers`.**
pr-check leaves container packages to GitHub Actions by default (`PR_CHECK_CONTAINERS=yes` brings them back; it
still runs `PR_CHECK_ALWAYS`, `internal/archtest` among them), because this machine's Docker Desktop is a VM and
the runners' engine is native: container tests that lean on the host passed here and failed first in a pull
request (FAILURE_PATTERNS 755, LESSONS 365). After `git push`, `make branch-containers` (`tools/branchci`)
dispatches `ci.yml`'s branch-containers job for the branch's changed container packages at the pushed commit,
follows the run its own dispatch named (a nonce in `run-name`), and writes `.git/pleiades-branch-ci.json`, removing
the old receipt first; open the pull request only when it passes. Two limits: it covers the container packages the
branch changes, not those that only import a changed package (FAILURE_PATTERNS 631), and no hook reads its receipt
yet. pr-check runs `ci-remote`'s static
checks but `govulncheck` (a scan that traces a vulnerable call builds the whole module's call
graph, over 4 GB here and 7 GB on a Mac; `make ci` and CI's `ci` job run it on every pull
request within minutes), vet for macOS and Windows, each package the branch changes (`tools/prscope`) in the tier CI gives it
through the same `testgate` passes, the container-free ones three times strictly as
`test-repeat` does, and `coverage-check -measured -scoped` over the floors of exactly what it
measured; the container-list guard and `internal/archtest` always run, and so does
`tools/testimages -served`, which asks a registry for the manifest of each image CI's containers
jobs will pull and this machine lacks (FAILURE_PATTERNS 465). It exists because
pull requests #54 and #55 kept failing CI on checks a local run makes in minutes (LESSONS
271), and it is enforced rather than remembered: a pass writes a receipt for the commit it
checked (`.git/pleiades-pr-check.json`, apart from the whole suite's), and `.githooks/pre-push`
refuses a branch whose tip it does not cover. Run it on a committed, clean tree. It is narrower
than CI, which still tests every package. Some packages it adds unchanged: a branch changing
`internal/validate`, `internal/engine`, `pkg/collection`, `pkg/capability`, `internal/catalog`,
`internal/inventory/devices` or `examples/` (a test file alone excepted, a rename counted by both its
paths) also runs the census (`tools/prscope/census.go`, FAILURE_PATTERNS 559): `cmd/pleiades`, which
validates every shipped example and runs the release gates, `cmd/runner`, whose gates run runbooks
through the Runner's validation, `internal/adapters/native` and `internal/forge/playbook`. That is
about twenty minutes more in the containers pass. `tests/e2e` is left to CI. Which tier a package belongs
in is not judgement: `tools/internal/flakegate`'s `TestEveryContainerPackageIsListed`
follows each test's calls through the module and fails when a package that starts a
container is missing from `DOCKER_DEPENDENT_PACKAGES`.

Read a pr-check run back from its record, not its logs. Each testgate pass, each OS check's leg
(with the records its machine's passes wrote) and each other step writes one to
`.coverage/pr/records`, and the run ends with `tools/prreport` merging them into `report.json`
there, holding pr-check's own exit status, so it never passes a run the gate failed. `go run
./tools/prreport` prints it again; `-json` is the same model for an agent, `-failures` the
failures that count with their output, `-skips` every skip by reason, and `-leg NAME` one pass
(`fast`, `repeat`, `containers`), leg (`mac`, `bsd`, `win`) or step (`images`, `coverage`,
`durations`, `sizes`). Each testgate record carries `headroom`: the memory and disk the machine
had, the `-p` the run used, what each package cost, and why a run was stopped early. A report for a commit other than HEAD says so on stderr. The report is a versioned
contract for tools, schema 2, published as `docs/reference/schemas/pr-check-report.json` from
`tools/internal/prreport`. A reader ignores unknown fields, treats an unknown verdict or outcome as not a
pass, and refuses an unknown major version. The verdict is `pass`, `fail`, `incomplete`, `running`
(begun, not a result) or `interrupted`, and each problem carries a stable `code`. An expected part with
no record is listed in `missing`.

`make hooks` now enables three hooks, not one. `.githooks/pre-commit` and `.githooks/commit-msg`
run `tools/commitgate`, which takes well under a second because it builds nothing, runs no test,
and reads the index rather than the working tree. It refuses what `.AGENTS/AGENTS.md` states
absolutely and a machine can settle: an em dash in any added line, a staged Go file gofmt would
rewrite, a Go file the commit adds with no docstring, an ent schema edit with no regenerated code
beside it or a new entity missing either dialect's migration, a subject that is not a conventional
commit, and a trailer crediting a model as an author. Rules that file states softly (the 300-line
cap), judgements a static check cannot settle (an error message opening with a capital) and a
package with a coverage floor that gains code with no test staged beside it print as warnings and
do not block. It deliberately does not build, vet, test or scan, and it cannot tell
whether a doc comment is true or a test is representative under RULE 0, so a green run is not
evidence of having followed that file. `git commit --no-verify` skips it.

There is still no CI-only step and no CI-only tool version - `gosec` and `govulncheck`
are pinned once in the `Makefile` (`GOSEC_VERSION`, `GOVULNCHECK_VERSION`) and installed
by `make tools` on both sides, so a local run and the CI job run byte-identical scanners.
Never `go install` either tool by hand at `@latest`: a newer scanner than the pin reports
findings CI will not, and an older one misses findings CI will. The one thing a local run
still cannot predict is `govulncheck`'s live advisory database.

**`.githooks/pre-push` does not run the gate. It sends each ref to its gate**
(`tools/gatereceipt`'s `routeRef`), judged by where the ref *lands*, so `git push origin
topic:main` is a push to `main`:

- a branch needs a `make pr-check` receipt for its tip (or the whole suite's), unless its tip is
  already on the remote's `main`; its pull request's checks still decide what merges (since
  2026-10-14, after pull requests #54 and #55 kept failing CI on what pr-check finds locally);
- `main` is refused, because it changes only through a pull request, and the ruleset refuses
  a direct push on the server anyway;
- a tag passes when its commit is already on the remote's `main` as this clone last fetched
  it (git passes the hook the remote's name). `main` never rewinds, so an old view of it is a
  subset of the real one, and a stale fetch can only send a tag to the receipt, never let one
  through;
- anything else, a tag off `main` or a ref nobody planned for, needs the local receipt.

For those, the gate is a process you run on its own schedule, and the push is a separate
action:

```bash
make push-gate     # or make ci, which is stricter; about an hour on a 20-core machine
git push           # the hook verifies in about a second
```

The reason is mechanical rather than stylistic. Git opens its connection to the remote
*before* running `pre-push`, because it needs the remote's ref advertisement to build the
hook's stdin. A hook that then runs a twenty minute suite hands git back a connection the
remote dropped long ago, and the push dies writing to it: SIGPIPE, exit 141, no output at
all, while the gate prints "all checks passed". That was reproduced five times here before
the cause was found, and nothing about it is discoverable from the symptom.

`make push-gate` and `make ci` each end by writing `.git/pleiades-gate.json` through
`tools/gatereceipt`, naming the commit they verified, which gate ran, and when. The hook
pipes git's own pre-push lines straight into `gatereceipt verify --push-stdin`, which
decides **each ref's tip**, and every decision lives in that command so it is unit tested
against real repositories rather than in shell that splits its own input.

What it lets through, and what each allowance is worth knowing for:

- the receipt's own commit, which is the ordinary push;
- an object that **peels** to it, because git hands a hook an annotated tag's *tag object*,
  not its commit, so a tag cut at the commit that just passed used to be refused at the one
  moment a developer is most certain they did everything right;
- a ref **created or fast-forwarded** onto a commit already inside the gated commit's
  history, since those commits travel under the gated tip anyway. Moving an existing ref
  *backwards* is refused, because the remote would then serve a tree no gate examined;
- a push that only deletes refs, which sends no code.

Everything else is refused, each with its own message and the command that fixes it: no
receipt at all, an unreadable one, one that does not say which gate ran or names a gate
this repository does not have, one dated ahead of the clock (an age is a subtraction, so a
future date used to mean a receipt that never expired), one past `MaxReceiptAge` (a day,
which exists for `govulncheck` alone, since that is the one check whose answer moves
without the tree moving; `make ci`'s receipt still covers it, pr-check's no longer runs it), a ref outside the gated history, a rewind, and an object that is
not a commit at all. `git push --no-verify` still skips the lot.

Two things this does **not** prove, both worth saying plainly. Only the tip is gated: a
push sends every commit its tip can reach, and an intermediate commit that does not compile
travels under a green receipt, exactly as it did under the hook that ran the suite inline.
And hooks are opt-in per clone (`make hooks`), so a fresh clone pushes with nothing checking
anything; the gate now warns at the end of a run when this clone is in that state.

This is **stricter** than running the suite in the hook, which is worth stating because it
looks like a loosening. That arrangement proved something about the *working tree* and then
pushed *commits*; with uncommitted edits those are different code, and nothing noticed. A
receipt is only issued from a clean tree, so the thing verified and the thing pushed are the
same object by construction. It is also issued only when HEAD did not move while the gate
ran, and the Makefile reads HEAD *while it parses itself* to make that checkable: the
receipt used to name HEAD as it was when the gate's last line ran, twenty minutes after its
first, so a commit made in that window collected a receipt for a tree nothing had examined
and nothing could notice, since committing leaves the tree clean.

`push-gate` itself is every check `ci` runs, with `test-full` swapped for `push-gate-full`,
the same one pass through `tools/testgate` without `-strict`; coverage comes from that pass
(`coverage-measured`), so it no longer needs a tolerant run of its own. It re-runs every
failure **alone** and decides on that: a test
that passes by itself lost a race and is printed as a warning, a test that fails again
fails the push, and more failures than `flakegate.MaxIsolationRetries` distinct tests fails
without re-running anything, because that many at once is a change that broke something
rather than a busy machine. `flaky-packages.json` (each entry with a written reason,
mirroring `gosec-waivers.json`'s per-finding convention) no longer decides anything: a
listed package gets **no protection from a real defect**, and an unlisted one is tolerated
anyway when the re-run says contention. Its entries supply the reason printed beside a
tolerated failure. `coverage-check -measured` reads the `flakegate.Measurement` that pass
wrote, so the floor check and the tests agree on what ran.
This exists because packages that provision real ephemeral Docker containers or real
multi-replica timing races (`tests/e2e`, `internal/lock`, `internal/event`,
`internal/election`, `cmd/controller`, and others `flaky-packages.json` names) reliably
flake under this kind of sandboxed environment's full parallel `-race` load -
`FAILURE_PATTERNS.md` #61 - and pass individually every time. `make ci` runs the same pass
with `-strict`, which re-runs nothing, and stays exactly as strict. A build failure still
fails `push-gate` exactly like `ci`, and so does any test that fails a second time on its
own.

Read that tolerance carefully all the same. The pull-request CI jobs apply the same rule,
so the only strict runs are `make ci` and the nightly CI job, and a real concurrency bug
fails together and passes alone exactly like contention. Watch the tolerated failures each
job summary names: a test that appears there run after run is not contention. Run `make ci`
itself, not just `push-gate`, before calling work verified.

Single test / single package:

```bash
go test ./internal/engine/...
go test ./internal/engine/... -run TestName -v
go test -race ./internal/lock/...   # internal/lock, internal/event, internal/transport/ssh dial real ephemeral Docker containers (NATS, sshd)
```

Required one-time tool setup (`.AGENTS/AGENTS.md`'s IDE & LSP Tooling section):

```bash
go install golang.org/x/tools/gopls@latest
# ensure $(go env GOPATH)/bin is on PATH persistently, not just in this shell:
# a bare `export` lasts one shell, and an agent's shell is never that shell

make lsp     # verify the language server works here before relying on it
make hooks   # once per clone: enable the pre-commit, commit-msg and pre-push hooks
```

### Use the language server, not grep, for Go

`.mcp.json` wires `gopls mcp`, the language server's headless MCP mode, in as a server named
`gopls`, and `.claude/settings.json` pre-approves it. A session started in this repository
therefore has eight typed Go tools: `go_search`, `go_symbol_references`, `go_package_api`,
`go_file_context`, `go_diagnostics`, `go_workspace`, `go_vulncheck` and `go_rename_symbol`.
Use them for any claim about Go call graphs, symbol usage or interface compliance.
AGENTS.md treats a grep-derived claim about Go semantics as a guess rather than evidence,
and the typed query is also much cheaper: `go_package_api` returns a package's exported
surface in a screen or two, where reading that package's files to learn the same thing costs
thousands of lines. Call `go_diagnostics` after every Go edit; it reports in about a second
the compile error a `go test` run needs a minute to reach, though it proves only that the
code compiles and never that the behavior is real (RULE 0 is unchanged).

`make lsp` is the check that the server really answers for this module, since a version
string proves nothing: it does a real MCP handshake, calls `go_workspace`, and looks for this
module's path in the reply. If the `gopls` tools are missing from a session then the server
did not connect, which is a broken setup and not a suspended rule: run `make lsp` to see
whether gopls or the wiring is at fault, use `gopls references` and `gopls definition` on the
command line for that session, and say so in the writeup. Grep stays correct for prose, YAML
and markdown.

### Project subagents

`.claude/agents/` defines six agents. Delegate to them instead of writing a general-purpose prompt that
repeats the house rules: each one already carries the gopls ladder, the no-build rule, the evidence format,
and the writing rules. Each reads `.IGNORE/agents-local.md` first when it exists (git-ignored; this machine's
memory limits, `gh` setup and lab names).

| Agent | Use it for | Changes files |
|---|---|---|
| `go-mapper` | how Go code works: where, who calls, how a value travels between tiers | no |
| `fp-reviewer` | the branch diff against FAILURE_PATTERNS and LESSONS before a PR or push; pass a lens to narrow it | no |
| `claim-refuter` | testing a finding, a "fixed" claim, a ticked roadmap item or a doc claim | no |
| `ci-triager` | a failed Actions run or a local `prreport`: real, contention, infrastructure, or a repeat of N | no |
| `records-keeper` | the end-of-branch records: failure patterns, lessons, handoff, changelog, roadmap ticks | records only |
| `docker-cleaner` | Docker itself failing a container test, or tens of GB reclaimable: prunes only what nothing uses, through `.claude/skills/docker-clean` | Docker only |

None commits, pushes, comments, reruns CI or touches a lab VM, and `docker-cleaner` refuses while a gate or test
run is using Docker. The main thread keeps to the machine's
concurrency limit across all of them.

### ent code generation

`internal/ent` is generated from `internal/ent/schema`. Never hand-edit generated files:

```bash
go generate ./internal/ent
```

A schema edit without regenerating is a silent no-op that still compiles - the worst
failure shape available.

Regenerating is only half of it. The runtime applies **versioned migration files**, not
`Schema.Create`, so a new entity also needs one per dialect or its tables never exist in a real
deployment (the generated Go client compiles and every unit test using `enttest` passes anyway,
because `enttest` does run `Schema.Create`):

```bash
go run internal/ent/migrate/gen/main.go sqlite   <name>
go run internal/ent/migrate/gen/main.go postgres <name>   # starts an ephemeral container
```

`internal/ent/migrate/parity_test.go` is what catches a dialect left behind.

### Catalog code generation

`internal/catalog/` and `internal/inventory/devices/{windows,aws}/` are generated from
`internal/forge/catalogdata`, driven through the real `pleiades forge` CLI (`tools/gencatalog`),
never hand-edited:

```bash
go generate ./internal/forge/catalogdata
```

Fix the data in `internal/forge/catalogdata` or the scaffold templates
(`internal/forge/collectionscaffold` / `devicescaffold`), never the generated output directly.

The command is idempotent and safe to re-run: every subcommand is invoked with
`--skip-existing`, so an entry already on disk is left exactly as it is (implementation,
hand-written tests and all) and only a genuinely new entry is written. It reports how many
files it wrote, which on an unchanged table is legitimately zero. Skipping is per ENTRY, not
per file: writing only the missing half of an already-implemented method would drop a
generated starter test asserting "declared, not implemented" underneath a real
implementation.

A method's `Doc` travels to the scaffold as JSON on `forge new-collection --doc-json`
(or `--doc-json @file.json`), so a scaffolded method comes out carrying the full reference
documentation `internal/forge/catalogdata` declares, rather than needing it transcribed by
hand before `internal/archtest`'s `TestCatalogDataDocsMatchTheRegistry` will pass.

`docs/11-extending-pleiades.md` has the full worked example, using `exec.winrm.shell`.

## Architecture

### The three tiers, and their composition roots

| Tier | Composition root | Adds |
|---|---|---|
| Crawl | `cmd/pleiades` | Offline CLI: static inventory, credentials, validate, run. Links inventory/engine/validate packages directly, no Controller dial. |
| Walk | `cmd/controller` + `cmd/runner` | API Gateway (embedded SQLite + NATS JetStream) and a stateless worker pulling jobs off a durable NATS consumer group. |
| Run | (not built) | GitOps-synced config, promotion gates, Ansible interop for unconverted playbooks. |

**These two labels were swapped on 2026-08-22.** Until then Walk named the offline CLI and
Crawl named the Controller/Runner tier, inverting "crawl, walk, run"; the ladder itself never
changed. Docs and archives were rewritten to the corrected names, but **git commit messages
were not** - a commit dated before 2026-08-22 saying "Walk tier" means what this table now
calls Crawl. The `W` in phase identifiers `W1`-`W6` is a leftover of the old name, not a
mnemonic. See `LESSONS_LEARNED.md` #153.

`cmd/demo` wires a minimal controller-adjacent stack for exercising the web UI's SSE log
stream in isolation.

Every `cmd/*` binary is a *composition root*: the one place concrete drivers get wired
into interfaces. Business logic never lives in `cmd/`; it parses args/config and delegates
into `internal/`.

### Layering rule (enforced by `internal/archtest`, not just convention)

- `pkg/` never imports `internal/`.
- `internal/engine` imports no concrete driver.
- Only a small allowlisted set of adapter packages may import a concrete driver directly
  (NATS, the ent SQL driver): `internal/api`, `internal/ent`, `internal/event`,
  `internal/lock`, `internal/runner`, `internal/topology`. Adding to this allowlist is a
  real design decision - `go test ./internal/archtest/...` fails immediately if it drifts.
- `cmd/` composition roots are exempt (wiring concrete implementations is their job).

### Core domain vocabulary

- **Runbook**: native YAML automation format (`id`, `hosts`, `tasks`, ...). Never call it
  a "playbook" (reserved for a real Ansible file).
- **Task / FQCN**: a runbook step names an action by fully-qualified collection name,
  `<namespace>.<method>` (e.g. `net.catalyst.device_facts`), and passes it `params`.
- **Collection**: a namespaced Go package implementing one FQCN as a
  `pkg/collection.Descriptor` (a `Manifest` of required capabilities/transports/status,
  plus an `Invoke` function). Lives under `internal/catalog/<namespace>/...`. Registers
  itself via package `init()`, made reachable only by a blank import from
  `internal/catalog/builtins.go`.
- **Capability**: what a device *can do* (e.g. `AptCapable`), matched structurally against
  a Go interface the device type implements - not what the device *is*.
- **Inventory item**: a managed device - name, type, properties, lifecycle state, version,
  history. Concrete device types live under `internal/inventory/devices/<vendor>/`.
- **Transport**: how a task's command reaches a device, auto-selected from device
  capabilities (`internal/transport`, with the real implementation in
  `internal/transport/ssh`).
- **Sync plugin**: implements `internal/inventory/syncplugin.Plugin`'s four-stage contract
  (`Connect` → `Discover` → `Classify` → `Sync`), verified by a shared conformance suite
  (`internal/inventory/plugins/conformance_test.go`) that every real plugin is driven
  through identically. Lives under `internal/inventory/plugins/<name>/`.
- **`when` / `when_or` / `when_cel`**: three ways to gate a task - Ansible-compatible ANDed
  list, ORed list, or a raw CEL escape hatch, compiled before execution.

### Extending the catalog (`pleiades forge`)

`forge new-collection` / `new-device` / `new-plugin` scaffold a new Collection method,
device type, or sync plugin (two gofmt-clean files each: implementation + test). None of
the three self-registers into the running binary - that requires a deliberate, one-line
blank import into the relevant `builtins.go` (`internal/catalog/builtins.go`,
`internal/inventory/builtins.go`, `internal/inventory/plugins/builtins.go`). This is
intentional: a generated-but-unwired file compiles and its tests pass, but stays invisible
to `pleiades doc --list`, `validate`, and the dispatcher until wired in.

Collection methods have one out-of-tree mechanism, **external Collections** (Phases 42
and 45, built 2026-09-18): a separate program built with the public `pkg/external` SDK,
loaded by `internal/loader` from the directory `PLEIADES_COLLECTIONS_DIR` names, in
`cmd/pleiades` (run, validate, doc) and `cmd/runner` only (`internal/archtest` enforces
both that and that `internal/engine` never reaches the loader). The program runs as a
child process BESIDE The Pleiades, never copied onto a device (the user's decision), speaking
the same `pkg/wire` ChildRequest/ChildResponse the Runner's own per-task child speaks,
through the one shared `external.ServeChild`. Its methods register through the ordinary
`collection.Register`, so validate, doc and dispatch treat them as built-in, and it gets
credentials exactly as a built-in method does (`InjectSecrets`: the template's bound
machine credential resolved at fan-out, or the device's own); the loader adds no
credential path, by the user's explicit rule. The trust
model is the directory's ownership and permissions, an approval list of exact builds
(`.pleiades-approvals.json`, written by `pleiades collection approve|revoke|list`, re-read
before every call), and a SHA-256 re-checked before every run, with the run executing the
very file that was checked (`/proc/self/fd`, never the path); there is NO signature
verification and NO registry (Phases 43 and 44 are unbuilt). Every namespace a built-in
method uses, plus `pleiades` and `ansible`, is reserved (`collection.BuiltinNamespaces`),
and each external method's `NodeResult` carries its `Provider` (program and digest). The
Runner loads external Collections before telemetry or any broker connection, so a bad
directory stops it at once, and it routes a method in process exactly when its descriptor
has a `Provider`. A method's engine version constraint is enforced only by a release
build: every binary reports one version from `internal/buildinfo` (stamped through
`-ldflags -X`, honored only when it reads as a release, else `<CurrentRelease>-dev+<commit>`; `pleiades
version` and `runner version` print it), the Runner and the CLI both hand it to the loader,
and a development build loads a constrained method with one warning per program. Text from a program (descriptions, error messages, stat values) is
third-party input: `internal/termsafe` refuses or escapes whatever a terminal acts on,
and an archtest keeps Go source free of invisible control characters (FAILURE_PATTERNS
256, 257).
Every run is confined with Linux Landlock (`internal/loader/confine*.go`) to its own
directory, system files, known_hosts, a private TMPDIR and `PLEIADES_COLLECTIONS_READ_PATHS`
grants (never one reaching `.pleiades/` or containing the home directory), and the parent
marks itself non-dumpable first (FAILURE_PATTERNS 251, 254). A seccomp filter
(`internal/loader/seccomp_linux.go`) refuses it any Unix socket but a pair joined to itself, and a supervisor
(`supervise_linux.go`, this executable re-run from the loader's `init`) stops whatever it started when the
call ends, at one stroke from Landlock ABI 6 (`launch_linux.go`) and within 5 seconds at best before it. `collection approve` asks before it runs the program at all. Each method declares a size (`collection.Size`, S default to XL; `internal/loader/limits.go`) that the approval may change per build: hard RLIMIT_DATA and RLIMIT_FSIZE, RLIMIT_NPROC inside a user namespace of the launcher's own (else a load warning), GOMAXPROCS, and the filter refusing memfd, System V and shared anonymous memory; memory is per process and scratch is not capped yet (a cgroup tier and a machine-wide budget are the next branch). Loading is refused wherever
Landlock or the filter is absent: every platform but Linux on amd64 or arm64. `forge new-external` scaffolds one. Device types and
sync plugins remain `internal/`-only (see `docs/11-extending-pleiades.md`).

### Control plane API (`cmd/controller`, `internal/api`)

Front Controller pattern: every route passes through tracing, metrics, structured
logging, rate limiting, authentication, then scope authorization, before its handler
runs. The route table (`internal/apispec`) is the single source both the real router and
the generated OpenAPI doc build from, and `apispec.Routes` refuses to start the router when
an `apispec.Endpoints` entry has no handler or a handler has no entry, so a route added to
the spec but never mounted fails at startup rather than answering 404.

Two independent authorization mechanisms, easy to conflate:
1. **Scope check**: a route's required scope (e.g. `runbook:execute`) against the JWT's
   `Scopes` claim. `admin` bypasses unconditionally.
2. **RBAC** (`internal/auth.ScopeResolver`): hierarchical RoleBindings (`viewer` <
   `operator` < `admin`) at a target (system/org/group/device), with explicit Deny always
   winning over Allow at the same or broader level. This decides who *can be granted*
   which scope; the scope check decides what a granted token can *call*.

A successful response's `_links` hypermedia array and an `OPTIONS` request's `Allow`
header are computed by one shared builder, so they cannot disagree.

### Documentation generation

`docs/reference/` and `internal/api/wellknown/` are generated by `tools/gendocs` from
source (catalog manifests, apispec, JSON schemas, CLI spec). `make docs-gen-check` proves
the committed tree matches a fresh run; regenerate and commit together, never hand-edit
generated reference pages.

### Internal-only documents (gitignored, never cite from anything a user can see)

`.SPECIFICATION/`, `.AGENTS/`, and any `.[A-Z]*`-prefixed path are gitignored (pattern
`.[A-Z]*` in `.gitignore`) and never ship. `.SPECIFICATION/PLAN.md` is the main spec.
`tools/docs-lint` (wired into `make ci`) fails the build if a citation into one of these
leaks into `docs/`, CLI `--help` text, a scaffolded project file, root-level Markdown, or
generated reference pages - there is no waiver mechanism for this check, unlike
`gosec-waivers.json`.

## Testing policy highlights (full detail in `.AGENTS/AGENTS.md`)

- **RULE 0 (Representative-or-nothing)**: a test only counts as verification if it runs
  the same config path the platform actually runs. A test that mocks the transport layer
  while testing transport behavior proves nothing.
- `internal/lock`, `internal/event`, and `internal/transport/ssh` run real conformance
  tests against ephemeral Docker containers (NATS, sshd) - Docker must be available.
- Coverage is a ratchet (`coverage-floor.json`), not a flat threshold: no package may drop
  below its recorded floor; a package with no floor yet is reported, not failed.
- Every `gosec` finding accepted into `gosec-waivers.json` needs an individually written
  reason - no blanket rule-ID or directory suppression.
