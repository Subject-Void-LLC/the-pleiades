// Package externalscaffold: Generate, which renders a Config into a program's
// files.
package externalscaffold

import (
	"bytes"
	"fmt"
	"go/format"
	"strconv"
	"text/template"

	"github.com/Subject-Void-LLC/the-pleiades/internal/buildinfo"
)

// GeneratedFile is one file Generate produces: a path relative to the
// program directory, and its contents. Go files are gofmt-clean.
type GeneratedFile struct {
	Path    string
	Content []byte
}

// templateData is the fully resolved, string-only data every template
// renders from, computed once from a validated Config so no template
// derives a name of its own.
type templateData struct {
	// Name is the method's fully-qualified name, for example
	// "acme.motd.read".
	Name string

	// FunctionName is the exported method body's name, for example
	// "Read".
	FunctionName string

	// Prefix is the lowered FunctionName every unexported identifier in
	// the method file starts with, for example "read".
	Prefix string

	// FileBase is the method file's base name, for example "read".
	FileBase string

	// BinaryName is the name the README builds the program under, for
	// example "acme-motd-read".
	BinaryName string

	// GoVersion is the go.mod's go line: the Go version The Pleiades itself
	// requires (goDirective).
	GoVersion string

	// Toolchain is the Go release the program is built with: the go.mod's
	// toolchain line, and the GOTOOLCHAIN the README's build line sets
	// (goToolchain).
	Toolchain string

	// CryptoHold is the golang.org/x/crypto version the go.mod holds the
	// program to (cryptoHold).
	CryptoHold string

	// EngineConstraint is the method's engine version constraint:
	// ">=" and the generating build's release, or empty on a development
	// build, in which case the manifest states none (Config.Engine).
	EngineConstraint string

	// Capability, ProbeName and CapabilityFile are set when the program
	// defines a capability (Config.Capability): its name, its probe's
	// method name, and the base name of the file defining both.
	Capability     string
	ProbeName      string
	CapabilityFile string

	// ScriptFile and Interpreter are set when the program wraps a script
	// (Config.Script): the embedded script's file name, and the absolute
	// path of the program that runs it.
	ScriptFile  string
	Interpreter string
}

// funcMap is shared by every template. quote is how a name reaches Go
// source: as a real Go string literal, never spliced raw between
// quotation marks. code wraps text in a Markdown inline code span for the
// README, whose template is a Go raw string and so cannot hold a backtick
// itself.
var funcMap = template.FuncMap{
	"quote": strconv.Quote,
	"code":  func(s string) string { return "`" + s + "`" },
}

var (
	mainTemplate       = template.Must(template.New("main").Funcs(funcMap).Parse(mainTemplateSource))
	methodTemplate     = template.Must(template.New("method").Funcs(funcMap).Parse(methodTemplateSource))
	scriptTemplate     = template.Must(template.New("script").Funcs(funcMap).Parse(scriptMethodTemplateSource))
	testTemplate       = template.Must(template.New("method_test").Funcs(funcMap).Parse(methodTestTemplateSource))
	readmeTemplate     = template.Must(template.New("readme").Funcs(funcMap).Parse(readmeTemplateSource))
	capabilityTemplate = template.Must(template.New("capability").Funcs(funcMap).Parse(capabilityTemplateSource))
	goModTemplate      = template.Must(template.New("go.mod").Parse(goModTemplateSource))
)

// goDirective is the go line a generated go.mod carries: the one in
// The Pleiades's own go.mod, which is the oldest Go that can build a program
// importing it. TestGoDirectiveMatchesTheModule keeps the two equal.
const goDirective = "1.27.0"

// goToolchain is the Go release a generated program is built with: the
// toolchain line in The Pleiades's own go.mod, which is the release its own
// binaries and tests are built with. The Go release is part of a program's
// bytes (the binary records it and its standard library is compiled in), so
// the same source gives the same digest on two machines only when both
// build with the same one. The README's build line sets it as GOTOOLCHAIN,
// because a go.mod toolchain line alone is a minimum: a newer local Go
// builds with itself. TestGoMod_TheToolchainIsThisModules keeps the two
// equal.
const goToolchain = "go1.27.5"

// cryptoHold is the golang.org/x/crypto version The Pleiades's own go.mod
// holds with a replace, the last with DSA keys. Go ignores a replace in a
// module it imports, so a program without one of its own would be built on a
// newer x/crypto and could not reach a device that has only a DSA key
// (FAILURE_PATTERNS 1383, 1384). TestGoMod_TheCryptoHoldIsThisModules keeps
// the two equal.
const cryptoHold = "v0.58.0"

