package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// The naming standard (docs/engineering/command-conventions.md), enforced: every public
// command is made of the words in contracts/cli/vocabulary.json and agrees with
// contracts/cli/coverage.json about the API operations it calls.

const (
	statusMapped   = "mapped"
	statusPlanned  = "planned"
	statusExcluded = "excluded"
	statusActive   = "active"

	maxNouns = 2
)

var kebabCase = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

type vocabulary struct {
	HelpGroups     []vocabularyGroup  `json:"helpGroups"`
	DeferredGroups []vocabularyGroup  `json:"deferredGroups"`
	Nouns          []vocabularyNoun   `json:"nouns"`
	StandardVerbs  []vocabularyVerb   `json:"standardVerbs"`
	DomainVerbs    []vocabularyVerb   `json:"domainVerbs"`
	Views          []vocabularyVerb   `json:"views"`
	RootShortcuts  []vocabularyRoot   `json:"rootShortcuts"`
	ToolCommands   []vocabularyRoot   `json:"toolCommands"`
	HiddenCommands []vocabularyRoot   `json:"hiddenCommands"`
	BannedVerbs    []vocabularyBanned `json:"bannedVerbs"`
	BannedNouns    []vocabularyBanned `json:"bannedNouns"`
}

type vocabularyGroup struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type vocabularyNoun struct {
	Name    string   `json:"name"`
	Plural  string   `json:"plural"`
	Status  string   `json:"status"`
	Group   string   `json:"group"`
	Parents []string `json:"parents"`
}

type vocabularyVerb struct {
	Name      string   `json:"name"`
	Nouns     []string `json:"nouns"`
	InsteadOf []string `json:"insteadOf"`
	Opposite  string   `json:"opposite"`
	Arguments int      `json:"arguments"`
}

type vocabularyRoot struct {
	Name  string `json:"name"`
	Group string `json:"group"`
	Runs  string `json:"runs"`
}

type vocabularyBanned struct {
	Name string `json:"name"`
	Use  string `json:"use"`
}

type coverage struct {
	Counts     map[string]int      `json:"counts"`
	Operations []coverageOperation `json:"operations"`
}

type coverageOperation struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Status  string `json:"status"`
	Command string `json:"command"`
	Group   string `json:"group"`
}

func (c *coverage) find(id string) *coverageOperation {
	for i := range c.Operations {
		if c.Operations[i].ID == id {
			return &c.Operations[i]
		}
	}

	return nil
}

// loadContract reads contracts/cli/<name>.json, checks it against its schema and
// decodes it.
func loadContract(t *testing.T, name string, into any) {
	t.Helper()

	dir := filepath.Join("..", "..", "contracts", "cli")

	schema, err := jsonschema.NewCompiler().Compile(filepath.Join(dir, name+".schema.json"))
	if err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		t.Fatal(err)
	}

	document, err := jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}

	if err := schema.Validate(document); err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
}

func loadPolicy(t *testing.T) (*vocabulary, *coverage) {
	t.Helper()

	words, operations := &vocabulary{}, &coverage{}
	loadContract(t, "vocabulary", words)
	loadContract(t, "coverage", operations)

	return words, operations
}

// nounUnder finds the noun called name that may follow parent, "" for the root.
func (v *vocabulary) nounUnder(parent, name string) *vocabularyNoun {
	for i := range v.Nouns {
		noun := &v.Nouns[i]
		if noun.Name != name {
			continue
		}

		if parent == "" && len(noun.Parents) == 0 || slices.Contains(noun.Parents, parent) {
			return noun
		}
	}

	return nil
}

func findRoot(list []vocabularyRoot, name string) *vocabularyRoot {
	for i := range list {
		if list[i].Name == name {
			return &list[i]
		}
	}

	return nil
}

// checkWord refuses a word that no command may contain.
func (v *vocabulary) checkWord(word string) error {
	if !kebabCase.MatchString(word) {
		return clierrors.Errorf("%q is not kebab-case", word)
	}

	for _, banned := range slices.Concat(v.BannedVerbs, v.BannedNouns) {
		if banned.Name == word {
			return clierrors.Errorf("%q is banned; use %s", word, banned.Use)
		}
	}

	for i := range v.Nouns {
		if v.Nouns[i].Plural == word {
			return clierrors.Errorf("%q is plural; use %q", word, v.Nouns[i].Name)
		}
	}

	return nil
}

