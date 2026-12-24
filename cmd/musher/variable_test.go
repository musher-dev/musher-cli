package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// fakeVariables is an organization with two environments, a few variables, and
// deployments that took values from them.
type fakeVariables struct {
	*fakeEnvironments

	all []client.Variable
	// pinned is what each deployment runs with, by its name.
	pinned map[string]map[string]any
	// unread fails every read of what a deployment runs with.
	unread bool
}

func pin(id, version string) map[string]any {
	return map[string]any{"cloud.region": map[string]any{"identity": id, "version": version}}
}

func someVariables() *fakeVariables {
	return &fakeVariables{
		fakeEnvironments: someEnvironments(),
		all: []client.Variable{
			{
				ID: "var-1", Path: "cloud.region", EnvironmentAccess: "ALL", Description: "Where it runs",
				OrganizationValue: &client.VariableValue{ID: "val-1", Value: `"eu"`, Version: 2},
				Overrides:         []client.VariableOverride{{EnvironmentID: "env-2", ID: "own-2", Value: `"us"`, Version: 1}},
			},
			// The platform would send no value. Nothing may show it even if it did.
			{
				ID: "var-2", Path: "smtp.password", IsSensitive: true, EnvironmentAccess: "LISTED", EnvironmentIDs: []string{"env-1"},
				OrganizationValue: &client.VariableValue{ID: "val-2", Value: `"hunter2"`, Version: 1},
				Overrides:         []client.VariableOverride{{EnvironmentID: "env-1", ID: "own-3", Value: `"hunter3"`, Version: 1}},
			},
			{ID: "var-3", Path: "db.port", EnvironmentAccess: "ALL", OrganizationValue: &client.VariableValue{ID: "val-3", Value: "5432", Version: 1}},
		},
		pinned: map[string]map[string]any{
			"web": pin("val-1", "2"), "api": pin("val-1", "1"), "test": pin("own-2", "1"), "other": {}, "gone": pin("val-1", "1"),
		},
	}
}

func (f *fakeVariables) ListVariables(_ context.Context, _, search string, _ int, _ string) (*client.Page[client.Variable], error) {
	page := &client.Page[client.Variable]{}

	for index := range f.all {
		if strings.Contains(f.all[index].Path, strings.ToLower(search)) {
			page.Data = append(page.Data, f.all[index])
		}
	}

	return page, nil
}

func (f *fakeVariables) GetVariable(_ context.Context, _, id string) (*client.Variable, error) {
	for index := range f.all {
		if f.all[index].ID == id {
			return &f.all[index], nil
		}
	}

	return nil, &client.HTTPStatusError{Operation: "test", Status: 404}
}

func (f *fakeVariables) CreateVariable(_ context.Context, _ string, input *client.CreateVariableInput) (*client.Variable, error) {
	err := f.record("create %+v", *input)

	return &client.Variable{ID: "var-9", Path: input.Path, IsSensitive: input.IsSensitive}, err
}

func (f *fakeVariables) UpdateVariable(
	ctx context.Context, orgID, id string, input *client.UpdateVariableInput,
) (*client.Variable, error) {
	text := "update " + id + " value=" + string(input.Value)
	if input.Description != nil {
		text += " description=" + *input.Description
	}

	if input.IsSensitive {
		text += " secret"
	}

	if input.EnvironmentIDs != nil {
		text += " " + input.EnvironmentAccess + "=" + strings.Join(*input.EnvironmentIDs, ",")
	}

	if err := f.record("%s", text); err != nil {
		return nil, err
	}

	variable, err := f.GetVariable(ctx, orgID, id)
	if err == nil && input.Value != "" {
		variable.OrganizationValue.Version++
		variable.OrganizationValue.Value = input.Value
	}

	if input.Value == client.JSONNull {
		variable.OrganizationValue = nil
	}

	return variable, err
}