// goModTemplateSource is the program's go.mod: a module line, a go line, a
// toolchain line and the x/crypto hold, and nothing else. There is no
// require, because the right version of The Pleiades is one only the go
// command can work out (go mod tidy resolves it through the module proxy and
// records its checksum), and no replace to a local path, because one is not
// checked against anything and means something different on every machine;
// the hold names a published version, whose checksum go.sum records. The
// README shows both steps, for the author to take on purpose.
const goModTemplateSource = `module {{.BinaryName}}

go {{.GoVersion}}

toolchain {{.Toolchain}}

// Held as The Pleiades's own go.mod holds it: the last version with the DSA
// keys an old device may have. Go does not take a replace from a module it
// imports, so this one is here.
replace golang.org/x/crypto => golang.org/x/crypto {{.CryptoHold}}
`

// output is one file Generate renders: its path, its template, and
// whether it is Go source to format. A file with no template is raw, written
// exactly as given (the embedded script).
type output struct {
	path     string
	tmpl     *template.Template
	goSource bool
	raw      []byte
}

// Generate renders cfg into a complete external Collection program: its
// entry point, its one method, that method's test, a README, the
// capability's file when cfg.Capability is set, the script itself when
// cfg.Script is, and a go.mod unless cfg.NoGoMod. It performs no filesystem
// I/O and returns paths relative to the program directory, in the order a
// reader would open them.
func Generate(cfg Config) ([]GeneratedFile, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	data := templateData{
		Name:         cfg.Name,
		FunctionName: cfg.FunctionName(),
		Prefix:       cfg.identPrefix(),
		FileBase:     cfg.FileBase(),
		BinaryName:   cfg.DefaultDir(),
		GoVersion:    goDirective,
		Toolchain:    goToolchain,
		CryptoHold:   cryptoHold,
	}
	if release, ok := buildinfo.Release(cfg.Engine); ok {
		data.EngineConstraint = ">=" + release
	}
	if cfg.Capability != "" {
		data.Capability, data.ProbeName, data.CapabilityFile = cfg.Capability, cfg.ProbeName(), "capability"
	}
	method := methodTemplate
	if cfg.Script != nil {
		data.ScriptFile, data.Interpreter = cfg.ScriptFile(), cfg.Interpreter
		method = scriptTemplate
	}

	// Each entry pairs a template with the path it renders to and
	// whether go/format applies. README.md and go.mod are the files that
	// are not Go source, so they are the ones not run through the
	// formatter.
	outputs := []output{
		{path: "main.go", tmpl: mainTemplate, goSource: true},
		{path: data.FileBase + ".go", tmpl: method, goSource: true},
		{path: data.FileBase + "_test.go", tmpl: testTemplate, goSource: true},
		{path: "README.md", tmpl: readmeTemplate},
	}
	if cfg.Capability != "" {
		outputs = append(outputs, output{path: data.CapabilityFile + ".go", tmpl: capabilityTemplate, goSource: true})
	}
	if cfg.Script != nil {
		outputs = append(outputs, output{path: data.ScriptFile, raw: cfg.Script})
	}
	if !cfg.NoGoMod {
		outputs = append(outputs, output{path: "go.mod", tmpl: goModTemplate})
	}

	files := make([]GeneratedFile, 0, len(outputs))
	for _, out := range outputs {
		if out.tmpl == nil {
			files = append(files, GeneratedFile{Path: out.path, Content: append([]byte(nil), out.raw...)})
			continue
		}
		content, err := render(out.tmpl, data, out.goSource)
		if err != nil {
			return nil, fmt.Errorf("externalscaffold: rendering %s: %w", out.path, err)
		}
		files = append(files, GeneratedFile{Path: out.path, Content: content})
	}
	return files, nil
}

// render executes tmpl against data and, for Go source, formats the result
// with go/format rather than a gofmt subprocess, so generated Go is
// deterministically gofmt-clean. A formatting failure carries the
// unformatted text, since that is the only place the broken line shows.
func render(tmpl *template.Template, data templateData, goSource bool) ([]byte, error) {
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("executing template: %w", err)
	}
	if !goSource {
		return buf.Bytes(), nil
	}
	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("formatting generated source: %w\n---\n%s", err, buf.String())
	}
	return formatted, nil
}
