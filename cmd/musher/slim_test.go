package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

const modulePath = "github.com/musher-dev/musher-cli/"

// commandsBelow are a program's commands by path, the hidden ones too, and without its
// root.
func commandsBelow(root *cobra.Command) map[string]*cobra.Command {
	found := map[string]*cobra.Command{}

	var walk func(cmd *cobra.Command)

	walk = func(cmd *cobra.Command) {
		for _, child := range cmd.Commands() {
			found[pathOf(child)] = child
			walk(child)
		}
	}

	walk(root)

	return found
}

// TestSlimIsTheFullEditionWithoutWhatItLacks holds the two lists of commands together,
// both ways: a new command joins the slim edition or slimLacks.
func TestSlimIsTheFullEditionWithoutWhatItLacks(t *testing.T) {
	t.Parallel()

	out, _, _ := testWriter(false, false)
	full, slim := commandsBelow(newRootCmdWithOutput(out)), commandsBelow(cli.NewRoot(out, newSlimProgram()))

	for path, cmd := range full {
		switch has := slim[path]; {
		case slices.ContainsFunc(slimLacks, func(name string) bool { return path == name || strings.HasPrefix(path, name+" ") }):
			if has != nil && !has.Hidden {
				t.Errorf("slimLacks names %q, which the slim edition has", path)
			}
		case has == nil:
			t.Errorf("the slim edition has no %q: add it to newSlimProgram, or its noun to slimLacks", path)
		case !sameCommand(has, cmd):
			t.Errorf("%q differs between the editions", path)
		}
	}

	for path := range slim {
		if full[path] == nil {
			t.Errorf("the slim edition has or lacks %q, which the full one does not have", path)
		}
	}
}

// sameCommand reports whether a command is the same in both editions. The help text of a
// noun of which the slim edition lacks some commands may differ.
func sameCommand(slim, full *cobra.Command) bool {
	has, want := describeCommand(slim), describeCommand(full)

	if slices.ContainsFunc(slimLacks, func(name string) bool { return strings.HasPrefix(name, pathOf(full)+" ") }) {
		has.Short, has.Long = want.Short, want.Long
	}

	return reflect.DeepEqual(has, want)
}

// runSlim runs the slim edition's commands in this program, which has all of them.
func runSlim(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Setenv("MUSHER_HOME", t.TempDir())

	was := buildinfo.Edition
	buildinfo.Edition = buildinfo.Slim

	defer func() { buildinfo.Edition = was }()

	out, printed, said := testWriter(false, false)
	root := cli.NewRoot(out, newSlimProgram())
	root.SetOut(printed)
	root.SetArgs(args)

	if err := root.Execute(); err != nil {
		code = cli.HandleError(out, err)
	}

	return code, printed.String(), said.String()
}

func TestSlimRefusesWhatItLacks(t *testing.T) {
	for _, name := range slimLacks {
		typed := strings.Fields(name)

		for _, args := range [][]string{
			typed,
			slices.Concat(typed, []string{"--help"}),
			slices.Concat([]string{"--no-color"}, typed, []string{"an-argument", "--a-flag", "x"}),
		} {
			code, stdout, stderr := runSlim(t, args...)
			if code != clierrors.ExitUsage || stdout != "" {
				t.Errorf("musher %q: exit %d, stdout %q, want %d and nothing", args, code, stdout, clierrors.ExitUsage)
			}

			wantAll(t, stderr, "slim edition", "'"+name+"'", "The full edition has it")
		}

		if _, stdout, _ := runSlim(t, slices.Concat([]string{"help"}, typed)...); !strings.Contains(stdout, "Only the full edition of musher has '"+name+"'") {
			t.Errorf("musher help %s = %q", name, stdout)
		}
	}
}

