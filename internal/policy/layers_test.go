package policy_test

import (
	"go/ast"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// layer is a group of packages that may import the same things. The table below
// is the only place that says what may import what (docs/decisions/0005).
type layer string

const (
	foundation   layer = "Foundation"
	documents    layer = "Documents"
	engines      layer = "Engines and state"
	useCases     layer = "Use cases"
	presentation layer = "Presentation"
	commands     layer = "Commands"
	testSupport  layer = "Test support"
)

// architecture says which layer a package is in and what each layer may import.
// Packages are named from the module's root. An entry covers the packages below
// it, unless one of those has an entry of its own: then each of them needs one, so
// that a new command cannot pass as a part of internal/cli.
type architecture struct {
	layers map[string]layer
	// below are the other layers that a layer may import.
	below map[layer][]layer
	// siblings are the only imports between two entries of one layer.
	siblings map[string][]string
}

var musher = architecture{
	layers: map[string]layer{
		"internal/backoff":       foundation,
		"internal/buildinfo":     foundation,
		"internal/computer":      foundation,
		"internal/env":           foundation,
		"internal/errors":        foundation,
		"internal/healthreport":  foundation,
		"internal/observability": foundation,
		"internal/paths":         foundation,
		"internal/rundir":        foundation,
		"internal/safeio":        foundation,
		"internal/service":       foundation,
		"internal/terminal":      foundation,
		"internal/transport":     foundation,
		"internal/validate":      foundation,
		"internal/wording":       foundation,

		"internal/deployspec":  documents,
		"internal/document":    documents,
		"internal/markdown":    documents,
		"internal/project":     documents,
		"internal/valueschema": documents,

		"internal/auth":    engines,
		"internal/build":   engines,
		"internal/client":  engines,
		"internal/config":  engines,
		"internal/oauth":   engines,
		"internal/session": engines,
		"internal/update":  engines,

		"internal/agenthealth":  useCases,
		"internal/briefing":     useCases,
		"internal/chatbridge":   useCases,
		"internal/deskwork":     useCases,
		"internal/harness":      useCases,
		"internal/harnesssetup": useCases,
		"internal/mcpserver":    useCases,
		"internal/platform":     useCases,
		"internal/runner":       useCases,
		"internal/workflow":     useCases,
		"internal/worksync":     useCases,

		"internal/doctor": presentation,
		"internal/output": presentation,
		"internal/prompt": presentation,
		"internal/tui":    presentation,

		"cmd/musher":                 commands,
		"internal/cli":               commands,
		"internal/cli/agent":         commands,
		"internal/cli/agentaccess":   commands,
		"internal/cli/agentoverview": commands,
		"internal/cli/auth":          commands,
		"internal/cli/catalog":       commands,
		"internal/cli/clitest":       commands,
		"internal/cli/config":        commands,
		"internal/cli/configure":     commands,
		"internal/cli/deployment":    commands,
		"internal/cli/desk":          commands,
		"internal/cli/desksetup":     commands,
		"internal/cli/home":          commands,
		"internal/cli/hosted":        commands,
		"internal/cli/hostedagent":   commands,
		"internal/cli/kit":           commands,
		"internal/cli/machine":       commands,
		"internal/cli/mcp":           commands,
		"internal/cli/meta":          commands,
		"internal/cli/project":       commands,
		"internal/cli/runner":        commands,
		"internal/cli/signin":        commands,
		"internal/cli/source":        commands,
		"internal/cli/version":       commands,

		"internal/policy":   testSupport,
		"internal/testutil": testSupport,
	},
	below: map[layer][]layer{
		documents:    {foundation},
		engines:      {foundation},
		useCases:     {documents, engines, foundation},
		presentation: {engines, foundation},
		commands:     {presentation, useCases, documents, engines, foundation},
		testSupport:  {presentation, engines, foundation},
	},
	siblings: map[string][]string{
		"internal/computer":      {"internal/safeio"},
		"internal/errors":        {"internal/buildinfo", "internal/env"},
		"internal/healthreport":  {"internal/errors"},
		"internal/observability": {"internal/errors", "internal/paths"},
		"internal/paths":         {"internal/env", "internal/errors"},
		"internal/rundir":        {"internal/errors", "internal/safeio"},
		"internal/safeio":        {"internal/errors"},
		"internal/terminal":      {"internal/env"},
		"internal/transport":     {"internal/buildinfo", "internal/errors"},
		"internal/validate":      {"internal/errors"},

		"internal/project":     {"internal/document", "internal/markdown", "internal/valueschema"},
		"internal/valueschema": {"internal/document"},

		"internal/auth":    {"internal/oauth"},
		"internal/session": {"internal/auth", "internal/client", "internal/config", "internal/oauth"},

		"internal/harness":      {"internal/briefing"},
		"internal/harnesssetup": {"internal/harness"},
		"internal/mcpserver":    {"internal/deskwork"},
		"internal/workflow":     {"internal/platform"},
		"internal/worksync":     {"internal/deskwork", "internal/platform"},

		"internal/prompt": {"internal/output"},

		"cmd/musher": {
			"internal/cli",
			"internal/cli/agent",
			"internal/cli/agentaccess",
			"internal/cli/agentoverview",
			"internal/cli/auth",
			"internal/cli/catalog",
			"internal/cli/config",
			"internal/cli/configure",
			"internal/cli/deployment",
			"internal/cli/desk",
			"internal/cli/desksetup",
			"internal/cli/home",
			"internal/cli/hosted",
			"internal/cli/hostedagent",
			"internal/cli/kit",
			"internal/cli/machine",
			"internal/cli/mcp",
			"internal/cli/project",
			"internal/cli/runner",
			"internal/cli/version",
		},
		"internal/cli":               {"internal/cli/meta"},
		"internal/cli/agent":         {"internal/cli/kit", "internal/cli/meta", "internal/cli/signin", "internal/cli/source"},
		"internal/cli/agentaccess":   {"internal/cli/kit", "internal/cli/meta"},
		"internal/cli/agentoverview": {"internal/cli/kit"},
		"internal/cli/auth":          {"internal/cli/kit", "internal/cli/meta", "internal/cli/signin"},
		"internal/cli/catalog":       {"internal/cli/kit", "internal/cli/source"},
		"internal/cli/config":        {"internal/cli/kit", "internal/cli/meta"},
		"internal/cli/configure":     {"internal/cli/kit"},
		"internal/cli/deployment":    {"internal/cli/kit", "internal/cli/meta", "internal/cli/source"},
		"internal/cli/desk":          {"internal/cli/kit", "internal/cli/meta"},
		"internal/cli/desksetup":     {"internal/cli/kit"},
		"internal/cli/home":          {"internal/cli/meta", "internal/cli/signin", "internal/cli/source"},
		"internal/cli/hosted":        {"internal/cli/kit"},
		"internal/cli/hostedagent":   {"internal/cli/meta"},
		"internal/cli/kit":           {"internal/cli/meta", "internal/cli/source"},
		"internal/cli/machine":       {"internal/cli/kit", "internal/cli/meta"},
		"internal/cli/mcp":           {"internal/cli/kit", "internal/cli/meta"},
		"internal/cli/project":       {"internal/cli/kit", "internal/cli/meta", "internal/cli/source"},
		"internal/cli/runner":        {"internal/cli/meta"},
		"internal/cli/version":       {"internal/cli/kit"},
	},
}

// entryOf is the entry of the table that covers a package, or "" when none does.
func (a *architecture) entryOf(pkg string) string {
	for at := pkg; at != "." && at != "/"; at = filepath.ToSlash(filepath.Dir(at)) {
		if _, ok := a.layers[at]; ok {
			if at != pkg && a.hasEntriesBelow(at) {
				return ""
			}

			return at
		}
	}

	return ""
}

func (a *architecture) hasEntriesBelow(entry string) bool {
	for other := range a.layers {
		if strings.HasPrefix(other, entry+"/") {
			return true
		}
	}

	return false
}

// violations compares the imports of the module's packages with the table. A
// table that allows what nothing uses is wrong too: it would let the next one in.
func (a *architecture) violations(imports map[string][]string) []string {
	var found []string

	usedEntries := map[string]bool{}
	usedLayers := map[[2]layer]bool{}
	usedSiblings := map[[2]string]bool{}

	for _, pkg := range slices.Sorted(maps.Keys(imports)) {
		from := a.entryOf(pkg)
		if from == "" {
			found = append(found, pkg+" is in no layer: add it to the table in internal/policy/layers_test.go")

			continue
		}

		usedEntries[from] = true

		for _, imported := range imports[pkg] {
			onto := a.entryOf(imported)
			if onto == "" || onto == from {
				continue
			}

			fromLayer, ontoLayer := a.layers[from], a.layers[onto]

			switch {
			case fromLayer != ontoLayer && slices.Contains(a.below[fromLayer], ontoLayer):
				usedLayers[[2]layer{fromLayer, ontoLayer}] = true
			case fromLayer == ontoLayer && slices.Contains(a.siblings[from], onto):
				usedSiblings[[2]string{from, onto}] = true
			case fromLayer == ontoLayer:
				found = append(found, pkg+" imports "+imported+": both are in "+string(fromLayer)+", and the table does not allow it")
			default:
				found = append(found, pkg+" ("+string(fromLayer)+") imports "+imported+" ("+string(ontoLayer)+")")
			}
		}
	}

	for _, entry := range slices.Sorted(maps.Keys(a.layers)) {
		if !usedEntries[entry] {
			found = append(found, entry+" is in the table and has no package")
		}
	}

	for _, from := range slices.Sorted(maps.Keys(a.below)) {
		for _, onto := range a.below[from] {
			if !usedLayers[[2]layer{from, onto}] {
				found = append(found, "nothing in "+string(from)+" imports "+string(onto)+": take it out of the table")
			}
		}
	}

	for _, from := range slices.Sorted(maps.Keys(a.siblings)) {
		for _, onto := range a.siblings[from] {
			if !usedSiblings[[2]string{from, onto}] {
				found = append(found, from+" does not import "+onto+": take it out of the table")
			}
		}
	}

	return found
}

// moduleImports is what each production package imports of this module, both
// named from the module's root.
func moduleImports(t *testing.T) map[string][]string {
	t.Helper()

	imports := map[string][]string{}

	for _, pkg := range loadAllPackages(t) {
		name := strings.TrimPrefix(pkg.ImportPath, moduleRoot+"/")
		imports[name] = []string{}

		for _, imp := range pkg.Imports {
			if ours, ok := strings.CutPrefix(imp, moduleRoot+"/"); ok {
				imports[name] = append(imports[name], ours)
			}
		}

		slices.Sort(imports[name])
	}

	// It holds only tests, so no production import leads to it.
	imports["internal/policy"] = []string{}

	return imports
}

func TestLayers(t *testing.T) {
	t.Parallel()

	for _, violation := range musher.violations(moduleImports(t)) {
		t.Error(violation)
	}
}

// TestLayersRefuse proves that the check of the layers can fail.
func TestLayersRefuse(t *testing.T) {
	t.Parallel()

	small := architecture{
		layers: map[string]layer{
			"internal/errors": foundation,
			"internal/client": engines,
			"internal/auth":   engines,
			"internal/oauth":  engines,
		},
		below:    map[layer][]layer{engines: {foundation}},
		siblings: map[string][]string{"internal/auth": {"internal/oauth"}},
	}

	sound := func() map[string][]string {
		return map[string][]string{
			"internal/errors":        {},
			"internal/client":        {"internal/client/stream", "internal/errors"},
			"internal/client/stream": {},
			"internal/auth":          {"internal/oauth"},
			"internal/oauth":         {},
		}
	}

	for name, test := range map[string]struct {
		change func(imports map[string][]string)
		want   string
	}{
		"nothing wrong":     {func(map[string][]string) {}, ""},
		"an import upwards": {func(imports map[string][]string) { imports["internal/errors"] = []string{"internal/client"} }, "internal/errors (Foundation) imports internal/client (Engines and state)"},
		"from a package below an entry": {
			func(imports map[string][]string) { imports["internal/client/stream"] = []string{"internal/auth"} },
			"internal/client/stream imports internal/auth: both are in Engines and state",
		},
		"a sibling the wrong way": {func(imports map[string][]string) { imports["internal/oauth"] = []string{"internal/auth"} }, "internal/oauth imports internal/auth: both are in"},
		"a new package":           {func(imports map[string][]string) { imports["internal/new"] = nil }, "internal/new is in no layer"},
		"a package that is gone":  {func(imports map[string][]string) { delete(imports, "internal/errors") }, "internal/errors is in the table and has no package"},
		"a layer nobody imports":  {func(imports map[string][]string) { imports["internal/client"] = nil }, "nothing in Engines and state imports Foundation"},
		"a sibling nobody imports": {
			func(imports map[string][]string) { imports["internal/auth"] = nil }, "internal/auth does not import internal/oauth",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			imports := sound()
			test.change(imports)

			got := strings.Join(small.violations(imports), "\n")
			if (test.want == "") != (got == "") || !strings.Contains(got, test.want) {
				t.Errorf("violations = %q, want %q", got, test.want)
			}
		})
	}
}

