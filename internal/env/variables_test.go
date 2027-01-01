package env

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"
)

// unpublished are the variables no person is told to set, and why.
var unpublished = map[string]string{
	APIURL:               "a configuration key has it",
	AgentBriefed:         "set for the harness of an agent, as the help of agent run says",
	InputsFile:           "runner mode",
	ResultsFile:          "runner mode",
	RegistryHost:         "runner mode",
	ChatRelayURL:         "the chat bridge of a hosted agent",
	ChatKey:              "the chat bridge of a hosted agent",
	ChatKeyFile:          "the chat bridge of a hosted agent",
	CodexHome:            "Codex, whose variable it is",
	HermesHome:           "the chat bridge of a hosted agent",
	HermesManagedDir:     "Hermes, whose variable it is",
	OpenClawStateDir:     "the chat bridge of a hosted agent",
	OpenClawPassword:     "the chat bridge of a hosted agent",
	OpenCodePassword:     "the chat bridge of a hosted agent",
	OpenClawConfigPath:   "OpenClaw, whose variable it is",
	OpenClawIncludeRoots: "OpenClaw, whose variable it is",
	TmpDir:               "the system's",
	XDGRuntimeDir:        "the system's",
	SSHConnection:        "the system's",
	Display:              "the system's",
	WaylandDisplay:       "the system's",
	WSLDistro:            "the system's",
	SudoUser:             "the system's",
	Term:                 "the system's",
}

// TestEveryVariableIsPublishedOrNot makes a new variable a decision.
func TestEveryVariableIsPublishedOrNot(t *testing.T) {
	t.Parallel()

	file, err := parser.ParseFile(token.NewFileSet(), "env.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}

	known := map[string]bool{}

	ast.Inspect(file, func(node ast.Node) bool {
		if constant, ok := node.(*ast.ValueSpec); ok {
			for _, value := range constant.Values {
				if literal, ok := value.(*ast.BasicLit); ok {
					name, _ := strconv.Unquote(literal.Value)
					known[name] = true
				}
			}
		}

		return true
	})

	published := map[string]bool{}

	for _, variable := range Variables() {
		published[variable.Name] = true

		if variable.Description == "" || !known[variable.Name] {
			t.Errorf("%s has no description or no constant", variable.Name)
		}
	}

	for name := range known {
		if _, left := unpublished[name]; left == published[name] {
			t.Errorf("%s must be in Variables or in unpublished, and not in both", name)
		}
	}
}
