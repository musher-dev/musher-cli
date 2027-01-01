package agentaccess

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

const (
	accessPath = authtest.AgentsPath + "/mine/access-report"

	// accessSecret is a value that no output may hold.
	accessSecret = "not-to-be-said"

	accessText = `services:
  - system: github
    name: GitHub
    state: WORKING
    credential: GH_TOKEN
  - {system: linear, name: Linear, state: NOT_WORKING, problem: The key ended}
suggestions:
  - system: linear
    name: Linear
    resource: The Web project
    reason: To read the tickets
    impact: BLOCKED
    until: 2027-02-01T00:00:00Z
`
)

// accessPlatform takes access reports, or answers them with refused.
func accessPlatform(t *testing.T, status int, refused string) (fake *authtest.AgentPlatform, got *[]string) {
	t.Helper()

	fake = authtest.NewAgentPlatform(t)
	fake.SignIn(t)

	got = &[]string{}
	fake.Serves[accessPath] = func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPut {
			t.Errorf("%s, %v", r.Method, err)
		}

		*got = append(*got, string(body))

		if status != http.StatusOK {
			w.WriteHeader(status)
			fmt.Fprint(w, refused)

			return
		}

		fmt.Fprint(w, `{"reportedAt": "2027-01-01T10:00:00Z"}`)
	}

	return fake, got
}

func run(t *testing.T, fake *authtest.AgentPlatform, args ...string) (stdout, stderr string, err error) {
	t.Helper()

	person := fake.Person(t)
	stdout, err = clitest.ExecuteOnline(t, New(kit.Factory{Service: kit.SignedIn}), person, args...)

	person.Wait()

	return stdout, person.String(), err
}

func accessFileOf(t *testing.T, text string) string {
	t.Helper()

	file := filepath.Join(t.TempDir(), "access.yaml")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	return file
}

func TestAccessReportUpdate(t *testing.T) {
	fake, got := accessPlatform(t, http.StatusOK, "")
	file := accessFileOf(t, accessText)

	_, stderr, err := run(t, fake, "access-report", "update", "--file", file)
	if err != nil || !strings.Contains(stderr, "Musher has what this agent reaches: 2 services, and 1 suggestion") {
		t.Fatalf("%q, %v", stderr, err)
	}

	var sent struct {
		Services    []map[string]any `json:"services"`
		Suggestions []map[string]any `json:"suggestions"`
	}

	if len(*got) != 1 || json.Unmarshal([]byte((*got)[0]), &sent) != nil || len(sent.Services) != 2 || sent.Services[1]["problem"] != "The key ended" ||
		sent.Suggestions[0]["until"] != "2027-02-01T00:00:00Z" {
		t.Errorf("sent %q", *got)
	}

	stdout, _, err := run(t, fake, "access-report", "update", "--json", "--file", accessFileOf(t, `{"services": []}`))
	if err != nil || strings.TrimSpace(stdout) != `{"reportedAt":"2027-01-01T10:00:00Z","services":0,"suggestions":0}` || (*got)[1] != `{"services":[]}` {
		t.Errorf("%q, %v, sent %q", stdout, err, *got)
	}
}

// TestAnotherFileIsNotSent: a file that was named by mistake stays here, and nothing of it is
// repeated.
func TestAnotherFileIsNotSent(t *testing.T) {
	fake, got := accessPlatform(t, http.StatusOK, "")

	for name, test := range map[string]struct{ text, says string }{
		"settings":              {"KEY=" + accessSecret, "it is no object with services"},
		"a compose file":        {"services:\n  db: {environment: {PASSWORD: " + accessSecret + "}}\n", "services has to be a list"},
		"another member":        {"services: []\n" + accessSecret + ": 1\n", "beside services and suggestions"},
		"no services":           {"suggestions: []", "services has to be a list"},
		"suggestions, no list":  {"services: []\nsuggestions: " + accessSecret, "suggestions has to be a list"},
		"no YAML":               {"services: []\na: [" + accessSecret, "as YAML or JSON, so nothing was sent"},
		"a member that is null": {"services:", "services has to be a list"},
	} {
		t.Run(name, func(t *testing.T) {
			_, stderr, err := run(t, fake, "access-report", "update", "--file", accessFileOf(t, test.text))

			var refused *clierrors.CLIError
			if !clierrors.As(err, &refused) || refused.Code != clierrors.ExitInvalidSpec || !strings.Contains(refused.Message, test.says) {
				t.Fatalf("got %v", err)
			}

			if said := stderr + fmt.Sprintf("%+v", refused); strings.Contains(said, accessSecret) {
				t.Errorf("it repeats the file: %q", said)
			}
		})
	}

	if _, _, err := run(t, fake, "access-report", "update"); err == nil || !strings.Contains(err.Error(), "Say which file") {
		t.Errorf("without a file: %v", err)
	}

	if len(*got) != 0 {
		t.Errorf("sent %q", *got)
	}
}

func TestARefusedAccessReport(t *testing.T) {
	for name, test := range map[string]struct {
		status int
		body   string
		code   int
		detail string
		hint   string
	}{
		"an entry": {
			http.StatusUnprocessableEntity,
			`{"type": "https://api.musher.dev/errors/validation-error", "status": 422, "errors": [{"field": "body.services.1.problem", "pointer": "/services/1/problem", "message": "looks like a credential"}]}`,
			clierrors.ExitInvalidSpec, "access.yaml:6:56 /services/1/problem: looks like a credential", "replace it, since it was sent",
		},
		"a person":   {http.StatusForbidden, `{"type": "https://api.musher.dev/errors/forbidden", "status": 403}`, clierrors.ExitPermission, "", "Only the agent itself can report"},
		"turned off": {http.StatusNotFound, `{"type": "https://api.musher.dev/errors/not-found", "status": 404}`, clierrors.ExitNotFound, "", "may not be turned on"},
	} {
		t.Run(name, func(t *testing.T) {
			fake, got := accessPlatform(t, test.status, test.body)

			_, _, err := run(t, fake, "access-report", "update", "--file", accessFileOf(t, accessText))

			var refused *clierrors.CLIError
			if !clierrors.As(err, &refused) || refused.Code != test.code || !strings.Contains(refused.Hint, test.hint) ||
				!strings.Contains(refused.Message, "kept the one it had") {
				t.Fatalf("got %+v", refused)
			}

			if said := strings.Join(refused.Details, "\n"); !strings.HasSuffix(said, test.detail) || (test.detail == "") != (said == "") {
				t.Errorf("details %q, want %q", said, test.detail)
			}

			if len(*got) != 1 {
				t.Errorf("sent %d times", len(*got))
			}
		})
	}
}
