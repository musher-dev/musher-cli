package project

import (
	"encoding/json"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/testutil"
	"github.com/musher-dev/musher-cli/internal/testutil/projecttest"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

func deployInput() *workflow.DeployInput {
	return &workflow.DeployInput{
		Name:      "api",
		Image:     "ghcr.io/acme/api:v1.4.2",
		Kind:      "SERVICE",
		Endpoints: map[string]workflow.DeployEndpoint{"http": {TargetPort: 8080}},
		Replicas:  1,
	}
}

func watchOptions() workflow.DeployOptions {
	return workflow.DeployOptions{
		Watch:         true,
		Timeout:       time.Minute,
		DisableStream: true,
	}
}

// TestDeployStdoutIsDataOnly is the output contract.
//
// stdout is the answer and nothing else: exactly one line, and in JSON mode
// exactly one object, so `musher deploy --json | jq -e '.url'` and
// `musher deploy | xargs curl` both work without any post-processing.
func TestDeployStdoutIsDataOnly(t *testing.T) {
	t.Parallel()

	t.Run("json mode writes one object on one line", func(t *testing.T) {
		t.Parallel()

		out, stdout, stderr := clitest.Writer(false, true)

		if err := executeDeploy(t.Context(), out, projecttest.Settled(), deployInput(), watchOptions()); err != nil {
			t.Fatalf("executeDeploy() error = %v", err)
		}

		body := stdout.String()
		if strings.Count(body, "\n") != 1 {
			t.Fatalf("stdout = %q, want exactly one newline", body)
		}

		var payload map[string]any

		decoder := json.NewDecoder(strings.NewReader(body))
		if err := decoder.Decode(&payload); err != nil {
			t.Fatalf("stdout is not one JSON object: %v (%q)", err, body)
		}

		if _, err := decoder.Token(); err != io.EOF {
			t.Fatalf("stdout carried more than one JSON value: %q", body)
		}

		url, present := payload["url"]
		if !present {
			t.Error("url must always be present, so jq -e '.url' answers the question asked")
		}

		if url != "https://api.acme.dev" {
			t.Errorf("url = %v", url)
		}

		for _, key := range []string{
			"id", "name", "url", "outcome", "phase", "health", "readiness",
			"detached", "environment", "image", "replicas", "durationMs", "error",
		} {
			if _, ok := payload[key]; !ok {
				t.Errorf("payload is missing %q", key)
			}
		}

		if stderr.Len() != 0 {
			t.Errorf("stderr = %q, want silence in JSON mode", stderr.String())
		}
	})

	t.Run("tty mode writes only the URL", func(t *testing.T) {
		t.Parallel()

		out, stdout, stderr := clitest.Writer(true, false)

		if err := executeDeploy(t.Context(), out, projecttest.Settled(), deployInput(), watchOptions()); err != nil {
			t.Fatalf("executeDeploy() error = %v", err)
		}

		if stdout.String() != "https://api.acme.dev\n" {
			t.Errorf("stdout = %q, want just the URL", stdout.String())
		}

		if stderr.Len() == 0 {
			t.Error("the story belongs on stderr and must not be dropped")
		}
	})

	t.Run("a workload with no public endpoint writes nothing", func(t *testing.T) {
		t.Parallel()

		api := projecttest.Settled()
		api.Endpoints = nil

		out, stdout, _ := clitest.Writer(true, false)

		if err := executeDeploy(t.Context(), out, api, deployInput(), watchOptions()); err != nil {
			t.Fatalf("executeDeploy() error = %v", err)
		}

		if stdout.Len() != 0 {
			t.Errorf("stdout = %q, want nothing: a placeholder would poison a pipeline", stdout.String())
		}
	})

	t.Run("json mode reports a null url rather than omitting it", func(t *testing.T) {
		t.Parallel()

		api := projecttest.Settled()
		api.Endpoints = nil

		out, stdout, _ := clitest.Writer(false, true)

		if err := executeDeploy(t.Context(), out, api, deployInput(), watchOptions()); err != nil {
			t.Fatalf("executeDeploy() error = %v", err)
		}

		var payload map[string]any
		if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
			t.Fatalf("stdout is not JSON: %v", err)
		}

		value, present := payload["url"]
		if !present || value != nil {
			t.Errorf("url = %v (present=%v), want an explicit null", value, present)
		}
	})
}

func TestNonTTYHumanOutputIsTimestampedAndPlain(t *testing.T) {
	t.Parallel()

	out, _, stderr := clitest.Writer(false, false)

	if err := executeDeploy(t.Context(), out, projecttest.Settled(), deployInput(), watchOptions()); err != nil {
		t.Fatalf("executeDeploy() error = %v", err)
	}

	story := stderr.String()
	if strings.Contains(story, "\x1b[") {
		t.Errorf("stderr carries ANSI escapes in a non-TTY: %q", story)
	}

	if !strings.Contains(story, ":") {
		t.Errorf("stderr = %q, want timestamped lines", story)
	}
}

