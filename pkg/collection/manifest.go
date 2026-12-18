// Package collection implements the Phase 31 Collection registry: the
// namespaced method registry (Descriptor, Register, Lookup) and the
// Manifest format describing what a Collection method needs from a device
// and whether it has a real implementation yet.
//
// pkg/registry.Registry[T] (Phase 6's Section 25 "typed generic Registry")
// already exists and already has two consumers (pkg/capability's
// capability vocabulary, internal/inventory/record's device-type table).
// This package is its third consumer, not a second Registry
// implementation: a shared primitive has exactly one implementation in
// this codebase, and a second one is a defect, not a variation.
package collection

import (
	"github.com/Subject-Void-LLC/the-pleiades/pkg/capability"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/sdk"
)

// Status records whether a registered Collection method has a real
// implementation yet, or only a declared Manifest whose stub returns an
// explicit "not implemented" error until it does. docs/hephaestus.md
// calls this the "declared is not implemented" guardrail: the gap between
// a catalog entry and its real behavior is data the tooling reads, not
// knowledge people carry.
type Status string

const (
	// StatusDeclared means the Manifest is registered but its method has
	// no real implementation yet; calling it must return an explicit
	// "not implemented" error, never a silent success.
	StatusDeclared Status = "declared"

	// StatusImplemented means the method behind this Manifest actually
	// runs.
	StatusImplemented Status = "implemented"
)

// PlatformTarget narrows a Manifest to a specific vendor, model, firmware
// range, or deployment context, matched against a device's classification
// and fact data at plan time. It is never a capability: Phase 32's
// capability-granularity decision draws this line explicitly: capabilities
// stop at the protocol/family floor (AptCapable, JunosCapable), and a
// specific SKU, firmware range, or deployment context (a carrier-only
// build, a version pinned to exactly x.y.z) belongs here instead. An empty
// field on a PlatformTarget means that dimension is unconstrained.
type PlatformTarget struct {
	Vendor            string `json:"vendor,omitempty"`
	Model             string `json:"model,omitempty"`
	VersionRange      string `json:"versionRange,omitempty"`
	DeploymentContext string `json:"deploymentContext,omitempty"`
}

// ExecutionContext describes what environment a Collection method needs
// beyond its transport and capability requirements.
type ExecutionContext struct {
	// RequiresElevation reports whether this method needs elevated
	// (root/administrator) privileges on the target device.
	RequiresElevation bool `json:"requiresElevation,omitempty"`

	// Site is where the method's code runs: on or against the device, in
	// the host process (the CLI, or a Runner), or both. Empty reads as SiteTarget, which is what every
	// method was before the field existed; every built-in method states it
	// (internal/archtest).
	Site Site `json:"site,omitempty"`

	// Device says whether the method acts on a device at all. It decides
	// whether a task inherits its runbook's hosts: (see Descriptor.NeedsDevice).
	// Empty reads as DeviceRequired; every built-in method states it.
	Device DeviceUse `json:"device,omitempty"`
}

