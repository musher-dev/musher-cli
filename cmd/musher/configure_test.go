package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// recorder is the part of a fake API that keeps what it is asked to change, and
// can refuse it.
type recorder struct {
	sent   []string
	refuse error
}

func (r *recorder) record(format string, args ...any) error {
	r.sent = append(r.sent, fmt.Sprintf(format, args...))

	return r.refuse
}

func (r *recorder) recorded() []string { return r.sent }

// changedAPI is a fake API that keeps what it is asked to change.
type changedAPI interface {
	platform.API
	recorded() []string
}

// acmeAPI is the organization that the fakes of a resource are in.
type acmeAPI struct{ platform.API }

func (acmeAPI) ListOrganizations(context.Context) ([]client.Organization, error) {
	return []client.Organization{{ID: "org-1", Handle: "acme", Name: "Acme"}}, nil
}

// wantChanges runs each command line and checks the one change it asks for.
func wantChanges[A changedAPI](t *testing.T, build func() A, cases map[string]string) {
	t.Helper()

	for args, want := range cases {
		t.Run(args, func(t *testing.T) {
			api := build()

			if _, _, err := runAgainst(t, api, strings.Fields(args)...); err != nil {
				t.Fatal(err)
			}

			if got := strings.Join(api.recorded(), "; "); got != want {
				t.Errorf("sent = %q, want %q", got, want)
			}
		})
	}
}

// wantRefusals runs each command line and checks that it fails with its code and
// changes nothing.
func wantRefusals[A changedAPI](t *testing.T, build func() A, cases map[string]int) {
	t.Helper()

	for args, code := range cases {
		t.Run(args, func(t *testing.T) {
			api := build()
			_, _, err := runAgainst(t, api, strings.Fields(args)...)
			exitError(t, err, code)

			if sent := api.recorded(); len(sent) != 0 {
				t.Errorf("sent = %q, want nothing", sent)
			}
		})
	}
}

func wantNone(t *testing.T, text string, parts ...string) {
	t.Helper()

	for _, part := range parts {
		if strings.Contains(text, part) {
			t.Errorf("text = %q, want no %q", text, part)
		}
	}
}