func TestExecuteDeployReportsAFailedDeployment(t *testing.T) {
	t.Parallel()

	api := projecttest.Settled()
	api.Phase = platform.PhaseFailed
	api.Readiness = platform.ReadinessNotReady
	api.Failure = &client.DeploymentError{
		Code:        "IMAGE_PULL_FAILED",
		Title:       "Could not pull the image",
		Detail:      "registry denied the request",
		Remediation: "Check the registry credentials",
		Origin:      client.OriginUser,
		IsRetryable: true,
	}

	out, stdout, _ := clitest.Writer(false, true)

	err := executeDeploy(t.Context(), out, api, deployInput(), watchOptions())
	if err == nil {
		t.Fatal("expected a failed deployment to be an error")
	}

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) {
		t.Fatalf("err = %T, want a *CLIError", err)
	}

	if cliErr.Code != clierrors.ExitDeployFailed {
		t.Errorf("exit code = %d, want %d", cliErr.Code, clierrors.ExitDeployFailed)
	}

	if cliErr.ErrorCode != "ERR-DEPLOY-IMAGE_PULL_FAILED" {
		t.Errorf("error code = %q", cliErr.ErrorCode)
	}

	if !strings.Contains(cliErr.Hint, "Check the registry credentials") {
		t.Errorf("hint = %q, want the server's remediation", cliErr.Hint)
	}

	if !strings.Contains(cliErr.Hint, "musher deploy api") {
		t.Errorf("hint = %q, want a retry command when RETRY is allowed", cliErr.Hint)
	}

	// The answer is still written, so --json callers always get an object.
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("stdout is not JSON: %v", err)
	}

	failure, ok := payload["error"].(map[string]any)
	if !ok || failure["origin"] != client.OriginUser {
		t.Errorf("error payload = %v", payload["error"])
	}
}

func TestDeployTimeoutIsNotADetach(t *testing.T) {
	t.Parallel()

	api := projecttest.Settled()
	api.Phase = platform.PhaseProvisioning
	api.Readiness = platform.ReadinessNotReady

	out, _, _ := clitest.Writer(false, true)

	opts := watchOptions()
	// A budget already spent: the first Settle call must time out.
	opts.Timeout = time.Nanosecond

	err := executeDeploy(t.Context(), out, api, deployInput(), opts)

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) {
		t.Fatalf("err = %v, want a *CLIError", err)
	}

	if cliErr.Code != clierrors.ExitTimeout {
		t.Errorf("exit code = %d, want ExitTimeout (%d)", cliErr.Code, clierrors.ExitTimeout)
	}
}

func TestExecuteDeployDetaches(t *testing.T) {
	t.Parallel()

	out, stdout, _ := clitest.Writer(false, true)

	opts := watchOptions()
	opts.Detach = true

	if err := executeDeploy(t.Context(), out, projecttest.Settled(), deployInput(), opts); err != nil {
		t.Fatalf("executeDeploy() error = %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("stdout is not JSON: %v", err)
	}

	if payload["detached"] != true {
		t.Errorf("detached = %v, want true", payload["detached"])
	}
}

func TestResolveDeployInputOfAnImage(t *testing.T) {
	t.Parallel()

	flags := &deployFlags{
		name: "api", image: "ghcr.io/acme/api:v2.0.0", port: 8080, replicas: 5, size: "small", environment: "staging",
		kind: "worker", envPairs: []string{"FROM_FLAG=1"},
	}

	input, err := resolveDeployInput(clitest.DiscardWriter(), nil, flags, config.Load())
	if err != nil {
		t.Fatalf("resolveDeployInput() error = %v", err)
	}

	want := &workflow.DeployInput{
		Name: "api", Image: "ghcr.io/acme/api:v2.0.0", Kind: "WORKER", Size: "small", Environment: "staging", Replicas: 5,
		Env: map[string]string{"FROM_FLAG": "1"}, Endpoints: map[string]workflow.DeployEndpoint{"http": {TargetPort: 8080}},
	}
	if !reflect.DeepEqual(input, want) {
		t.Errorf("input = %+v, want %+v", input, want)
	}

	flags.repository = "ghcr.io/acme/api"

	_, err = resolveDeployInput(clitest.DiscardWriter(), nil, flags, config.Load())
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "--repository")
}

func TestResolveDeployInputPositionalNameWins(t *testing.T) {
	t.Parallel()

	flags := &deployFlags{image: "ghcr.io/acme/api:v1", name: "flag-name"}

	input, err := resolveDeployInput(clitest.DiscardWriter(), []string{"positional"}, flags, config.Load())
	if err != nil {
		t.Fatalf("resolveDeployInput() error = %v", err)
	}

	if input.Name != "positional" {
		t.Errorf("name = %q, want the positional argument", input.Name)
	}
}

