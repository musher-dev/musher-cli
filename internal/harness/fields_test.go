package harness_test

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

// node is a part of a JSON Schema.
type node struct {
	Ref        string           `json:"$ref"`
	Properties map[string]*node `json:"properties"`
	Additional json.RawMessage  `json:"additionalProperties"`
	Defs       map[string]*node `json:"$defs"`
}

// fieldsOf lists the fields a schema has, as Agent.Fields writes them.
func fieldsOf(t *testing.T, root, at *node, path string) []string {
	t.Helper()

	if at.Ref != "" {
		at = root.Defs[strings.TrimPrefix(at.Ref, "#/$defs/")]
		if at == nil {
			t.Fatalf("%s: no such definition", path)
		}
	}

	members := maps.Clone(at.Properties)
	if len(at.Additional) > 0 && at.Additional[0] == '{' {
		named := &node{}
		if err := json.Unmarshal(at.Additional, named); err != nil {
			t.Fatal(err)
		}

		members = map[string]*node{"*": named}
	}

	if len(members) == 0 {
		return []string{path}
	}

	var fields []string
	for name, member := range members {
		fields = append(fields, fieldsOf(t, root, member, strings.TrimPrefix(path+"."+name, "."))...)
	}

	return fields
}

// Every field of the specification is accounted for, so the list a person sees of what
// had no effect is whole. A field that a later version adds fails here until somebody
// says what it does.
func TestEveryFieldIsAccountedFor(t *testing.T) {
	t.Parallel()

	var fields []string

	for _, release := range testutil.LoadSpecReleases(t) {
		if release.Family() == "agent" {
			root := &node{}
			release.Decode(t, "agent.schema.json", root)
			fields = fieldsOf(t, root, root, "")
		}
	}

	if len(fields) == 0 {
		t.Fatal("the agent schema has no fields")
	}

	used := map[string]bool{}

	for _, field := range fields {
		entry := harness.EffectOf(field)
		if entry == "" {
			t.Errorf("%s is not accounted for", field)
		}

		used[entry] = true
	}

	for _, entry := range slices.Sorted(maps.Keys(harness.Effects)) {
		if !used[entry] {
			t.Errorf("%s is no field of an agent document", entry)
		}
	}
}

func TestAnotherHarnessThanTheSpecs(t *testing.T) {
	t.Parallel()

	agent := load(t, "newcomer")
	agent.Harness = "Codex"
	agent.Fields = append(agent.Fields, "spec.parts.harness.name")

	made, err := plan(t, agent, nil)
	if err != nil {
		t.Fatal(err)
	}

	want := []harness.Field{{Name: "spec.parts.harness.name", Reason: "--harness names another"}}
	if !slices.Equal(made.NoEffect, want) {
		t.Errorf("no effect = %+v, want %+v", made.NoEffect, want)
	}
}