// TestSlimAlone holds a bare slim program to its help, and a name that neither edition
// has to being unknown.
func TestSlimAlone(t *testing.T) {
	code, stdout, _ := runSlim(t)
	if code != 0 {
		t.Errorf("exit %d, want the help", code)
	}

	wantAll(t, stdout, "The slim edition of musher", "mcp ", "desk ", "agent ", "auth ", "version ")

	for _, absent := range append([]string{"no-tui", "interactive UI"}, slimLacks...) {
		if regexp.MustCompile(`(?m)^ +`+absent+` `).MatchString(stdout) || strings.Contains(stdout, "--"+absent) {
			t.Errorf("the help names %s:\n%s", absent, stdout)
		}
	}

	// `musher list` was renamed to a command that the slim edition lacks.
	for _, unknown := range []string{"nope", "list"} {
		code, _, stderr := runSlim(t, unknown)
		if code != clierrors.ExitUsage || !strings.Contains(stderr, "Unknown command '"+unknown+"'") || strings.Contains(stderr, "deployment") {
			t.Errorf("musher %s: exit %d, %q", unknown, code, stderr)
		}
	}
}

// slimNeverSays are the files that the slim edition links and that name a command it
// lacks, each with why none of its commands prints that text.
var slimNeverSays = map[string]string{
	"internal/cli/kit/watch.go":                "only a deploy that is waited for",
	"internal/cli/meta/arguments.go":           "GroupArgs names a new form only where the program has it",
	"internal/cli/source/source.go":            "only a command that takes a project or a deployment: agent link reads one file",
	"internal/config/keys.go":                  "the descriptions that config list prints",
	"internal/deployspec/load.go":              "the first line of a file that musher init wrote, which it looks for",
	"internal/platform/catalog.go":             "only the commands for catalog apps",
	"internal/platform/credential.go":          "only the commands for deployments",
	"internal/platform/custom_domain.go":       "only the commands for custom domains",
	"internal/platform/deployment.go":          "only the commands for deployments",
	"internal/platform/endpoint.go":            "only the commands for endpoints",
	"internal/platform/environment.go":         "only the commands for environments",
	"internal/platform/hosted_agent.go":        "only the commands with which people manage hosted agents",
	"internal/platform/library.go":             "only the commands for components and blueprints",
	"internal/platform/operate.go":             "only the commands for deployments",
	"internal/platform/registry_credential.go": "only the commands for registry credentials",
	"internal/platform/replica.go":             "only the commands for replicas",
	"internal/platform/rollout.go":             "only the commands for deployments",
	"internal/platform/variable.go":            "only the commands for variables",
	"internal/platform/volume.go":              "only the commands for volumes",
}

// TestSlimNamesOnlyWhatItHas reads every text in what the slim edition links, and finds
// those that name a command it lacks. The full edition's words in a call of ByEdition are
// left out.
func TestSlimNamesOnlyWhatItHas(t *testing.T) {
	t.Parallel()

	missing := regexp.MustCompile(`\bmusher (` + strings.Join(slimLacks, "|") + `)\b`)
	named := map[string][]string{}

	for _, pkg := range testutil.LinkedPackages(t, "slim") {
		dir, ours := strings.CutPrefix(pkg.ImportPath, modulePath)
		if !ours {
			continue
		}

		for _, name := range pkg.GoFiles {
			parsed, err := parser.ParseFile(token.NewFileSet(), filepath.Join(pkg.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}

			ast.Inspect(parsed, textsOfSlim(func(text string) {
				if missing.MatchString(text) {
					named[dir+"/"+name] = append(named[dir+"/"+name], text)
				}
			}))
		}
	}

	for _, file := range slices.Sorted(maps.Keys(named)) {
		if slimNeverSays[file] == "" {
			t.Errorf("%s names a command that the slim edition lacks: %q; use buildinfo.ByEdition, or say in slimNeverSays why it is never printed", file, named[file])
		}
	}

	for file := range slimNeverSays {
		if named[file] == nil {
			t.Errorf("%s names no command that the slim edition lacks: take it out of slimNeverSays", file)
		}
	}
}

// textsOfSlim visits the string literals that the slim edition can show.
func textsOfSlim(visit func(text string)) func(ast.Node) bool {
	var inspect func(node ast.Node) bool

	inspect = func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.BasicLit:
			if node.Kind == token.STRING {
				visit(node.Value)
			}
		case *ast.CallExpr:
			if called, ok := node.Fun.(*ast.SelectorExpr); ok && called.Sel.Name == "ByEdition" {
				ast.Inspect(node.Args[1], inspect)

				return false
			}
		}

		return true
	}

	return inspect
}
