package policy_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// engineLibraries are what makes the build engine large: BuildKit and Docker's client,
// and pack.
var engineLibraries = []string{"github.com/moby/", "github.com/buildpacks/"}

// linksBuildEngine are the packages outside internal/build that link the build engine,
// themselves or through what they import. A program that does not build images leaves
// these out, so another entry makes every such program larger.
var linksBuildEngine = map[string]string{
	"cmd/musher":           "the program with every command",
	"internal/cli/project": "builds images on this machine",
	"internal/cli/runner":  "runs the runner",
	"internal/runner":      "builds inside the guest, with internal/build/guest alone",
}

// TestOnlyBuildersLinkTheEngine holds the list to the code, both ways.
func TestOnlyBuildersLinkTheEngine(t *testing.T) {
	t.Parallel()

	for _, problem := range compareUsers("link the build engine", linksBuildEngine, engineLinkers(moduleImportGraph(t))) {
		t.Error(problem)
	}
}

// TestWorkOfAgentsNeverReachesTheEngine is for the parts that a program without a
// builder is made of.
func TestWorkOfAgentsNeverReachesTheEngine(t *testing.T) {
	t.Parallel()

	var engine []string

	for importPath, imports := range moduleImportGraph(t) {
		if slices.ContainsFunc(imports, isEngineLibrary) {
			engine = append(engine, importPath)
		}
	}

	if len(engine) == 0 {
		t.Fatal("no package imports an engine's library, so nothing was checked")
	}

	for _, start := range []string{
		"internal/cli/agent", "internal/cli/agentaccess", "internal/cli/agentoverview", "internal/cli/auth", "internal/cli/desk",
		"internal/cli/hostedagent", "internal/cli/mcp", "internal/deskwork",
	} {
		assertNeverReaches(t, start, moduleRoot+"/"+start, engine)
	}
}

// TestEngineLinkersAreFound proves that the search can fail, through another package too.
func TestEngineLinkersAreFound(t *testing.T) {
	t.Parallel()

	graph := maps.Clone(moduleImportGraph(t))
	desk, workflow := moduleRoot+"/internal/cli/desk", moduleRoot+"/internal/workflow"

	graph[desk] = append(slices.Clone(graph[desk]), workflow)
	if engineLinkers(graph)["internal/cli/desk"] {
		t.Fatal("internal/workflow links the engine, so this proves nothing")
	}

	graph[workflow] = append(slices.Clone(graph[workflow]), moduleRoot+"/internal/build")

	found := engineLinkers(graph)
	if !found["internal/cli/desk"] || !found["internal/workflow"] {
		t.Errorf("engineLinkers = %v, want the desk, which reaches the engine through workflow", found)
	}
}

func isEngineLibrary(importPath string) bool {
	return slices.ContainsFunc(engineLibraries, func(prefix string) bool { return strings.HasPrefix(importPath, prefix) })
}

// moduleImportGraph is what each production package imports, by import path.
func moduleImportGraph(t *testing.T) map[string][]string {
	t.Helper()

	graph := map[string][]string{}
	for _, pkg := range loadAllPackages(t) {
		graph[pkg.ImportPath] = pkg.Imports
	}

	return graph
}

// engineLinkers are the packages outside internal/build from which an import leads to an
// engine's library, named from the module's root.
func engineLinkers(graph map[string][]string) map[string]bool {
	links := map[string]bool{}

	for changed := true; changed; {
		changed = false

		for importPath, imports := range graph {
			if !links[importPath] && slices.ContainsFunc(imports, func(imp string) bool { return isEngineLibrary(imp) || links[imp] }) {
				links[importPath] = true
				changed = true
			}
		}
	}

	outside := map[string]bool{}

	for importPath := range links {
		if name := strings.TrimPrefix(importPath, moduleRoot+"/"); name != "internal/build" && !strings.HasPrefix(name, "internal/build/") {
			outside[name] = true
		}
	}

	return outside
}