// checkAction accepts the last word of a command: a standard verb, or a domain
// verb or view registered for the nouns before it.
func (v *vocabulary) checkAction(nouns, word string) error {
	for i := range v.StandardVerbs {
		if v.StandardVerbs[i].Name == word {
			return nil
		}

		if slices.Contains(v.StandardVerbs[i].InsteadOf, word) {
			return clierrors.Errorf("%q is not a verb here; use %q", word, v.StandardVerbs[i].Name)
		}
	}

	for _, action := range slices.Concat(v.DomainVerbs, v.Views) {
		if action.Name != word {
			continue
		}

		if !slices.Contains(action.Nouns, nouns) {
			return clierrors.Errorf("%q is not registered for %q", word, nouns)
		}

		return nil
	}

	return clierrors.Errorf("%q is not in the vocabulary", word)
}

func (v *vocabulary) isNoun(word string) bool {
	return slices.ContainsFunc(v.Nouns, func(n vocabularyNoun) bool { return n.Name == word })
}

func (v *vocabulary) isRootCommand(word string) bool {
	return findRoot(v.RootShortcuts, word) != nil || findRoot(v.ToolCommands, word) != nil
}

// checkPath holds a command, written without `musher`, to the grammar
// <noun> [<noun>] <verb>. group says that it holds other commands.
func (v *vocabulary) checkPath(path string, group bool) error {
	words := strings.Fields(path)

	for _, word := range words {
		if err := v.checkWord(word); err != nil {
			return err
		}
	}

	if len(words) == 1 && v.isRootCommand(words[0]) {
		if group {
			return clierrors.Errorf("%q is a root command, so it can hold no commands", path)
		}

		return nil
	}

	nouns := ""

	for i, word := range words {
		if v.nounUnder(nouns, word) != nil {
			nouns = strings.TrimSpace(nouns + " " + word)

			continue
		}

		if v.isNoun(word) {
			if i >= maxNouns {
				return clierrors.Errorf("%q has more than two nouns", path)
			}

			return clierrors.Errorf("noun %q may not stand under %q", word, nouns)
		}

		if nouns == "" {
			return clierrors.Errorf("%q is neither a registered noun nor a registered root command", word)
		}

		if err := v.checkAction(nouns, word); err != nil {
			return err
		}

		if i < len(words)-1 || group {
			return clierrors.Errorf("%q is a verb, so nothing may follow it", word)
		}

		return nil
	}

	if !group {
		return clierrors.Errorf("%q ends in a noun; a command needs a verb", path)
	}

	return nil
}

// maxArguments is how many positional arguments the command may take.
func (v *vocabulary) maxArguments(path string) int {
	for _, verb := range v.DomainVerbs {
		for _, nouns := range verb.Nouns {
			if nouns+" "+verb.Name == path && verb.Arguments > 0 {
				return verb.Arguments
			}
		}
	}

	return 1
}

// helpGroupTitle is the heading a root command belongs under.
func (v *vocabulary) helpGroupTitle(name string) string {
	id := ""

	if noun := v.nounUnder("", name); noun != nil {
		id = noun.Group
	} else if root := findRoot(slices.Concat(v.RootShortcuts, v.ToolCommands), name); root != nil {
		id = root.Group
	}

	for _, group := range v.HelpGroups {
		if group.ID == id {
			return group.Title
		}
	}

	return ""
}

func pathOf(cmd *cobra.Command) string {
	return strings.TrimPrefix(strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()), " ")
}

func operationsOf(cmd *cobra.Command) []string {
	return strings.Fields(cmd.Annotations[meta.AnnotationOperations])
}

// walkPublic visits every command below root that the standard applies to.
func walkPublic(words *vocabulary, root *cobra.Command, visit func(*cobra.Command)) {
	for _, child := range root.Commands() {
		if child.Hidden && !child.Parent().HasParent() && findRoot(words.HiddenCommands, child.Name()) != nil {
			continue
		}

		visit(child)
		walkPublic(words, child, visit)
	}
}