// Reversibility is a method's static answer to one question: can this
// method ever produce an instruction that undoes what it did?
//
// IT IS DELIBERATELY NOT A DESCRIPTION OF THE INVERSE, and an earlier
// version of this type was, which is the mistake worth recording. That
// version named an inverse FQCN and the prior-state keys a rollback would
// have to feed it. It could not work, because the true inverse is almost
// never a property of the METHOD. It is a property of the RUN.
//
// Three examples, each breaking it a different way. Starting a service
// that was already running must undo to nothing at all, not to a stop,
// and a static declaration naming "stop" would tell a rollback to break
// something the run never touched. Removing a file is reversible only if
// the content happened to be captured, which the method knows and the
// manifest cannot. And an HTTP request is read-only or destructive
// depending on a parameter, so one declaration covering every invocation
// has to describe the worst case and is useless for the common one.
//
// So the split is: this type says WHETHER, once, at registration. The run
// says WHAT, every time, by emitting a concrete already-parameterized
// instruction through sdk.RecordInverse. A rollback engine then reads
// something it can execute rather than a template it has to reconstruct.
//
// What this type DOES declare about the inverse is an allowlist, not the
// inverse (Inverses below): which methods a run's undo may call, and which
// of their parameters are identifiers the run journal may keep the values
// of. The run still decides whether there is an undo and what it says; the
// allowlist decides what of it may be written down, and so what a rollback
// can replay without the runbook's author restating it (Phase 40).
type Reversibility struct {
	// Reversible reports whether this method can ever emit an inverse.
	//
	// False is a real and common answer: a method whose effect this
	// platform cannot observe or reconstruct should say so plainly rather
	// than declare an inverse that would do something merely similar.
	// True does not promise that every invocation emits one; a run that
	// changed nothing correctly emits nothing to undo.
	Reversible bool `json:"reversible"`

	// Notes explains the limits in plain words. Required when Reversible
	// is false, because "this cannot be undone" is the answer an operator
	// most needs a reason for, and it is the easiest answer to reach for
	// when the real one is "I did not want to work out the captures."
	// Worth writing when Reversible is true as well, to say what the
	// inverse does NOT restore.
	Notes string `json:"notes,omitempty"`

	// Inverses lists every method this one's undo may call, each with the
	// parameters whose values the run journal may keep (sdk.InverseSpec).
	// A reversible method that declares none is still reversible, but its
	// undo is journaled by key name only and a rollback cannot replay it
	// without an authored rollback step. An undo naming a method not listed
	// here is journaled the same way, whatever it says.
	//
	// It is honored only for a method compiled into The Pleiades. An
	// external Collection program's declaration is carried but not trusted
	// (Descriptor.Provider), because it would let a third party decide what
	// the journal keeps, and which built-in method a rollback calls.
	Inverses []sdk.InverseSpec `json:"inverses,omitempty"`

	// ReadOnly declares that the method never changes a device: it reads,
	// probes or waits. It must not also be Reversible or list Inverses,
	// since there is nothing to undo. It lets a rollback say a failed
	// read-only task left nothing behind, and a runbook marked reversible
	// pass validation with read-only tasks in it; a run that reports a
	// change or an undo from such a method fails, so the claim is held
	// rather than trusted. Like Inverses, it is not honored for an external
	// Collection program's method.
	ReadOnly bool `json:"readOnly,omitempty"`
}

