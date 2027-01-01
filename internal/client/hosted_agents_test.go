package client

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestHostedAgentRequests holds each call to the request it sends.
func TestHostedAgentRequests(t *testing.T) {
	t.Parallel()

	var sent string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = strings.TrimSpace(fmt.Sprintf("%s %s %s", r.Method, r.URL.RequestURI(), body))

		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id": "a", "models": [{"name": "one", "default": true}], "privateModels": [{"name": "two"}], "templates": [{"slug": "t"}]}`)
	}))
	defer server.Close()

	api := New(server.URL, "key")
	from := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	for want, call := range map[string]func() (any, error){
		"GET /v1/organizations/o/hosted-agents/a": func() (any, error) { return api.GetHostedAgent(t.Context(), "o", "a") },
		`POST /v1/organizations/o/hosted-agents {"templateId":"t","name":"n","spendCapMicros":5}`: func() (any, error) {
			return api.CreateHostedAgent(t.Context(), "o", CreateHostedAgentInput{TemplateID: "t", Name: "n", SpendCapMicros: 5})
		},
		`PATCH /v1/organizations/o/hosted-agents/a {"model":"m"}`: func() (any, error) {
			return api.UpdateHostedAgent(t.Context(), "o", "a", UpdateHostedAgentInput{Model: "m"})
		},
		"DELETE /v1/organizations/o/hosted-agents/a": func() (any, error) { return api.DeleteHostedAgent(t.Context(), "o", "a") },
		"POST /v1/organizations/o/hosted-agents/a:stop": func() (any, error) {
			return api.ActOnHostedAgent(t.Context(), "o", "a", HostedAgentStop)
		},
		"GET /v1/organizations/o/hosted-agents/a/usage?from=2027-01-01T00%3A00%3A00Z&to=2027-01-01T01%3A00%3A00Z": func() (any, error) {
			return api.GetHostedAgentUsage(t.Context(), "o", "a", from, from.Add(time.Hour))
		},
		"GET /v1/organizations/o/hosted-agents/a/cost?from=2027-01-01T00%3A00%3A00Z&to=2027-01-01T01%3A00%3A00Z": func() (any, error) {
			return api.GetHostedAgentCost(t.Context(), "o", "a", from, from.Add(time.Hour))
		},
		"GET /v1/organizations/o/hosted-agent-templates": func() (any, error) { return api.ListHostedAgentTemplates(t.Context(), "o") },
		"GET /v1/hosted-agent-templates":                 func() (any, error) { return api.ListHostedAgentPrices(t.Context()) },
		"GET /v1/organizations/o/hosted-agent-models": func() (any, error) {
			models, err := api.ListHostedAgentModels(t.Context(), "o")
			if len(models) != 2 || models[1].Name != "two" {
				t.Errorf("models = %+v, want the organization's own last", models)
			}

			return models, err
		},
	} {
		if _, err := call(); err != nil {
			t.Errorf("%s: %v", want, err)
		}

		if sent != want {
			t.Errorf("sent %s, want %s", sent, want)
		}
	}
}