// treeViolations says how each command breaks the standard.
func treeViolations(words *vocabulary, operations *coverage, root *cobra.Command) []string {
	root.InitDefaultHelpCmd()

	var found []string

	walkPublic(words, root, func(cmd *cobra.Command) {
		for _, problem := range commandViolations(words, operations, cmd) {
			found = append(found, cmd.CommandPath()+": "+problem)
		}
	})

	return found
}

func commandViolations(words *vocabulary, operations *coverage, cmd *cobra.Command) []string {
	var found []string

	path := pathOf(cmd)
	group := cmd.HasSubCommands()

	pathErr := words.checkPath(path, group)
	if pathErr != nil {
		found = append(found, pathErr.Error())
	}

	if len(cmd.Aliases) > 0 {
		found = append(found, fmt.Sprintf("has the alias %q; a command has one name", cmd.Aliases[0]))
	}

	if cmd.Hidden || cmd.Deprecated != "" {
		found = append(found, "is hidden or deprecated; remove it, or register it in hiddenCommands")
	}

	if pathErr == nil && !cmd.Parent().HasParent() {
		if want, got := words.helpGroupTitle(cmd.Name()), describeCommand(cmd).Group; got != want {
			found = append(found, fmt.Sprintf("is under the help group %q, not %q", got, want))
		}
	}

	if group {
		return append(found, groupViolations(cmd)...)
	}

	// Cobra adds `help` itself, with nothing of ours on it.
	if path == "help" {
		return found
	}

	if findRoot(words.ToolCommands, path) == nil {
		if got, allowed := countArguments(cmd), words.maxArguments(path); got > allowed {
			found = append(found, fmt.Sprintf("takes %d positional arguments, more than %d; make the others flags", got, allowed))
		}
	}

	return append(found, operationViolations(operations, cmd)...)
}

// groupViolations checks that a mistyped subcommand is a usage error. Cobra's
// own default prints the help and exits 0.
func groupViolations(cmd *cobra.Command) []string {
	if !cmd.Runnable() || cmd.Args == nil {
		return []string{"prints help and exits 0 for an unknown subcommand; give it RunE and Args: groupArgs"}
	}

	var cliErr *clierrors.CLIError
	if err := cmd.Args(cmd, []string{"no-such-command"}); !clierrors.As(err, &cliErr) || cliErr.Code != clierrors.ExitUsage {
		return []string{"does not exit 64 for an unknown subcommand; give it Args: groupArgs"}
	}

	return nil
}

// countArguments reads the positional arguments from the usage line. One that
// repeats counts as two.
func countArguments(cmd *cobra.Command) int {
	count := 0

	for _, word := range strings.Fields(cmd.Use)[1:] {
		if strings.HasPrefix(word, "<") || strings.HasPrefix(word, "[") {
			count++
		}

		if strings.Contains(word, "...") {
			count++
		}
	}

	return count
}

func operationViolations(operations *coverage, cmd *cobra.Command) []string {
	if _, named := cmd.Annotations[meta.AnnotationOperations]; !named {
		return []string{"does not name the API operations it calls; give it Annotations: calls(...)"}
	}

	var found []string

	for _, id := range operationsOf(cmd) {
		operation := operations.find(id)

		switch {
		case operation == nil:
			found = append(found, fmt.Sprintf("calls %q, which coverage.json does not list", id))
		case operation.Status == statusExcluded:
			found = append(found, fmt.Sprintf("calls %q, which coverage.json excludes", id))
		case operation.Status == statusPlanned && operation.Command == pathOf(cmd):
			found = append(found, fmt.Sprintf("calls %q, which coverage.json still marks planned; move it to MAPPED", id))
		}
	}

	return found
}

