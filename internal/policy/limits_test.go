package policy_test

import (
	"bufio"
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// talksHTTP are the packages that may import net/http and are no client of a
// platform API, and why. Those clients are in the table in apis_test.go.
var talksHTTP = map[string]string{
	"internal/chatbridge/hermes":   "the agent's harness, on the loopback address",
	"internal/chatbridge/openclaw": "the agent's harness, on the loopback address",
	"internal/chatbridge/opencode": "the agent's harness, on the loopback address",
	"internal/oauth":               "signing in with a browser",
	"internal/runner":              "wraps the runner API's client, and makes the transfers a run is given",
	"internal/build/registry":      "pushing an image",
	"internal/update":              "the releases on GitHub",
	"internal/workflow":            "only the names of status codes; to be removed",
	"internal/testutil":            "the servers that tests talk to",

	"internal/testutil/bridgetest": "the relay that tests of the chat bridge talk to",
	"internal/testutil/desktest":   "the platform that a worklist is synced to in tests",
}

// speaksWebSocket are the packages that may import a WebSocket library, and why. It is
// not net/http, and as much a way out of this program.
var speaksWebSocket = map[string]string{
	"internal/chatbridge/openclaw": "OpenClaw's gateway, on the loopback address, speaks nothing else",
}

// webSocketLibraries are the ones that people use. The first is the one in go.mod.
var webSocketLibraries = []string{
	"github.com/coder/websocket", "nhooyr.io/websocket", "github.com/gorilla/websocket", "github.com/gobwas/ws", "golang.org/x/net/websocket",
}

// timerCalls are the functions of time that wait, or make what does.
var timerCalls = []string{"Sleep", "After", "AfterFunc", "NewTimer", "NewTicker", "Tick"}

// waits are the files that may make a timer, and why. Trying again has one home,
// internal/backoff, so what is new here is a wait for something else.
var waits = map[string]string{
	"internal/backoff/backoff.go":          "waits before anything is tried again",
	"internal/cli/desk/watch.go":           "redraws a list that is watched",
	"internal/cli/machine/update_hooks.go": "how long an update check may hold up the end of a command",
	"internal/chatbridge/link/link.go":     "gives up a stream that is silent for too long",
	"internal/client/stream/stream.go":     "the clock of a follower: its waits and its idle limit",
	"internal/mcpserver/stdio.go":          "how long the last answers may take",
	"internal/output/spinner.go":           "moves the line that says something is going on",
	"internal/platform/deployment.go":      "asks again how a deployment is",
	"internal/runner/logs.go":              "sends log lines in batches",
	"internal/safeio/safeio.go":            "replaces a file that Windows holds open",
	"internal/service/attend.go":           "how long a program that was told to stop has",
	"internal/service/await_unix.go":       "tells a program that stopped itself from one the terminal stopped",
	"internal/service/service.go":          "waits between the tries of a service",
	"internal/terminal/browser.go":         "how long a browser may take to open",
	"internal/workflow/deploy.go":          "asks again how a rollout is",
}

// TestNamedUsers holds the lists above to the code, both ways.
func TestNamedUsers(t *testing.T) {
	t.Parallel()

	http, sockets := map[string]bool{}, map[string]bool{}

	for _, pkg := range loadAllPackages(t) {
		name := strings.TrimPrefix(pkg.ImportPath, moduleRoot+"/")
		if slices.Contains(pkg.Imports, "net/http") {
			http[name] = true
		}

		if slices.ContainsFunc(webSocketLibraries, func(library string) bool { return slices.Contains(pkg.Imports, library) }) {
			sockets[name] = true
		}
	}

	mayTalk := maps.Clone(talksHTTP)
	for _, row := range apis {
		maps.Copy(mayTalk, row.clients)
	}

	timers := map[string]bool{}

	for name, file := range productionFiles(t) {
		for _, member := range timerCalls {
			if containsSelectorCall(file.syntax, "time", member) {
				timers[name] = true
			}
		}
	}

	for what, list := range map[string]struct {
		allowed map[string]string
		used    map[string]bool
	}{
		"import net/http":            {mayTalk, http},
		"import a WebSocket library": {speaksWebSocket, sockets},
		"make a timer":               {waits, timers},
	} {
		for _, problem := range compareUsers(what, list.allowed, list.used) {
			t.Error(problem)
		}
	}
}

func compareUsers(what string, allowed map[string]string, used map[string]bool) []string {
	var found []string

	for _, name := range slices.Sorted(maps.Keys(used)) {
		if allowed[name] == "" {
			found = append(found, name+" is not on the list of what may "+what+" (internal/policy)")
		}
	}

	for _, name := range slices.Sorted(maps.Keys(allowed)) {
		if !used[name] {
			found = append(found, name+" does not "+what+" any more: take it off the list")
		}
	}

	return found
}

// What a file and a function may hold. What was longer when the limits came is in
// testdata/baseline.tsv, and may only shrink.
const (
	maxFileLines     = 500
	maxFunctionLines = 80
	// maxCommandLines is for one package of commands.
	maxCommandLines = 3000
	// slack is how far a recorded size may be above the real one, as a part of it,
	// before the baseline has to follow.
	slack = 10
)

type sourceFile struct {
	syntax *ast.File
	lines  int
	set    *token.FileSet
}

// productionFiles are the hand-written files that ship, by path from the root. The
// tests share them, so none may change them.
func productionFiles(t *testing.T) map[string]sourceFile {
	t.Helper()

	files, err := allProductionFiles()
	if err != nil {
		t.Fatal(err)
	}

	if len(files) == 0 {
		t.Fatal("no production file was found, so nothing would be checked")
	}

	return files
}

var allProductionFiles = sync.OnceValues(readProductionFiles)

func readProductionFiles() (map[string]sourceFile, error) {
	pkgs, err := allPackages()
	if err != nil {
		return nil, err
	}

	files := map[string]sourceFile{}

	for _, listed := range pkgs {
		pkg := strings.TrimPrefix(listed.ImportPath, moduleRoot+"/")

		paths, err := filepath.Glob(filepath.Join("..", "..", filepath.FromSlash(pkg), "*.go"))
		if err != nil {
			return nil, repoerrors.Errorf("list the files of %s: %w", pkg, err)
		}

		for _, path := range paths {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}

			set := token.NewFileSet()

			file, err := parser.ParseFile(set, path, nil, parser.ParseComments|parser.SkipObjectResolution)
			if err != nil {
				return nil, repoerrors.Errorf("parse %s: %w", path, err)
			}

			if !ast.IsGenerated(file) {
				files[pkg+"/"+filepath.Base(path)] = sourceFile{syntax: file, lines: set.File(file.FileStart).LineCount() - 1, set: set}
			}
		}
	}

	return files, nil
}

