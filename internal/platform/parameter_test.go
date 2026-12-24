package platform_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

func wantUsage(t *testing.T, err error, message string) {
	t.Helper()

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || cliErr.Code != clierrors.ExitUsage || !strings.Contains(cliErr.Message, message) {
		t.Errorf("err = %v, want a usage error with %q", err, message)
	}
}

func field(name, kind string, required bool, valueType any) client.DeployField {
	return client.DeployField{
		Name: name, Label: strings.ToUpper(name), Kind: kind, Required: required, Schema: map[string]any{"type": valueType},
	}
}

func TestParametersHaveTheTypesTheFormWants(t *testing.T) {
	t.Parallel()

	form := &client.DeployForm{Fields: []client.DeployField{
		field("title", client.FieldSubmitted, true, "string"),
		field("workers", client.FieldSubmitted, true, "integer"),
		field("open", client.FieldSubmitted, false, "boolean"),
		field("note", client.FieldSubmitted, false, []any{"string", "null"}),
		field("model", "CONNECTION", false, nil),
	}}

	got, err := platform.Parameters(form, map[string]string{
		"title": "5", "workers": "3", "open": "true", "note": "7", "unlisted": "x",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	if names := platform.UnlistedParameters(form, map[string]string{"zeta": "1", "title": "t", "alpha": "2"}); strings.Join(names, " ") != "alpha zeta" {
		t.Errorf("UnlistedParameters() = %v", names)
	}

	sent, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}

	if want := `{"note":"7","open":true,"title":"5","unlisted":"x","workers":3}`; string(sent) != want {
		t.Errorf("sent = %s, want %s", sent, want)
	}

	for name, given := range map[string]map[string]string{
		"not of the type":     {"title": "t", "workers": "many"},
		"not of the type\x00": {"title": "t", "workers": "3 4"},
		"is a connection":     {"title": "t", "workers": "3", "model": "mine"},
	} {
		_, err := platform.Parameters(form, given, nil)
		wantUsage(t, err, strings.TrimSuffix(name, "\x00"))
	}
}

func TestParametersAsksForWhatIsRequired(t *testing.T) {
	t.Parallel()

	secret := field("apiKey", client.FieldSubmitted, true, "string")
	secret.Sensitive = true

	form := &client.DeployForm{Fields: []client.DeployField{
		field("title", client.FieldSubmitted, true, "string"),
		secret,
		field("extra", client.FieldSubmitted, false, "string"),
	}}

	_, err := platform.Parameters(form, nil, nil)
	wantUsage(t, err, "needs a value for title, apiKey")

	_, err = platform.Parameters(form, nil, func(*client.DeployField) (string, error) { return "", nil })
	wantUsage(t, err, "needs a value for title, apiKey")

	var asked []string

	got, err := platform.Parameters(form, map[string]string{"title": "given"}, func(field *client.DeployField) (string, error) {
		asked = append(asked, field.Name)

		return "typed", nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if got["title"] != "given" || got["apiKey"] != "typed" || len(got) != 2 {
		t.Errorf("parameters = %v", got)
	}

	if len(asked) != 1 || asked[0] != "apiKey" {
		t.Errorf("asked = %v, want only what is missing", asked)
	}
}