// registryViolations says where the two files promise what the tree lacks.
func registryViolations(words *vocabulary, operations *coverage, root *cobra.Command) []string {
	root.InitDefaultHelpCmd()

	commands := map[string]*cobra.Command{}

	walkPublic(words, root, func(cmd *cobra.Command) { commands[pathOf(cmd)] = cmd })

	var found []string

	for i := range operations.Operations {
		operation := &operations.Operations[i]
		if operation.Status != statusMapped {
			continue
		}

		if cmd := commands[operation.Command]; cmd == nil {
			found = append(found, fmt.Sprintf("%s is mapped to %q, which does not exist", operation.ID, operation.Command))
		} else if !slices.Contains(operationsOf(cmd), operation.ID) {
			found = append(found, fmt.Sprintf("%s is mapped to %q, which does not call it", operation.ID, operation.Command))
		}
	}

	for i := range words.Nouns {
		noun := &words.Nouns[i]
		if used := nounIsUsed(noun, commands); used != (noun.Status == statusActive) {
			found = append(found, fmt.Sprintf("noun %q is %s, but used is %t", noun.Name, noun.Status, used))
		}
	}

	for _, entry := range slices.Concat(words.RootShortcuts, words.ToolCommands) {
		if commands[entry.Name] == nil {
			found = append(found, fmt.Sprintf("root command %q does not exist", entry.Name))
		}
	}

	return found
}

func nounIsUsed(noun *vocabularyNoun, commands map[string]*cobra.Command) bool {
	if len(noun.Parents) == 0 {
		return commands[noun.Name] != nil
	}

	return slices.ContainsFunc(noun.Parents, func(parent string) bool { return commands[parent+" "+noun.Name] != nil })
}

func TestCommandPolicy(t *testing.T) {
	t.Parallel()

	words, operations := loadPolicy(t)

	for _, problem := range treeViolations(words, operations, newRootCmd()) {
		t.Error(problem)
	}

	for _, problem := range registryViolations(words, operations, newRootCmd()) {
		t.Error(problem)
	}
}

// TestCommandPolicyShortcuts proves that a root shortcut is the command it
// stands for: built by the same constructor, with the same help and flags.
func TestCommandPolicyShortcuts(t *testing.T) {
	t.Parallel()

	words, _ := loadPolicy(t)
	root := newRootCmd()

	for _, shortcut := range words.RootShortcuts {
		if shortcut.Runs == "" {
			continue
		}

		short, _, shortErr := root.Find([]string{shortcut.Name})
		full, _, fullErr := root.Find(strings.Fields(shortcut.Runs))

		if shortErr != nil || fullErr != nil {
			t.Errorf("%s: %v, %v", shortcut.Name, shortErr, fullErr)

			continue
		}

		if reflect.ValueOf(short.RunE).Pointer() != reflect.ValueOf(full.RunE).Pointer() {
			t.Errorf("%q and %q do not run the same function", shortcut.Name, shortcut.Runs)
		}

		if short.Use != full.Use || short.Long != full.Long || short.Example != full.Example ||
			!slices.Equal(operationsOf(short), operationsOf(full)) ||
			!reflect.DeepEqual(describeCommand(short).Flags, describeCommand(full).Flags) {
			t.Errorf("%q and %q differ in usage, help, flags or operations", shortcut.Name, shortcut.Runs)
		}
	}
}