func (f *fakeVariables) SetVariableOverride(
	ctx context.Context, orgID, id, environmentID string, value client.JSON,
) (*client.Variable, error) {
	if err := f.record("set %s in %s to %s", id, environmentID, value); err != nil {
		return nil, err
	}

	return f.GetVariable(ctx, orgID, id)
}

func (f *fakeVariables) DeleteVariableOverride(_ context.Context, _, id, environmentID string) error {
	f.all[0].Overrides = nil

	return f.record("clear %s in %s", id, environmentID)
}

func (f *fakeVariables) DeleteVariable(_ context.Context, _, id string) error {
	return f.record("delete %s", id)
}

func (f *fakeVariables) ListDeployments(
	context.Context, string, client.DeploymentFilter, int, string,
) (*client.Page[client.Deployment], error) {
	page := &client.Page[client.Deployment]{}

	for name := range f.pinned {
		deployment := client.Deployment{Metadata: client.DeploymentMetadata{ID: name, Name: name}}
		deployment.Spec.EnvironmentID, deployment.Status.Phase = "env-1", platform.PhaseActive

		switch name {
		case "test":
			deployment.Spec.EnvironmentID = "env-2"
		case "gone":
			deployment.Status.Phase = platform.PhaseDeleted
		}

		page.Data = append(page.Data, deployment)
	}

	return page, nil
}

func (f *fakeVariables) GetResolution(_ context.Context, id string) (*client.DeploymentResolution, error) {
	switch {
	case f.unread:
		return nil, &client.HTTPStatusError{Operation: "test", Status: 403}
	case id == "other":
		return nil, &client.HTTPStatusError{Operation: "test", Status: 404}
	default:
		return &client.DeploymentResolution{Record: map[string]any{"variables": f.pinned[id]}}, nil
	}
}

func TestVariablesNeverShowASecret(t *testing.T) {
	for args, want := range map[string]string{
		"variable list":                                "(secret)",
		"variable list --json":                         `"isSecret":true,"hasValue":true,"value":null`,
		"variable get smtp.password":                   "Value in Production:  (secret)",
		"variable get smtp.password --json":            `"environmentValues":[{"environment":"Production","value":null}]`,
		"variable update smtp.password --json --clear": `"value":null`,
	} {
		t.Run(args, func(t *testing.T) {
			stdout, stderr, err := runAgainst(t, someVariables(), strings.Fields(args)...)
			if err != nil {
				t.Fatal(err)
			}

			wantAll(t, stdout, want)
			wantNone(t, stdout+stderr, "hunter")
		})
	}
}

func TestVariableRead(t *testing.T) {
	stdout, _, err := runAgainst(t, someVariables(), "variable", "list", "--search", "cloud")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, "PATH", "cloud.region  eu     Staging       all environments")
	wantNone(t, stdout, "db.port")

	stdout, _, err = runAgainst(t, someVariables(), "variable", "get", "cloud.region")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, "Value:", "eu", "Value in Staging:", "us", "Where it runs")
}