type size struct {
	limit, lines int
}

// sizes are the files, functions and packages of commands that are over a limit.
func sizes(t *testing.T) map[string]size {
	t.Helper()

	over := map[string]size{}
	packages := map[string]int{}

	for name, file := range productionFiles(t) {
		if file.lines > maxFileLines {
			over[name] = size{maxFileLines, file.lines}
		}

		if pkg := filepath.ToSlash(filepath.Dir(name)); musher.layers[musher.entryOf(pkg)] == commands {
			packages[pkg] += file.lines
		}

		for _, declared := range file.syntax.Decls {
			function, ok := declared.(*ast.FuncDecl)
			if !ok {
				continue
			}

			lines := file.set.Position(function.End()).Line - file.set.Position(function.Pos()).Line + 1
			if lines > maxFunctionLines {
				over[name+":"+function.Name.Name] = size{maxFunctionLines, lines}
			}
		}
	}

	for pkg, lines := range packages {
		if lines > maxCommandLines {
			over[pkg] = size{maxCommandLines, lines}
		}
	}

	return over
}

func TestSizesOnlyShrink(t *testing.T) {
	t.Parallel()

	for _, problem := range compareSizes(readBaseline(t), sizes(t)) {
		t.Error(problem)
	}
}

func compareSizes(recorded map[string]int, over map[string]size) []string {
	var found []string

	for _, name := range slices.Sorted(maps.Keys(over)) {
		now := over[name]

		switch was, known := recorded[name]; {
		case !known:
			found = append(found, fmt.Sprintf("%s has %d lines, and the limit is %d: split it", name, now.lines, now.limit))
		case now.lines > was:
			found = append(found, fmt.Sprintf("%s has %d lines, and may only shrink from %d: put what is new elsewhere", name, now.lines, was))
		case was > now.lines+now.lines/slack:
			found = append(found, fmt.Sprintf("%s has shrunk to %d lines: write that in testdata/baseline.tsv, where it has %d", name, now.lines, was))
		}
	}

	for _, name := range slices.Sorted(maps.Keys(recorded)) {
		if _, still := over[name]; !still {
			found = append(found, name+" is within the limit now, or gone: take it out of testdata/baseline.tsv")
		}
	}

	return found
}

func readBaseline(t *testing.T) map[string]int {
	t.Helper()

	file, err := os.Open(filepath.Join("testdata", "baseline.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	recorded := map[string]int{}

	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		name, number, _ := strings.Cut(line, "\t")

		recorded[name], err = strconv.Atoi(number)
		if err != nil {
			t.Fatalf("baseline.tsv: %q: %v", line, err)
		}
	}

	return recorded
}

// TestLimitsRefuse proves that the lists and the baseline can fail.
func TestLimitsRefuse(t *testing.T) {
	t.Parallel()

	users := compareUsers("wait", map[string]string{"a": "why", "gone": "why"}, map[string]bool{"a": true, "new": true})
	if len(users) != 2 || !strings.HasPrefix(users[0], "new is not on the list") || !strings.HasPrefix(users[1], "gone does not wait") {
		t.Errorf("compareUsers = %q", users)
	}

	for name, test := range map[string]struct {
		recorded, now int
		want          string
	}{
		"as recorded":      {600, 600, ""},
		"a little less":    {600, 590, ""},
		"grown":            {600, 601, "may only shrink"},
		"much less":        {700, 600, "has shrunk to 600"},
		"new":              {0, 600, "split it"},
		"within the limit": {600, 0, "within the limit now"},
	} {
		recorded, over := map[string]int{}, map[string]size{}
		if test.recorded > 0 {
			recorded["file"] = test.recorded
		}

		if test.now > 0 {
			over["file"] = size{maxFileLines, test.now}
		}

		got := strings.Join(compareSizes(recorded, over), "\n")
		if (test.want == "") != (got == "") || !strings.Contains(got, test.want) {
			t.Errorf("%s: compareSizes = %q, want %q", name, got, cmp.Or(test.want, "nothing"))
		}
	}
}
