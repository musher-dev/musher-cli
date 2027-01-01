package policy_test

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/safeio"
)

// api is one API of the platform that this program calls. Each has a client, a
// credential and a pinned contract of its own, so another row is another way out of
// this program, and a decision.
type api struct {
	// clients are the packages that make its requests, and why each may.
	clients map[string]string
	// users are the packages that may import a client, and why.
	users map[string]string
	// contract is the file that pins the released contract the client is held to.
	contract string
	// apart is a part of the program that has this API alone: it never reaches
	// another API's client, or a person's credential. Empty when there is none.
	apart string
}

var apis = map[string]api{
	"public": {
		clients: map[string]string{
			"internal/client":        "the public API",
			"internal/client/stream": "the public API's event streams",
		},
		users: map[string]string{
			"internal/cli":                  "turns its refusals into messages and exit codes",
			"internal/cli/hosted":           "prints hosted agents and what they cost",
			"internal/cli/home":             "gives the interactive UI what the platform answers",
			"internal/agenthealth":          "only the shape of a report; TestAgentHealthReachesNothingElse says which names",
			"internal/cli/agent":            "reads a spec kept in Musher, and gives the reporter its one call",
			"internal/cli/agentaccess":      "gives the use case what an agent says it reaches",
			"internal/cli/agentoverview":    "prints which agents there are, and how each is",
			"internal/cli/auth":             "signs in, and prints the connections of an account",
			"internal/cli/catalog":          "prints listings and the library",
			"internal/cli/clitest":          "what the platform answers in tests of commands",
			"internal/cli/config":           "pages through what it prints",
			"internal/cli/configure":        "prints environments, domains, volumes and registry credentials",
			"internal/cli/deployment":       "prints deployments, their logs and metrics",
			"internal/cli/desksetup":        "gives the use cases what people say of a desk",
			"internal/cli/desk":             "prints desks and their work",
			"internal/cli/project":          "prints what a project deploys, and reads its refusals",
			"internal/cli/signin":           "makes the client a sign-in is checked with",
			"internal/cli/kit":              "gives commands a client, and explains its errors",
			"internal/doctor":               "checks that the API answers",
			"internal/platform":             "the use cases",
			"internal/session":              "signs the client in",
			"internal/testutil":             "a client for tests",
			"internal/testutil/projecttest": "the platform a project is deployed to in tests",
			"internal/testutil/desktest":    "the platform a worklist is synced to in tests",
			"internal/tui":                  "shows what the client answers",
			"internal/workflow":             "deploys a project",
			"internal/worksync":             "the shape of a send and its answer; the calls are given to it",
		},
		contract: "internal/client/testdata/public-contract.json",
	},
	"runner": {
		clients: map[string]string{
			"internal/runner/api": "the generated client of the runner API",
		},
		users: map[string]string{
			"internal/runner": "runner mode",
		},
		contract: "contracts/vendor/platform-api/vendored.json",
		apart:    "internal/runner",
	},
	"chat-bridge": {
		clients: map[string]string{
			"internal/chatbridge/relay": "the relay between a hosted agent and Musher",
		},
		users: map[string]string{
			"internal/chatbridge":      "passes on commands and events",
			"internal/cli/hostedagent": "gives the client its address and key",
		},
		contract: "contracts/vendor/platform-api/chat-bridge.json",
		apart:    "internal/chatbridge",
	},
}

// personal leads to a person's credential, or to what acts with one. A part that has
// one API alone has a credential of its own and never reaches these.
var personal = []string{"internal/auth", "internal/config", "internal/update", "internal/workflow"}

// deniedBeside are the packages that a part never reaches when the named API is the
// only one it may call: every other API's client, and what is personal.
func deniedBeside(name string) []string {
	var denied []string

	for _, other := range slices.Sorted(maps.Keys(apis)) {
		if other == name {
			continue
		}

		for _, client := range slices.Sorted(maps.Keys(apis[other].clients)) {
			denied = append(denied, moduleRoot+"/"+client)
		}
	}

	for _, pkg := range personal {
		denied = append(denied, moduleRoot+"/"+pkg)
	}

	return denied
}

// apiViolations compares a table of APIs with what the packages import, both ways.
func apiViolations(table map[string]api, imports map[string][]string) []string {
	var found []string

	for _, name := range slices.Sorted(maps.Keys(table)) {
		row, used := table[name], map[string]bool{}

		for _, client := range slices.Sorted(maps.Keys(row.clients)) {
			if _, ok := imports[client]; !ok {
				found = append(found, "the "+name+" API's client "+client+" is no package")
			}
		}

		for _, pkg := range slices.Sorted(maps.Keys(imports)) {
			if row.clients[pkg] != "" {
				continue
			}

			for _, imported := range imports[pkg] {
				if row.clients[imported] == "" {
					continue
				}

				used[pkg] = true

				if row.users[pkg] == "" {
					found = append(found, pkg+" may not use the "+name+" API: it imports "+imported)
				}
			}
		}

		for _, pkg := range slices.Sorted(maps.Keys(row.users)) {
			if !used[pkg] {
				found = append(found, pkg+" does not use the "+name+" API: take it out of the table")
			}
		}
	}

	return found
}