func TestVariableChanges(t *testing.T) {
	file := filepath.Join(t.TempDir(), "value")
	if err := os.WriteFile(file, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	const created = "create {Path:a.b Value:%s Overrides:[] IsSensitive:%s Description: EnvironmentAccess: EnvironmentIDs:[]}"

	wantChanges(t, someVariables, map[string]string{
		"variable create a.b --value 80":                       strings.NewReplacer("Value:%s", `Value:"80"`, "Sensitive:%s", "Sensitive:false").Replace(created),
		"variable create a.b --value 80 --type json":           strings.NewReplacer("Value:%s", `Value:80`, "Sensitive:%s", "Sensitive:false").Replace(created),
		"variable create a.b --secret --value-file " + file:    strings.NewReplacer("Value:%s", `Value:"s3cret"`, "Sensitive:%s", "Sensitive:true").Replace(created),
		"variable create a.b --value x --environment staging":  `create {Path:a.b Value: Overrides:[{EnvironmentID:env-2 Value:"x"}] IsSensitive:false Description: EnvironmentAccess: EnvironmentIDs:[]}`,
		"variable create a.b --value x --available-in staging": `create {Path:a.b Value:"x" Overrides:[] IsSensitive:false Description: EnvironmentAccess:LISTED EnvironmentIDs:[env-2]}`,

		"variable update cloud.region --value asia": `update var-1 value="asia"`,
		// A number stays a number.
		"variable update db.port --value 5433":                               "update var-3 value=5433",
		"variable update db.port --value 5433 --type text":                   `update var-3 value="5433"`,
		"variable update cloud.region --secret":                              "update var-1 value= secret",
		"variable update cloud.region --description Region":                  "update var-1 value= description=Region",
		"variable update cloud.region --available-in staging,production":     "update var-1 value= LISTED=env-2,env-1",
		"variable update smtp.password --available-in all":                   "update var-2 value= ALL=",
		"variable update cloud.region --clear":                               "update var-1 value=null",
		"variable update cloud.region --environment production --value asia": `set var-1 in env-1 to "asia"`,
		"variable update cloud.region --environment staging --clear":         "clear var-1 in env-2",
		"variable update smtp.password --value-file " + file:                 `update var-2 value="s3cret"`,
		"variable delete cloud.region --yes":                                 "delete var-1",
	})
}

func TestVariableRefusals(t *testing.T) {
	wantRefusals(t, someVariables, map[string]int{
		"variable create a.b --secret --value x":                        clierrors.ExitUsage,
		"variable create a.b --secret":                                  clierrors.ExitUsage,
		"variable create A.b --value x":                                 clierrors.ExitUsage,
		"variable create a.b --value {bad --type json":                  clierrors.ExitUsage,
		"variable create a.b --value null --type json":                  clierrors.ExitUsage,
		"variable create a.b --value x --type yaml":                     clierrors.ExitUsage,
		"variable create a.b --value x --value-file y":                  clierrors.ExitUsage,
		"variable create a.b --value-file /no/such/file":                clierrors.ExitUsage,
		"variable create a.b --value x --available-in nowhere":          clierrors.ExitNotFound,
		"variable create a.b --value x --environment nowhere":           clierrors.ExitNotFound,
		"variable update smtp.password --value x":                       clierrors.ExitUsage,
		"variable update cloud.region --value x --secret":               clierrors.ExitUsage,
		"variable update cloud.region":                                  clierrors.ExitUsage,
		"variable update cloud.region --value x --clear":                clierrors.ExitUsage,
		"variable update db.port --value big":                           clierrors.ExitUsage,
		"variable update cloud.region --environment staging --secret":   clierrors.ExitUsage,
		"variable update cloud.region --environment production --clear": clierrors.ExitConflict,
		"variable update cloud.region --environment nowhere --value x":  clierrors.ExitNotFound,
		"variable update no.such --value x":                             clierrors.ExitNotFound,
		"variable delete cloud.region":                                  clierrors.ExitConfirmation,
		"variable delete no.such --yes":                                 clierrors.ExitNotFound,
		"variable get region":                                           clierrors.ExitNotFound,
	})
}

func TestVariableUpdateSaysWhatNeedsARefresh(t *testing.T) {
	// web and api read the changed value. test has one of its own.
	_, stderr, err := runAgainst(t, someVariables(), "variable", "update", "cloud.region", "--value", "asia")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stderr, "musher deployment update api --refresh variables", "musher deployment update web --refresh variables")
	wantNone(t, stderr, "update test", "update gone")

	stdout, _, err := runAgainst(t, someVariables(), "variable", "update", "cloud.region", "--value", "asia", "--json")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, `"path":"cloud.region"`, `"needsRefresh":["api","web"],"withoutValue":[]`)

	_, stderr, err = runAgainst(t, someVariables(), "variable", "update", "cloud.region", "--clear")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stderr, "There is no value for api, web any more")

	_, stderr, err = runAgainst(t, someVariables(), "variable", "update", "db.port", "--value", "1")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stderr, "No deployment runs with an older value")

	// The change is made, whether or not what reads it can be told.
	api := someVariables()
	api.unread = true

	stdout, _, err = runAgainst(t, api, "variable", "update", "cloud.region", "--value", "asia", "--json")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, `"needsRefresh":null`)
}