func TestResolveDeployInputNeedsSomething(t *testing.T) {
	t.Parallel()

	t.Run("no image and no project", func(t *testing.T) {
		t.Parallel()

		// The test binary runs in this directory, which has no project, so
		// discovery legitimately finds nothing here.
		_, err := resolveDeployInput(clitest.DiscardWriter(), nil, &deployFlags{}, config.Load())
		if err == nil {
			t.Fatal("expected a usage error")
		}
	})

	t.Run("no name anywhere", func(t *testing.T) {
		t.Parallel()

		_, err := resolveDeployInput(clitest.DiscardWriter(), nil, &deployFlags{image: "ghcr.io/acme/api:v1"}, config.Load())
		if err == nil {
			t.Fatal("expected a missing name to be a usage error")
		}
	})
}

func TestCollectEnv(t *testing.T) {
	t.Parallel()

	path := testutil.WriteFile(t, t.TempDir(), "env", "# a comment\n\nA=1\nB=\"two\"\nSHARED=file\n")

	env, err := collectEnv(&deployFlags{envFile: path, envPairs: []string{"SHARED=flag", "C=3"}})
	if err != nil {
		t.Fatalf("collectEnv() error = %v", err)
	}

	want := map[string]string{"A": "1", "B": "two", "SHARED": "flag", "C": "3"}
	for key, value := range want {
		if env[key] != value {
			t.Errorf("env[%q] = %q, want %q", key, env[key], value)
		}
	}
}

func TestCollectEnvRejectsBadInput(t *testing.T) {
	t.Parallel()

	t.Run("pair without an equals sign", func(t *testing.T) {
		t.Parallel()

		if _, err := collectEnv(&deployFlags{envPairs: []string{"NOPE"}}); err == nil {
			t.Fatal("expected an error")
		}
	})

	t.Run("file line without an equals sign", func(t *testing.T) {
		t.Parallel()

		path := testutil.WriteFile(t, t.TempDir(), "env", "GOOD=1\nBAD\n")

		if _, err := collectEnv(&deployFlags{envFile: path}); err == nil {
			t.Fatal("expected an error")
		}
	})

	t.Run("missing file", func(t *testing.T) {
		t.Parallel()

		if _, err := collectEnv(&deployFlags{envFile: "/nonexistent/env"}); err == nil {
			t.Fatal("expected an error")
		}
	})
}

func TestDeployOptionsWaitTarget(t *testing.T) {
	t.Parallel()

	cmd := NewDeploy()

	opts, err := deployOptions(cmd, &deployFlags{waitFor: "url", watch: true}, config.Load())
	if err != nil {
		t.Fatalf("deployOptions() error = %v", err)
	}

	if opts.WaitFor != platform.WaitURL {
		t.Errorf("waitFor = %v, want WaitURL", opts.WaitFor)
	}

	if opts.Timeout <= 0 {
		t.Errorf("timeout = %v, want the configured default", opts.Timeout)
	}

	if _, err := deployOptions(cmd, &deployFlags{waitFor: "whenever"}, config.Load()); err == nil {
		t.Fatal("expected an unknown --wait-for value to be rejected")
	}
}

func TestDeployOptionsDetachDisablesWatch(t *testing.T) {
	t.Parallel()

	cmd := NewDeploy()

	opts, err := deployOptions(cmd, &deployFlags{waitFor: "ready", watch: true, detach: true}, config.Load())
	if err != nil {
		t.Fatalf("deployOptions() error = %v", err)
	}

	if opts.Watch {
		t.Error("--detach must win over --watch")
	}
}

func TestConfirmDeploySkipsWhenNotInteractive(t *testing.T) {
	t.Parallel()

	out, _, _ := clitest.Writer(false, false)
	out.NoInput = true

	if err := confirmDeploy(out, deployInput(), false); err != nil {
		t.Fatalf("confirmDeploy() error = %v", err)
	}

	if err := confirmDeploy(out, deployInput(), true); err != nil {
		t.Fatalf("confirmDeploy(yes) error = %v", err)
	}
}

func TestEnvironmentLabelDefaults(t *testing.T) {
	t.Parallel()

	if environmentLabel("  ") != "(default)" {
		t.Errorf("environmentLabel(blank) = %q", environmentLabel("  "))
	}

	if environmentLabel("prod") != "prod" {
		t.Errorf("environmentLabel(prod) = %q", environmentLabel("prod"))
	}
}

func TestDeployCommandFlags(t *testing.T) {
	t.Parallel()

	cmd := NewDeploy()

	for _, name := range []string{
		"image", "port", "name", "env", "env-file", "replicas", "size",
		"environment", "kind", "detach", "watch", "timeout",
		"degraded-grace", "wait-for", "yes", "force",
	} {
		if cmd.Flags().Lookup(name) == nil {
			t.Errorf("missing flag --%s", name)
		}
	}

	for flag, short := range map[string]string{"env": "e", "yes": "y"} {
		if got := cmd.Flags().Lookup(flag).Shorthand; got != short {
			t.Errorf("--%s shorthand = %q, want %q", flag, got, short)
		}
	}
}