// TestCommandPolicyRegistries checks the two files against themselves.
func TestCommandPolicyRegistries(t *testing.T) {
	t.Parallel()

	words, operations := loadPolicy(t)

	groups := map[string]bool{}
	for _, group := range slices.Concat(words.HelpGroups, words.DeferredGroups) {
		groups[group.ID] = true
	}

	for i := range words.Nouns {
		noun := &words.Nouns[i]
		if err := words.checkWord(noun.Name); err != nil {
			t.Errorf("noun %q: %v", noun.Name, err)
		}

		if !groups[noun.Group] {
			t.Errorf("noun %q is in the unknown group %q", noun.Name, noun.Group)
		}
	}

	for _, action := range slices.Concat(words.DomainVerbs, words.Views) {
		for _, nouns := range action.Nouns {
			if err := words.checkPath(nouns+" "+action.Name, false); err != nil {
				t.Errorf("%q on %q: %v", action.Name, nouns, err)
			}
		}

		if action.Opposite != "" && !slices.ContainsFunc(words.DomainVerbs, func(other vocabularyVerb) bool {
			return other.Name == action.Opposite && other.Opposite == action.Name
		}) {
			t.Errorf("%q names %q as its opposite, which does not name it back", action.Name, action.Opposite)
		}
	}

	counts := map[string]int{"total": len(operations.Operations)}
	previous := ""

	for i := range operations.Operations {
		operation := &operations.Operations[i]
		counts[operation.Status]++

		if operation.ID <= previous {
			t.Errorf("%s is listed twice or out of order", operation.ID)
		}

		previous = operation.ID

		if operation.Command != "" {
			if err := words.checkPath(operation.Command, false); err != nil {
				t.Errorf("%s: %v", operation.ID, err)
			}
		}

		if operation.Group != "" && !groups[operation.Group] {
			t.Errorf("%s is in the unknown group %q", operation.ID, operation.Group)
		}
	}

	for status, want := range operations.Counts {
		if counts[status] != want {
			t.Errorf("counts.%s = %d, the operations say %d", status, want, counts[status])
		}
	}
}

// policyTree builds a tree from command paths. Every group is made as the
// standard asks, and every command names get_deployment.
func policyTree(paths ...string) *cobra.Command {
	help := func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
	root := &cobra.Command{Use: "musher", Args: meta.GroupArgs, RunE: help}
	root.AddGroup(
		&cobra.Group{ID: groupProject, Title: "Project:"},
		&cobra.Group{ID: groupRun, Title: "Run:"},
		&cobra.Group{ID: groupMachine, Title: "This machine:"},
	)

	for _, path := range paths {
		parent := root

		for word := range strings.FieldsSeq(path) {
			next := childNamed(parent, word)
			if next == nil {
				next = &cobra.Command{Use: word, Args: meta.GroupArgs, RunE: help, Annotations: meta.Calls("get_deployment")}
				parent.AddCommand(next)
			}

			parent = next
		}
	}

	for _, cmd := range root.Commands() {
		cmd.GroupID = groupRun
	}

	return root
}

func childNamed(parent *cobra.Command, name string) *cobra.Command {
	for _, child := range parent.Commands() {
		if child.Name() == name {
			return child
		}
	}

	return nil
}