// sharedByCommands are the packages under internal/cli that a command may import.
var sharedByCommands = []string{"internal/cli/kit", "internal/cli/meta", "internal/cli/signin", "internal/cli/source"}

// TestNounsAreApart keeps one noun from importing another: what two of them need
// goes to a package they share (docs/decisions/0005).
func TestNounsAreApart(t *testing.T) {
	t.Parallel()

	for _, problem := range nounsTogether(musher.siblings) {
		t.Error(problem)
	}

	allowed := map[string][]string{
		"cmd/musher":            {"internal/cli/catalog"},
		"internal/cli":          {"internal/cli/catalog", "internal/cli/meta"},
		"internal/cli/catalog":  {"internal/cli/kit", "internal/cli/config"},
		"internal/cli/kit":      {"internal/cli/meta"},
		"internal/cli/machine":  {"cmd/musher"},
		"internal/cli/runner":   {"internal/cli/meta"},
		"internal/cli/source":   {},
		"internal/cli/unlisted": nil,
	}

	want := []string{
		"internal/cli may not import internal/cli/catalog: put what both need in a package they share",
		"internal/cli/catalog may not import internal/cli/config: put what both need in a package they share",
		"internal/cli/machine may not import cmd/musher: put what both need in a package they share",
	}
	if got := nounsTogether(allowed); !slices.Equal(got, want) {
		t.Errorf("nounsTogether = %q, want %q", got, want)
	}

	// The table refuses what it does not name, and so a new noun starts apart.
	pair := architecture{layers: map[string]layer{"internal/cli": commands, "internal/cli/a": commands, "internal/cli/b": commands}}
	if got := pair.entryOf("internal/cli/unlisted"); got != "" {
		t.Errorf("internal/cli/unlisted is covered by %s, want an entry of its own", got)
	}

	imports := map[string][]string{"internal/cli": {}, "internal/cli/a": {"internal/cli/b"}, "internal/cli/b": {}}
	if got := pair.violations(imports); len(got) != 1 || !strings.Contains(got[0], "internal/cli/a imports internal/cli/b: both are in Commands") {
		t.Errorf("violations = %q, want the import of the other noun", got)
	}
}

