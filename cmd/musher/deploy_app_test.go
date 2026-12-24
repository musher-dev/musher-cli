package main

import (
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

func wantExit(t *testing.T, err error, code int, message string) {
	t.Helper()

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) {
		t.Fatalf("err = %v, want a CLIError", err)
	}

	if cliErr.Code != code || !strings.Contains(cliErr.Message, message) {
		t.Errorf("err = %d %q, want %d and %q", cliErr.Code, cliErr.Message, code, message)
	}
}

func TestParseParams(t *testing.T) {
	t.Parallel()

	given, err := parseParams([]string{"adminEmail=a@example.com", "query=a=b"})
	if err != nil || given["adminEmail"] != "a@example.com" || given["query"] != "a=b" {
		t.Errorf("parseParams() = %v, %v", given, err)
	}

	_, err = parseParams([]string{"hunter2"})
	wantExit(t, err, clierrors.ExitUsage, "Invalid --param")

	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("err = %v repeats what was typed, which can be a secret", err)
	}
}

func TestCostLines(t *testing.T) {
	t.Parallel()

	cost := &client.ListingCost{
		HourlyRate: "0.072000", EstimatedMonthlyRate: "52.56", Currency: "usd", Complete: true, RateStatus: "FINAL",
		Nodes: []client.NodeCost{{Node: "app"}, {Node: "store", External: true}, {Node: "worker"}},
	}

	lines := strings.Join(costLines(cost), "\n")
	if !strings.Contains(lines, "app, worker") || !strings.Contains(lines, "about 52.56 USD a month") {
		t.Errorf("lines = %s", lines)
	}

	cost.Complete = false

	lines = strings.Join(costLines(cost), "\n")
	if !strings.Contains(lines, "at least 52.56 USD") {
		t.Errorf("lines = %s", lines)
	}

	lines = strings.Join(costLines(nil), "\n")
	if !strings.Contains(lines, "could not be read") {
		t.Errorf("lines = %s", lines)
	}
}

func TestExecuteDeployOfAnApp(t *testing.T) {
	t.Parallel()

	out, stdout, _ := testWriter(false, false)
	input := &workflow.DeployInput{Name: "api", App: &workflow.AppInput{ListingID: "listing-1", Name: "n8n"}}

	if err := executeDeploy(t.Context(), out, settledAPI(), input, watchOptions()); err != nil {
		t.Fatal(err)
	}

	if stdout.String() != "https://api.acme.dev\n" {
		t.Errorf("stdout = %q", stdout.String())
	}

	api := settledAPI()
	api.existing = &client.Deployment{Metadata: client.DeploymentMetadata{ID: "dep-0", Name: "api"}}

	err := executeDeploy(t.Context(), out, api, input, watchOptions())
	wantExit(t, err, clierrors.ExitConflict, `A deployment named "api" exists already`)
}

func TestDeployAppRefusesABadCommandLine(t *testing.T) {
	t.Setenv("MUSHER_API_KEY", "")
	t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")

	for _, args := range [][]string{
		{"deploy", "--listing", "n8n", "--image", "ghcr.io/acme/api:v1"},
		{"deploy", "--listing", "n8n", "--env", "KEY=VALUE"},
		{"deploy", "--listing", "n8n", "--param", "novalue"},
		{"deploy", "--param", "a=b"},
		{"deploy", "--param-file", "a=b"},
		{"deploy", "--revision", "2"},
		{"deploy", "--blueprint", "shop", "--revision", "-1"},
		{"deploy", "--blueprint", "shop", "--listing", "n8n"},
		{"deploy", "--blueprint", "shop", "--size", "small"},
		{"deploy", "--blueprint", "shop", "--param", "a=b", "--param-file", "a=c"},
	} {
		_, _, err := executeCmd(t, args...)
		wantExit(t, err, clierrors.ExitUsage, "")
	}
}