// TestCommandPolicyRejects proves that the policy refuses what it exists to
// refuse. Each tree breaks one rule and must give exactly one violation.
func TestCommandPolicyRejects(t *testing.T) {
	t.Parallel()

	words, _ := loadPolicy(t)
	operations := &coverage{Operations: []coverageOperation{
		{ID: "get_deployment", Status: statusMapped, Command: "deployment get"},
		{ID: "delete_deployment", Status: statusPlanned, Command: "deployment delete"},
		{ID: "change_password", Status: statusExcluded},
	}}

	tests := []struct {
		name   string
		path   string
		change func(leaf *cobra.Command)
		want   string // empty: the command is accepted
	}{
		{name: "standard verb", path: "deployment get"},
		{name: "nested noun", path: "deployment release list"},
		{name: "domain verb", path: "deployment restart"},
		{name: "view", path: "deployment logs"},
		{name: "root shortcut", path: "status"},
		{name: "show", path: "deployment show", want: `"show" is banned; use get`},
		{name: "ls", path: "deployment ls", want: `"ls" is banned; use list`},
		{name: "teammate", path: "teammate list", want: `"teammate" is banned; use agent`},
		{name: "plural noun", path: "deployments list", want: `"deployments" is plural; use "deployment"`},
		{name: "three nouns", path: "deployment release replica list", want: "more than two nouns"},
		{name: "wrong parent", path: "replica release list", want: `noun "release" may not stand under "replica"`},
		{name: "two verbs", path: "deployment restart cancel", want: `"restart" is a verb, so nothing may follow it`},
		{name: "verb first", path: "list deployment", want: `"list" is neither a registered noun`},
		{name: "ends in a noun", path: "deployment release", want: "a command needs a verb"},
		{name: "unregistered noun", path: "gizmo list", want: `"gizmo" is neither a registered noun`},
		{name: "unregistered verb", path: "deployment frobnicate", want: `"frobnicate" is not in the vocabulary`},
		{name: "API's verb", path: "deployment edit", want: `use "update"`},
		{name: "domain verb elsewhere", path: "replica rollback", want: `"rollback" is not registered for "replica"`},
		{name: "camel case", path: "deployment rollBack", want: "is not kebab-case"},
		{
			name: "alias", path: "deployment get", want: `has the alias "read"`,
			change: func(leaf *cobra.Command) { leaf.Aliases = []string{"read"} },
		},
		{
			name: "deprecated copy", path: "deployment get", want: "hidden or deprecated",
			change: func(leaf *cobra.Command) { leaf.Deprecated = "use another" },
		},
		{
			name: "hidden", path: "deployment get", want: "hidden or deprecated",
			change: func(leaf *cobra.Command) { leaf.Hidden = true },
		},
		{
			name: "two arguments", path: "deployment get", want: "takes 2 positional arguments",
			change: func(leaf *cobra.Command) { leaf.Use = "get <name> <release>" },
		},
		{
			name: "help group", path: "status", want: `is under the help group "Project", not "Run"`,
			change: func(leaf *cobra.Command) { leaf.GroupID = groupProject },
		},
		{
			name: "unmapped operation", path: "deployment get", want: `calls "make_coffee", which coverage.json does not list`,
			change: func(leaf *cobra.Command) { leaf.Annotations = meta.Calls("make_coffee") },
		},
		{
			name: "excluded operation", path: "deployment get", want: `calls "change_password", which coverage.json excludes`,
			change: func(leaf *cobra.Command) { leaf.Annotations = meta.Calls("change_password") },
		},
		{
			name: "operation still planned", path: "deployment delete", want: "still marks planned",
			change: func(leaf *cobra.Command) { leaf.Annotations = meta.Calls("delete_deployment") },
		},
		{
			name: "no operations named", path: "deployment get", want: "does not name the API operations",
			change: func(leaf *cobra.Command) { leaf.Annotations = nil },
		},
		{
			name: "group that cannot run", path: "deployment get", want: "exits 0 for an unknown subcommand",
			change: func(leaf *cobra.Command) { leaf.Parent().RunE, leaf.Parent().Args = nil, nil },
		},
		{
			name: "group that takes anything", path: "deployment get", want: "does not exit 64",
			change: func(leaf *cobra.Command) { leaf.Parent().Args = cobra.ArbitraryArgs },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := policyTree(tt.path)

			if tt.change != nil {
				leaf := root
				for word := range strings.FieldsSeq(tt.path) {
					leaf = childNamed(leaf, word)
				}

				tt.change(leaf)
			}

			got := treeViolations(words, operations, root)

			if tt.want == "" {
				if len(got) != 0 {
					t.Errorf("violations = %q, want none", got)
				}

				return
			}

			// A bad word in a group is reported for the group and for what it holds.
			if len(got) == 0 || slices.ContainsFunc(got, func(s string) bool { return !strings.Contains(s, tt.want) }) {
				t.Errorf("violations = %q, want only %q", got, tt.want)
			}
		})
	}
}

// TestCommandPolicyRejectsStaleRegistries covers what the files promise and the
// tree lacks.
func TestCommandPolicyRejectsStaleRegistries(t *testing.T) {
	t.Parallel()

	words := &vocabulary{Nouns: []vocabularyNoun{{Name: "deployment", Status: statusPlanned}, {Name: "volume", Status: statusActive}}}
	operations := &coverage{Operations: []coverageOperation{
		{ID: "get_deployment", Status: statusMapped, Command: "deployment list"},
		{ID: "list_deployments", Status: statusMapped, Command: "deployment get"},
	}}

	got := strings.Join(registryViolations(words, operations, policyTree("deployment get")), "\n")

	for _, want := range []string{
		`get_deployment is mapped to "deployment list", which does not exist`,
		`list_deployments is mapped to "deployment get", which does not call it`,
		`noun "deployment" is planned, but used is true`,
		`noun "volume" is active, but used is false`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("violations lack %q:\n%s", want, got)
		}
	}
}

