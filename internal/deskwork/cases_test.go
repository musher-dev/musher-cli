package deskwork_test

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

// The worklist cases and schema are the specification's, read from the desk
// release that contracts/vendor/specifications/vendored.json pins.
const (
	casesFile  = "conformance/behavior.json"
	schemaFile = "interfaces/desk-work.schema.json"
)

type behaviorCase struct {
	ID        string `json:"id"`
	Suite     string `json:"suite"`
	Operation string `json:"operation"`
	Input     struct {
		Worklist   json.RawMessage              `json:"worklist"`
		Steps      []map[string]json.RawMessage `json:"steps"`
		NotAllowed []struct {
			Role   deskwork.Role `json:"role"`
			Action string        `json:"action"`
		} `json:"notAllowed"`
	} `json:"input"`
	Expect map[string]json.RawMessage `json:"expect"`
}

func TestSpecificationCases(t *testing.T) {
	t.Parallel()

	schema := worklistSchema(t)

	for _, each := range readCases(t) {
		if each.Suite != "worklist" {
			continue
		}

		t.Run(each.ID, func(t *testing.T) {
			t.Parallel()

			var observed any

			switch each.Operation {
			case "apply":
				observed = applyCase(t, schema, &each)
			case "accept":
				observed = map[string]any{"wellFormed": wellFormed(t, schema, each.Input.Worklist) == ""}
			default:
				t.Fatalf("unknown operation %q", each.Operation)
			}

			got := plain(t, observed)

			for pointer, want := range each.Expect {
				if value := at(got, pointer); !reflect.DeepEqual(value, plain(t, want)) {
					t.Errorf("%s =\n%s\nwant\n%s", pointer, asJSON(t, value), asJSON(t, plain(t, want)))
				}
			}
		})
	}
}

// deskRelease is the vendored release of the desk specification.
func deskRelease(t *testing.T) *testutil.SpecRelease {
	t.Helper()

	for _, release := range testutil.LoadSpecReleases(t) {
		if release.Family() == "desk" {
			return release
		}
	}

	t.Fatal("no desk release is vendored")

	return nil
}

func readCases(t *testing.T) []behaviorCase {
	t.Helper()

	var cases []behaviorCase

	deskRelease(t).Decode(t, casesFile, &cases)

	if len(cases) == 0 {
		t.Fatal("no cases")
	}

	return cases
}

type stepResult struct {
	Status    string        `json:"status"`
	Ref       string        `json:"ref,omitempty"`
	OverLimit bool          `json:"overLimit,omitempty"`
	Code      deskwork.Code `json:"code,omitempty"`
}

type stepChange struct {
	Ref   string         `json:"ref"`
	Actor deskwork.Actor `json:"actor"`
	At    time.Time      `json:"at"`
}

func applyCase(t *testing.T, schema *jsonschema.Schema, each *behaviorCase) any {
	t.Helper()

	var list deskwork.Worklist
	if err := json.Unmarshal(each.Input.Worklist, &list); err != nil {
		t.Fatal(err)
	}

	store := seed(t, &list)

	var now time.Time

	service := deskwork.New(store, deskwork.Mint{Now: func() time.Time { return now }})
	if len(each.Input.NotAllowed) == 0 {
		service.AllowEveryRole()
	}

	results, changes := []stepResult{}, []stepChange{}

	for _, step := range each.Input.Steps {
		var (
			name  string
			ref   string
			actor deskwork.Actor
		)

		take(t, step, "action", &name)
		take(t, step, "actor", &actor)
		take(t, step, "at", &now)

		if given, has := step["ref"]; has {
			if err := json.Unmarshal(given, &ref); err != nil {
				t.Fatal(err)
			}
		}

		caller := deskwork.Caller{Actor: actor}
		if actor.Role == deskwork.RoleWorker {
			caller.Item = ref
		}

		before := logged(t, service, list.Desk)

		action, err := deskwork.ParseAction(name, []byte(asJSON(t, step)))

		var result *deskwork.Result
		if err == nil {
			result, err = service.Apply(t.Context(), list.Desk, caller, action)
		}

		if err != nil {
			code := deskwork.CodeOf(err)
			if code == "" {
				t.Fatalf("%s failed, and did not refuse: %v", name, err)
			}

			results = append(results, stepResult{Status: "REFUSED", Code: code})
		} else {
			overLimit := name == "take" && result.OverLimit()
			results = append(results, stepResult{Status: "DONE", Ref: result.Item.Ref, OverLimit: overLimit})
		}

		after := logged(t, service, list.Desk)
		for i := len(before); i < len(after); i++ {
			done := &after[i]
			changes = append(changes, stepChange{Ref: done.Ref, Actor: done.Actor, At: done.At})
		}
	}

	left, err := service.List(t.Context(), list.Desk, 0)
	if err != nil {
		t.Fatal(err)
	}

	if problem := wellFormed(t, schema, []byte(asJSON(t, left.Worklist))); problem != "" {
		t.Errorf("the worklist is not well formed: %s", problem)
	}

	return map[string]any{"results": results, "worklist": left.Worklist, "changes": changes}
}