// nounsTogether are the imports that the table allows a package of commands and
// that lead to another noun. Only the program itself has them all, and gives them to
// the root command in internal/cli.
func nounsTogether(siblings map[string][]string) []string {
	var found []string

	for _, from := range slices.Sorted(maps.Keys(siblings)) {
		if from != "internal/cli" && !strings.HasPrefix(from, "internal/cli/") {
			continue
		}

		for _, onto := range siblings[from] {
			if !slices.Contains(sharedByCommands, onto) {
				found = append(found, from+" may not import "+onto+": put what both need in a package they share")
			}
		}
	}

	return found
}

// layerNode is a layer's box in the diagram of architecture.md.
var layerNode = regexp.MustCompile(`(?m)^\s*\w+\["<b>([^<]+)</b><br/>(.+)"\]$`)

// TestLayersAreAsDocumented holds the diagram people read to the table.
func TestLayersAreAsDocumented(t *testing.T) {
	t.Parallel()

	page, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "engineering", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}

	drawn := map[string]layer{}

	for _, box := range layerNode.FindAllStringSubmatch(string(page), -1) {
		for name := range strings.SplitSeq(strings.ReplaceAll(box[2], "<br/>", " "), ",") {
			name = strings.TrimSpace(name)
			if !strings.Contains(name, "/") {
				name = "internal/" + name
			}

			drawn[name] = layer(box[1])
		}
	}

	for name, want := range musher.layers {
		if want != testSupport && drawn[name] != want {
			t.Errorf("architecture.md draws %s in %q, and it is in %s", name, drawn[name], want)
		}
	}

	for name := range drawn {
		if _, ok := musher.layers[name]; !ok {
			t.Errorf("architecture.md draws %s, which is in no layer", name)
		}
	}
}

