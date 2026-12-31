package harness_test

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/project"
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

	root := &node{}
	testutil.LoadSpecification(t, "agent").Decode(t, "agent.schema.json", root)

	fields := fieldsOf(t, root, root, "")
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

// TestWhatARoleStandsInFor: a field about the agent's role that gives way to another is listed.
func TestWhatARoleStandsInFor(t *testing.T) {
	t.Parallel()

	const (
		expertise = "spec.profile.expertise"
		title     = "spec.profile.title"
		position  = "The agent is told the title of its position at the desk instead"
	)

	filled := &project.Desk{
		Slug: "platform", Name: "Platform", Purpose: "CI.",
		Position: &project.Position{Key: "head", Title: "Head of Platform"},
	}

	for name, given := range map[string]struct {
		fields []string
		desk   *project.Desk
		want   []harness.Field
	}{
		"a title":                  {[]string{title}, nil, nil},
		"both":                     {[]string{expertise, title}, nil, []harness.Field{{Name: title, Reason: "The agent is told its expertise instead"}}},
		"a position and expertise": {[]string{expertise}, filled, []harness.Field{{Name: expertise, Reason: position}}},
		"a position and both":      {[]string{expertise, title}, filled, []harness.Field{{Name: expertise, Reason: position}, {Name: title, Reason: position}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			agent := &project.Agent{Slug: "atlas", DisplayName: "Atlas", Fields: given.fields}
			for _, field := range given.fields {
				if field == title {
					agent.Title = "Builds CI"
				} else {
					agent.Expertise = "Site reliability engineering"
				}
			}

			made, err := plan(t, agent, given.desk)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(made.NoEffect, given.want) {
				t.Errorf("no effect = %+v, want %+v", made.NoEffect, given.want)
			}
		})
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