// TestEachAPIHasItsUsers holds the table of APIs to the code. A client that has no
// row fails TestNamedUsers, because only a row lets a package use net/http as one.
func TestEachAPIHasItsUsers(t *testing.T) {
	t.Parallel()

	for _, problem := range apiViolations(apis, moduleImports(t)) {
		t.Errorf("%s (internal/policy/apis_test.go)", problem)
	}
}

// TestAPIsStayApart walks the production import graph from each part that has one API
// alone, and fails on any path to another, so that runner mode and
// the chat bridge cannot call the public API even by accident.
func TestAPIsStayApart(t *testing.T) {
	t.Parallel()

	apart := 0

	for name, row := range apis {
		if row.apart == "" {
			continue
		}

		apart++

		assertNeverReaches(t, row.apart, moduleRoot+"/"+row.apart, deniedBeside(name))
	}

	if apart == 0 {
		t.Error("no part is kept apart, and runner mode must be")
	}
}

// TestRunnerCommandsReachOnlyRunnerMode keeps the commands of runner mode off the
// public API's client and the config loader too.
func TestRunnerCommandsReachOnlyRunnerMode(t *testing.T) {
	t.Parallel()

	assertNeverReaches(t, "the runner commands", moduleRoot+"/internal/cli/runner", deniedBeside("runner"))
}

// TestHostedAgentCommandsReachOnlyTheRelay does the same for what runs beside a hosted
// agent, which has a key of its own.
func TestHostedAgentCommandsReachOnlyTheRelay(t *testing.T) {
	t.Parallel()

	assertNeverReaches(t, "the hosted-agent commands", moduleRoot+"/internal/cli/hostedagent", deniedBeside("chat-bridge"))
}

var release = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// TestEachAPIPinsAContract refuses a client that is held to no released contract, or
// to the contract of another one.
func TestEachAPIPinsAContract(t *testing.T) {
	t.Parallel()

	pinned := map[string]string{}

	for _, name := range slices.Sorted(maps.Keys(apis)) {
		file := apis[name].contract
		if other := pinned[file]; other != "" {
			t.Errorf("the %s and the %s API have one contract, %q", other, name, file)
		}

		pinned[file] = name

		content, err := safeio.ReadFile(filepath.Join(repoRoot(t), file))
		if err != nil {
			t.Errorf("the %s API's contract: %v", name, err)

			continue
		}

		var contract struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(content, &contract); err != nil || !release.MatchString(contract.Version) {
			t.Errorf("the %s API's contract %s pins no release: %q, %v", name, file, contract.Version, err)
		}
	}
}

// TestPlatformAPICopiesAreOfOneRelease holds the two records of files copied from
// platform-api to one release, the one .repo/dependencies.toml declares. Apart, a copy
// falls behind unseen.
func TestPlatformAPICopiesAreOfOneRelease(t *testing.T) {
	t.Parallel()

	declared, err := safeio.ReadFile(filepath.Join(repoRoot(t), ".repo", "dependencies.toml"))
	if err != nil {
		t.Fatal(err)
	}

	entries := regexp.MustCompile(`(?m)^repository = "platform-api"\noutput = "contracts"\nversion = "([^"]+)"$`).
		FindAllStringSubmatch(string(declared), -1)
	if len(entries) != 1 {
		t.Fatalf(".repo/dependencies.toml declares platform-api's contracts %d times, want once", len(entries))
	}

	for _, name := range []string{"runner", "chat-bridge"} {
		file := apis[name].contract

		content, err := safeio.ReadFile(filepath.Join(repoRoot(t), file))
		if err != nil {
			t.Fatal(err)
		}

		var record struct{ Version, Tag string }
		if err := json.Unmarshal(content, &record); err != nil {
			t.Fatal(err)
		}

		if want := entries[0][1]; record.Version != want || record.Tag != "v"+want {
			t.Errorf("%s is of %s (%s), and .repo/dependencies.toml declares %s", file, record.Version, record.Tag, want)
		}
	}
}

func TestAPITableRefuses(t *testing.T) {
	t.Parallel()

	table := map[string]api{
		"one": {clients: map[string]string{"one": "x"}, users: map[string]string{"cmd": "x"}},
		"two": {clients: map[string]string{"two": "x", "two/api": "x"}, users: map[string]string{"cmd": "x"}},
	}

	for name, test := range map[string]struct {
		imports map[string][]string
		want    string
	}{
		"nothing": {
			map[string][]string{"one": nil, "two": {"two/api"}, "two/api": nil, "cmd": {"one", "two"}}, "",
		},
		"a user without an entry": {
			map[string][]string{"one": nil, "two": nil, "two/api": nil, "cmd": {"one", "two"}, "new": {"two/api"}},
			"new may not use the two API: it imports two/api",
		},
		"one API's client that uses another's": {
			map[string][]string{"one": {"two"}, "two": nil, "two/api": nil, "cmd": {"one", "two"}},
			"one may not use the two API: it imports two",
		},
		"an entry that is not used": {
			map[string][]string{"one": nil, "two": nil, "two/api": nil, "cmd": {"two"}},
			"cmd does not use the one API: take it out of the table",
		},
		"a client that is gone": {
			map[string][]string{"one": nil, "two": nil, "cmd": {"one", "two"}},
			"the two API's client two/api is no package",
		},
	} {
		if got := strings.Join(apiViolations(table, test.imports), "\n"); got != test.want {
			t.Errorf("%s: got %q, want %q", name, got, test.want)
		}
	}
}