// Manifest is the full declared contract for one namespaced Collection
// method. Its JSON tags are the stable serialized form: Part X's Phase 42
// later embeds this exact document as an OCI artifact's config layer, so
// this struct's JSON encoding is the contract, not a Go-only convenience
// that has to be re-described elsewhere.
//
// The moment a runbook task calls the method this Manifest describes,
// RequiredCapabilities and PlatformTargets become that task's plan-time
// constraint automatically: a runbook author never hand-writes a
// requires: block for the common case. A runbook or task-level
// requirement may narrow that constraint further, via intersection, but
// can never loosen it.
type Manifest struct {
	// SupportedTransports names the transports this method reaches its
	// device over (for example "ssh" or "winrm"), from the vocabulary in
	// pkg/capability (capability.Transports). A device must reach at
	// least one of them, which pleiades validate checks at plan time and
	// the engine checks again before the method runs (CheckTransports);
	// Register refuses a name outside the vocabulary. Leave it empty for a
	// method that reaches an API rather than its device. It is a plain
	// string set rather than a named type because a manifest travels as
	// JSON to and from external programs, and no phase has claimed typing
	// it.
	SupportedTransports []string `json:"supportedTransports,omitempty"`

	// RequiredCapabilities is what a device must structurally implement
	// for this method to apply. It reuses pkg/capability's typed Name so
	// an unknown capability is a type someone constructed incorrectly,
	// not a bare string a compiler can't check.
	RequiredCapabilities []capability.Name `json:"requiredCapabilities,omitempty"`

	// Shapes are the other shapes a call can take, each selected by a
	// parameter the call gives and needing its own transports and
	// capabilities in place of the two fields above (net.trace from a
	// container, through its host's engine). Empty for nearly every
	// method. A call is held to its shape through For; see shapes.go.
	Shapes []CallShape `json:"shapes,omitempty"`

	// Alternatives are the kinds of device the method serves, when it
	// serves more than one, each with the capabilities and transports a
	// device of that kind needs (wait.routes: an FRR router or a Cisco IOS
	// one). A device is admitted when it fits one of them whole, beside the
	// two fields above, which then hold only what every kind needs (the
	// transports being their union). Empty for nearly every method, and
	// never declared beside Shapes. Read it through Admits and
	// ChooseAlternative; see alternatives.go.
	Alternatives []Alternative `json:"alternatives,omitempty"`

	// AlternativeParam names the parameter whose value names the
	// alternative a call uses, for a method a device may fit more than one
	// alternative of (net.yang.schema's via, between NETCONF and RESTCONF).
	// A call naming one is held to that alternative alone, through For:
	// at plan time (validate) and at a Controller's admission when the task
	// writes it literally (internal/dispatch's methodsAdmit, from
	// runbook.Runbook.Calls), and when it runs, with the value as rendered. A
	// call leaving it out, or giving auto, is held to the first alternative
	// the device fits, as ever. The parameter is a documented string with Choices of auto and
	// every alternative's name, and auto its Default
	// (ValidateAlternatives). Empty for every other method.
	AlternativeParam string `json:"alternativeParam,omitempty"`

	ExecutionContext ExecutionContext `json:"executionContext,omitempty"`
	PlatformTargets  []PlatformTarget `json:"platformTargets,omitempty"`

	// EngineVersion is a minimum core engine version constraint. It is a
	// bare, unparsed string: the five fields above answer what this
	// method needs from a device, and this one answers whether it can
	// run against a given build, a question that does not arise while
	// every Collection is compiled into the binary that runs it. No
	// semver library is added this phase, since nothing enforces this
	// field yet; adding it now, before Part X lets a Collection arrive
	// from somewhere else, is free.
	EngineVersion string `json:"engineVersion,omitempty"`

	// Size is how much an external Collection's program may use while it
	// runs this method (see Size). Empty means SizeSmall. A built-in method
	// leaves it empty.
	Size Size `json:"size,omitempty"`

	Status Status `json:"status"`

	// Reversibility says whether this method can ever produce an
	// instruction that undoes it. Every implemented method answers,
	// including the read-only ones, which answer false because they
	// changed nothing there is anything to undo. The instruction itself is
	// emitted at run time; see the Reversibility type for why it cannot
	// live here.
	Reversibility Reversibility `json:"reversibility"`

	// SupportsCheck reports whether this method can run in check mode:
	// read the device, compare it against what the task asked for, and
	// report whether a real run would change anything, without changing
	// it. Descriptor.Check is the function behind the answer, and
	// Register refuses a descriptor where the two disagree.
	//
	// It carries no omitempty, so every serialized manifest states it,
	// false included. "This method cannot be checked" is the answer an
	// operator planning a dry run needs to see, and an absent field would
	// read as nobody having asked.
	SupportsCheck bool `json:"supportsCheck"`

	// NoCheckReason says why a method without check support cannot say
	// what it would change without changing it, in words an operator
	// planning a dry run can act on: what a check would have to know, and
	// why only running the change tells. It is empty for a method that
	// supports check, and Register refuses one that carries both, since a
	// reason not to check contradicts a check.
	//
	// It is what a check run's "could not check" line, validation's
	// refusal of check_mode, and the method's reference page all say in
	// place of a bare "does not declare check support". Every built-in
	// implemented method without check support carries one; a test holds
	// the catalog to that. It is optional for an external Collection's
	// method, which gets the bare answer without it.
	NoCheckReason string `json:"noCheckReason,omitempty"`

	// NoExistsReason says why a read-only method answers no exists return
	// (Phase 131, R4, absence as data): a lookup of one named thing that may
	// not be there declares exists, which is false for a thing that is not,
	// and every other read-only method says here what it answers instead
	// (a list, the device itself, a gate's failure, a wait's timeout, a
	// probe's result). It is empty for a method that declares exists, and
	// Register refuses one that carries both, or that carries one and is not
	// read-only (ValidateNoExistsReason). Every built-in implemented
	// read-only method declares exists or carries one; a test holds the
	// catalog to that. It is optional for an external Collection's method.
	NoExistsReason string `json:"noExistsReason,omitempty"`

	// PredictsPaths reports that this method's check records, through
	// sdk.RecordPredicted, every path its real run would remove, on every
	// check it is handed predictions for (an empty record when it removes
	// nothing), and that it makes nothing, so a later task in the same check
	// can read what it predicted removed (Phase 46a). A method that makes a
	// path must not declare it: a prediction that a path is gone is what
	// making one can make false. Any task by a method without it drops every
	// device's predictions for the rest of the run, whatever it reported. The
	// engine honors it only on a built-in method: an external program's
	// records would change what a built-in method's check answers. Only a
	// method that supports check may declare it.
	PredictsPaths bool `json:"predictsPaths,omitempty"`

	// NoBecomeReason says why a task calling this method cannot run as
	// another account (become), when it uses SSH but must not: its question
	// is about the login itself, so a sudo in front of it would answer a
	// different one. Empty means become applies whenever the method's
	// transports include SSH. validate's BecomeRule refuses become on a
	// method that carries one, with this text.
	NoBecomeReason string `json:"noBecomeReason,omitempty"`

	// EndsLoginSession reports that a real run of this method can change
	// what a login to the device carries (the account's groups, its shell,
	// the account itself), so a connection logged in before it no longer
	// means what a fresh login would. After such a method runs, the engine
	// closes any connection it kept open to that device, and the device's
	// next task logs in again. It matters only when connections persist
	// between tasks; without that every task logs in afresh anyway.
	EndsLoginSession bool `json:"endsLoginSession,omitempty"`

	// SeedsLogin names the parameter, if any, whose value names an
	// inventory device this method creates a machine for, seeding the
	// machine with that device's stored login. The engine resolves the
	// device's credential and hands the method only what a machine needs
	// to admit it (wire.SecretSeedUsername, SecretSeedAuthorizedKey and
	// SecretSeedPasswordHash): the username, the key's public half and a
	// freshly salted hash of the password, never the key or the password.
	// A tier that cannot resolve it refuses the method rather than
	// running it with no login to seed, and Register refuses it on an
	// external Collection's method.
	SeedsLogin string `json:"seedsLogin,omitempty"`

	// SeedsLoginPassword says the method can seed a machine that is
	// reached over WinRM, such as a Windows VM, which admits a password
	// rather than a key. For a device reached that way the engine hands
	// the method the password itself (wire.SecretSeedPassword) in place
	// of a key and a hash; a method without it is refused such a device.
	// It needs SeedsLogin.
	SeedsLoginPassword bool `json:"seedsLoginPassword,omitempty"`

	// SeedsLoginIOSSecret says the method can seed a Cisco IOS device,
	// which admits a password at its login prompt and keeps only a hash of
	// it. For a device with the CiscoIOS capability the engine hands the
	// method IOS type 9 hashes of the password and, when the credential has
	// one, the enable password (wire.SecretSeedIOSSecret and
	// SecretSeedIOSEnableSecret), never the passwords; a method without it
	// is refused such a device. It needs SeedsLogin.
	SeedsLoginIOSSecret bool `json:"seedsLoginIOSSecret,omitempty"`

	// UsesSNMPCredential says the method reads the SNMP family of its
	// device's credential (a community, or an SNMPv3 user with its
	// passphrases). A Controller keeps a device's own SNMP family off every
	// dispatch whose job names no such method (internal/dispatch), since a
	// dispatch sits on the message stream for its retention window and reaches
	// every task's child process and every external program a task calls; the
	// Crawl tier hands every method its device's whole credential. A
	// Controller reads it from the module catalog it embeds, so on the Walk
	// tier it is honored for a built-in method; an external Collection's
	// method is known only to the Runner that loads it, and a dispatch naming
	// only such methods carries no device SNMP family.
	UsesSNMPCredential bool `json:"usesSnmpCredential,omitempty"`

	// Facts declares every fact this method may emit through EmitFact,
	// each stable or volatile with its value type (Phase 41b). The engine
	// stores nothing for a key the method did not declare. Register refuses
	// a declaration that is malformed, or that disagrees with another
	// method's declaration of the same key.
	Facts []FactSpec `json:"facts,omitempty"`

	// Doc is this method's human-facing reference documentation. See
	// the Doc type's own comment for what a declared method carries
	// versus an implemented one.
	Doc Doc `json:"doc,omitempty"`
}