// TestMistypedCommandIsAUsageError runs each group of the real tree with a
// subcommand it lacks, with and without a flag, as a person would.
func TestMistypedCommandIsAUsageError(t *testing.T) {
	t.Setenv("MUSHER_CONFIG_HOME", t.TempDir())

	words, _ := loadPolicy(t)
	groups := [][]string{{}}

	walkPublic(words, newRootCmd(), func(cmd *cobra.Command) {
		if cmd.HasSubCommands() {
			groups = append(groups, strings.Fields(pathOf(cmd)))
		}
	})

	for _, group := range groups {
		for _, extra := range [][]string{{"no-such-command"}, {"no-such-command", "--no-such-flag"}} {
			args := slices.Concat(group, extra)

			t.Run(strings.Join(args, " "), func(t *testing.T) {
				code, message := runForExitCode(t, args)
				if code != clierrors.ExitUsage || !strings.Contains(message, "no-such-command") {
					t.Errorf("exit %d, %q; want %d and the unknown command named", code, message, clierrors.ExitUsage)
				}
			})
		}
	}
}

func TestMovedCommandsNameTheirNewForm(t *testing.T) {
	t.Setenv("MUSHER_CONFIG_HOME", t.TempDir())

	for old, replacement := range meta.MovedCommands {
		args := strings.Fields(old)[1:]

		for _, args := range [][]string{args, append(slices.Clone(args), "--limit", "5")} {
			t.Run(strings.Join(args, " "), func(t *testing.T) {
				code, message := runForExitCode(t, args)
				if code != clierrors.ExitUsage || !strings.Contains(message, "'"+replacement+"'") {
					t.Errorf("exit %d, %q; want %d and %q", code, message, clierrors.ExitUsage, replacement)
				}
			})
		}

		wantRuns(t, replacement)
	}
}

// wantRuns checks that a command line names a command that runs, and gives it only the
// arguments and flags that it takes.
func wantRuns(t *testing.T, line string) {
	t.Helper()

	cmd, rest, err := newRootCmd().Find(strings.Fields(line)[1:])
	if err == nil {
		err = cmd.ParseFlags(rest)
	}

	if err == nil {
		err = cmd.ValidateArgs(cmd.Flags().Args())
	}

	if err != nil || cmd.HasSubCommands() {
		t.Errorf("%q does not run: %v", line, err)
	}
}

// TestRemovedWorkNamesDeskWork types `musher work` as people did, with its arguments and
// its flags. Both editions have what replaced it.
func TestRemovedWorkNamesDeskWork(t *testing.T) {
	const list, get = "Use 'musher desk work list --local'", "Use 'musher desk work get <ref> --local'"

	for line, want := range map[string]string{
		"work":                                   list,
		"work list":                              list,
		"work list --desk support --watch --all": list,
		"--json work list":                       list,
		"work --desk support list":               list,
		"work get":                               get,
		"work get w-7k3f":                        get,
		"work get w-7k3f --desk support":         get,
		"work get --desk support w-7k3f --json":  get,
		"work take w-7k3f":                       list, // it never had one
	} {
		t.Run(line, func(t *testing.T) {
			t.Setenv("MUSHER_HOME", t.TempDir())

			full, message := runForExitCode(t, strings.Fields(line))
			slim, stdout, stderr := runSlim(t, strings.Fields(line)...)

			if full != clierrors.ExitUsage || slim != clierrors.ExitUsage || stdout != "" {
				t.Errorf("exit %d and %d, stdout %q; want %d and nothing", full, slim, stdout, clierrors.ExitUsage)
			}

			for _, said := range []string{message, stderr} {
				wantAll(t, said, "Unknown command 'work' for 'musher'", want)
			}
		})
	}
}

func runForExitCode(t *testing.T, args []string) (code int, message string) {
	t.Helper()

	out, _, stderr := testWriter(false, false)
	root := newRootCmdWithOutput(out)
	root.SetArgs(args)

	err := root.Execute()
	if err == nil {
		return clierrors.ExitSuccess, ""
	}

	return cli.HandleError(out, err), stderr.String()
}
