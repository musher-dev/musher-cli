package client

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestAgentDeployRequests holds each call of deploying an agent to the request it sends.
func TestAgentDeployRequests(t *testing.T) {
	t.Parallel()

	var sent string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = strings.TrimSpace(fmt.Sprintf("%s %s %s", r.Method, r.URL.RequestURI(), body))

		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{}`)
	}))
	defer server.Close()

	api := New(server.URL, "key")

	for want, call := range map[string]func() (any, error){
		`POST /v1/organizations/o/agents {"displayName":"Scout","title":"Plans"}`: func() (any, error) {
			return api.AddAgent(t.Context(), "o", AddAgentInput{DisplayName: "Scout", Title: "Plans"})
		},
		`POST /v1/organizations/o/agents/a/spec:import {"document":"a: 1\n"}`: func() (any, error) {
			return api.ImportAgentSpec(t.Context(), "o", "a", "a: 1\n")
		},
		"GET /v1/organizations/o/features":                       func() (any, error) { return api.GetOrganizationFeatures(t.Context(), "o") },
		"GET /v1/organizations/o/hosted-agents/a/service-tokens": func() (any, error) { return api.ListAgentKeys(t.Context(), "o", "a") },
		`POST /v1/organizations/o/hosted-agents/a/service-tokens {"environmentVariable":"GH_TOKEN","value":"v","service":"github"}`: func() (any, error) {
			return api.AddAgentKey(t.Context(), "o", "a", StartingKey{EnvironmentVariable: "GH_TOKEN", Value: "v", Service: "github"})
		},
		`PUT /v1/organizations/o/hosted-agents/a/service-tokens/k {"value":"v"}`: func() (any, error) {
			return api.ReplaceAgentKey(t.Context(), "o", "a", "k", "v")
		},
		"GET /v1/organizations/o/agents/a/setup": func() (any, error) { return api.GetAgentSetup(t.Context(), "o", "a") },
	} {
		if _, err := call(); err != nil || sent != want {
			t.Errorf("sent %q, %v, want %q", sent, err, want)
		}
	}
}