// take moves one key out of a step, which leaves the action's own.
func take(t *testing.T, step map[string]json.RawMessage, key string, into any) {
	t.Helper()

	if err := json.Unmarshal(step[key], into); err != nil {
		t.Fatalf("the step's %s: %v", key, err)
	}

	delete(step, key)
}

// seed makes a store that holds a worklist, with an empty log.
func seed(t *testing.T, list *deskwork.Worklist) *sqlitestore.Store {
	t.Helper()

	store, err := sqlitestore.Open(t.Context(), filepath.Join(t.TempDir(), "worklists.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	err = store.Write(t.Context(), list.Desk, func(writer deskwork.Writer) error {
		// The store lists what closed last first, so close in the other order.
		for i := range slices.Backward(list.Items) {
			item := &list.Items[i]

			if insertErr := writer.Insert(t.Context(), item, deskwork.Place{Position: deskwork.PositionTop}); insertErr != nil {
				return insertErr //nolint:wrapcheck // the test shows it
			}

			if saveErr := writer.Save(t.Context(), item); saveErr != nil {
				return saveErr //nolint:wrapcheck // the test shows it
			}
		}

		if list.Limit == 0 {
			return nil
		}

		return writer.SetLimit(t.Context(), list.Limit)
	})
	if err != nil {
		t.Fatal(err)
	}

	return store
}

// logged is the log of a whole worklist, oldest first.
func logged(t *testing.T, service *deskwork.Service, desk string) []deskwork.Operation {
	t.Helper()

	list, err := service.List(t.Context(), desk, 0)
	if err != nil {
		t.Fatal(err)
	}

	var all []deskwork.Operation

	for i := range list.Items {
		record, err := service.Get(t.Context(), desk, list.Items[i].Ref)
		if err != nil {
			t.Fatal(err)
		}

		all = append(all, record.History...)
	}

	// UUIDv7s sort by when they were made.
	slices.SortFunc(all, func(a, b deskwork.Operation) int { return strings.Compare(a.ID, b.ID) })

	return all
}

func worklistSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()

	var document any

	deskRelease(t).Decode(t, schemaFile, &document)

	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()

	if err := compiler.AddResource(schemaFile, document); err != nil {
		t.Fatal(err)
	}

	schema, err := compiler.Compile(schemaFile)
	if err != nil {
		t.Fatal(err)
	}

	return schema
}

// wellFormed says what is wrong with a worklist by the schema and DESK-LIST-001,
// or nothing.
func wellFormed(t *testing.T, schema *jsonschema.Schema, document []byte) string {
	t.Helper()

	value, err := jsonschema.UnmarshalJSON(strings.NewReader(string(document)))
	if err != nil {
		t.Fatal(err)
	}

	if err := schema.Validate(value); err != nil {
		return err.Error()
	}

	var list deskwork.Worklist
	if err := json.Unmarshal(document, &list); err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	repeated := func(parts ...string) bool {
		key := strings.Join(parts, "\x00")
		defer func() { seen[key] = true }()

		return seen[key]
	}

	var closed *deskwork.Item

	for i := range list.Items {
		item := &list.Items[i]

		switch {
		case item.IsOpen() && closed != nil:
			return item.Ref + " is open and below a closed item"
		case !item.IsOpen() && closed != nil && item.ClosedAt.After(*closed.ClosedAt):
			return item.Ref + " closed after the item above it"
		case !item.IsOpen():
			closed = item
		}

		if repeated("id", item.ID) || repeated("ref", item.Ref) ||
			item.Source != nil && repeated("source", item.Source.System, item.Source.ExternalID) {
			return item.Ref + " repeats another item"
		}

		for j := range item.Checks {
			if repeated("check", item.Ref, item.Checks[j].ID) {
				return item.Ref + " has two checks with one id"
			}
		}

		for j := range item.Blocks {
			block := &item.Blocks[j]
			other := slices.ContainsFunc(list.Items, func(other deskwork.Item) bool {
				return other.Ref == block.Item && other.Ref != item.Ref
			})

			if repeated("block", item.Ref, block.ID) || block.Item != "" && !other {
				return item.Ref + " has a block that repeats, or waits for no item"
			}
		}
	}

	return ""
}

// plain is a value as JSON has it.
func plain(t *testing.T, value any) any {
	t.Helper()

	var decoded any
	if err := json.Unmarshal([]byte(asJSON(t, value)), &decoded); err != nil {
		t.Fatal(err)
	}

	return decoded
}

func asJSON(t *testing.T, value any) string {
	t.Helper()

	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	return string(encoded)
}

// at follows a JSON pointer, and is nil where it leads nowhere.
func at(value any, pointer string) any {
	for _, part := range strings.Split(pointer, "/")[1:] {
		switch holder := value.(type) {
		case map[string]any:
			value = holder[part]
		case []any:
			index, err := strconv.Atoi(part)
			if err != nil || index >= len(holder) {
				return nil
			}

			value = holder[index]
		default:
			return nil
		}
	}

	return value
}
