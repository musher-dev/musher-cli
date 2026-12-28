package workflow

import (
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/deployspec"
)

func TestLooksSecret(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		key, value string
		want       bool
	}{
		{"API_KEY", "x", true},
		{"stripe_secret", "x", true},
		{"DB_PASSWORD", "x", true},
		{"GITHUB_TOKEN", "x", true},
		{"SECRET_KEY_BASE", "x", true},
		{"SMTP_PASS", "x", true},
		{"DATABASE_URL", "postgres://app:hunter2@db/app", true},
		{"SIGNER", "-----BEGIN PRIVATE KEY-----\nabc", true},
		{"DATABASE_URL", "postgres://db/app", false},
		{"DATABASE_URL", "postgres://app@db/app", false},
		{"API_KEY", "", false},
		{"NEXT_PUBLIC_API_KEY", "x", false},
		{"STRIPE_PUBLISHABLE_KEY", "x", false},
		{"AWS_ACCESS_KEY_ID", "x", false},
		{"SECRET_KEY_ID", "x", false},
		{"TOKEN_LIMIT", "4096", false},
		{"PWD", "/app", false},
		{"LOG_LEVEL", "debug", false},
	} {
		if got := looksSecret(test.key, test.value); got != test.want {
			t.Errorf("looksSecret(%q, %q) = %t, want %t", test.key, test.value, got, test.want)
		}
	}
}

// TestConvertAppKeepsSecretsOutOfTheDocuments holds both halves of it: the value
// is in no file and in no message, and a deploy that is given it can pass it on.
func TestConvertAppKeepsSecretsOutOfTheDocuments(t *testing.T) {
	t.Parallel()

	const value = "sk-live-0123456789"

	app := &deployspec.App{
		Metadata: deployspec.AppMetadata{Name: "api"},
		Spec: deployspec.AppSpec{Workload: deployspec.AppWorkload{
			Image: "ghcr.io/acme/api:v1.0.0", Env: map[string]string{"API_KEY": value, "LOG_LEVEL": "debug"},
			Endpoints: map[string]deployspec.AppEndpoint{"http": {TargetPort: 8080}},
		}},
	}
	app.ApplyDefaults()

	converted, err := ConvertApp(app)
	if err != nil {
		t.Fatal(err)
	}

	for _, file := range converted.Files {
		if strings.Contains(string(file.Content), value) {
			t.Errorf("%s holds the secret:\n%s", file.Path, file.Content)
		}
	}

	lost := strings.Join(converted.Lost, "\n")
	if !strings.Contains(lost, "musher deploy --env API_KEY=VALUE") || strings.Contains(lost, value) || strings.Contains(lost, "LOG_LEVEL") {
		t.Errorf("lost = %q, want how to give API_KEY, and nothing about LOG_LEVEL", lost)
	}

	written := writeProject(t, converted)

	plan, err := planProject(&DeployInput{
		Name: "api", Env: map[string]string{"API_KEY": value}, Project: &ProjectInput{Project: written},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := plan.parameters["envApiKey"]; got != value {
		t.Errorf("parameters = %v, want the value under envApiKey", plan.parameters)
	}

	inputs := object(plan.components[0].document, fieldSpec, fieldContract, fieldInputs)
	if object(inputs, "envApiKey")["sensitive"] != true || object(inputs, "envLogLevel")["sensitive"] == true {
		t.Errorf("inputs = %v, want only envApiKey to be sensitive", inputs)
	}
}