func TestVariableDeletionQuestion(t *testing.T) {
	_, _, err := runAgainst(t, someVariables(), "variable", "delete", "cloud.region")
	wantAll(t, exitError(t, err, clierrors.ExitConfirmation).Message,
		"cloud.region and its values for Staging", "Read by api, test, web")

	_, _, err = runAgainst(t, someVariables(), "variable", "delete", "db.port")
	wantAll(t, exitError(t, err, clierrors.ExitConfirmation).Message, "No deployment reads it")

	api := someVariables()
	api.unread = true

	_, _, err = runAgainst(t, api, "variable", "delete", "db.port")
	wantAll(t, exitError(t, err, clierrors.ExitConfirmation).Message, "could not tell")
}

func TestVariableThatExists(t *testing.T) {
	api := someVariables()
	api.refuse = &client.HTTPStatusError{
		Operation: "test", Status: 409, Problem: &client.Problem{Type: "/errors/" + client.SlugResourceConflict},
	}

	_, _, err := runAgainst(t, api, "variable", "create", "db.port", "--value", "1")
	wantAll(t, exitError(t, err, clierrors.ExitConflict).Hint, "musher variable update db.port")
}

// fakeValuePrompter types an answer.
type fakeValuePrompter struct {
	answer string
	failed error
	hidden bool
}

func (*fakeValuePrompter) CanPrompt() bool { return true }

func (f *fakeValuePrompter) Input(string, string) (string, error) { return f.answer, f.failed }

func (f *fakeValuePrompter) Password(string) (string, error) {
	f.hidden = true

	return f.answer, f.failed
}

func TestAskForAValue(t *testing.T) {
	prompter := &fakeValuePrompter{answer: "x y"}

	value, err := (&valueSource{What: "The password"}).read(prompter)
	if err != nil || value != "x y" || prompter.hidden {
		t.Errorf("read() = %q, %v, hidden %v", value, err, prompter.hidden)
	}

	value, err = (&valueSource{What: "The password", Secret: true}).read(prompter)
	if err != nil || value != "x y" || !prompter.hidden {
		t.Errorf("read() = %q, %v, hidden %v", value, err, prompter.hidden)
	}

	prompter.answer = " "
	_, err = (&valueSource{What: "The password", Secret: true}).read(prompter)
	exitError(t, err, clierrors.ExitUsage)

	prompter.failed = errors.New("no terminal")
	_, err = (&valueSource{What: "The password", Secret: true}).read(prompter)
	exitError(t, err, clierrors.ExitGeneral)
}

func TestShowValue(t *testing.T) {
	for value, want := range map[client.JSON]string{`"a b"`: "a b", "5432": "5432", `{"a":1}`: `{"a":1}`} {
		if got := showValue(value); got != want {
			t.Errorf("showValue(%s) = %q, want %q", value, got, want)
		}
	}

	for value, want := range map[client.JSON]bool{`"5432"`: true, `"true"`: true, `"eu"`: false, "5432": false, `"[1]"`: false} {
		if got := looksLikeJSON(value); got != want {
			t.Errorf("looksLikeJSON(%s) = %v, want %v", value, got, want)
		}
	}

	if got := cellOf("first\nsecond"); got != "first..." {
		t.Errorf("cellOf() = %q", got)
	}

	if got := cellOf(strings.Repeat("x", cellWidth+1)); got != strings.Repeat("x", cellWidth)+"..." {
		t.Errorf("cellOf() = %q", got)
	}
}