// commandFiles are the production files of the Commands layer, wherever its
// packages are. A rule about commands uses it, and so cannot be left behind when
// a command moves.
func commandFiles(t *testing.T) map[string]*ast.File {
	t.Helper()

	files := map[string]*ast.File{}

	for pkg := range moduleImports(t) {
		if musher.layers[musher.entryOf(pkg)] != commands {
			continue
		}

		for path, file := range parseGoFiles(t, pkg) {
			if !strings.HasSuffix(path, "_test.go") {
				files[path] = file
			}
		}
	}

	if len(files) == 0 {
		t.Fatal("the Commands layer has no file, so nothing would be checked")
	}

	return files
}

// TestCommandsUseNoHTTP leaves requests to internal/client.
func TestCommandsUseNoHTTP(t *testing.T) {
	t.Parallel()

	for path, file := range commandFiles(t) {
		for _, imp := range file.Imports {
			if imp.Path.Value == `"net/http"` {
				t.Errorf("%s imports net/http; a command calls a use case or internal/client", path)
			}
		}
	}
}

// TestOnlyCommandsImportCobra keeps every command in the layer that the rules
// about commands look at.
func TestOnlyCommandsImportCobra(t *testing.T) {
	t.Parallel()

	for _, pkg := range loadAllPackages(t) {
		name := strings.TrimPrefix(pkg.ImportPath, moduleRoot+"/")
		if slices.Contains(pkg.Imports, "github.com/spf13/cobra") && musher.layers[musher.entryOf(name)] != commands {
			t.Errorf("%s imports cobra and is not in the Commands layer", name)
		}
	}
}
