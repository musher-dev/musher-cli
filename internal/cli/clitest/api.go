package clitest

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// Service answers what a command does its work with, as kit.Factory takes it. The
// kit's own tests use this package, so it cannot name the kit.
type Service = func(ctx context.Context) (*platform.Service, error)

// Runner runs a whole command line against a scripted API.
type Runner func(t *testing.T, api platform.API, args ...string) (stdout, stderr string, err error)

// Against is a Runner of the commands that build makes, which are the ones of the
// package under test.
func Against(build func(service Service) []*cobra.Command) Runner {
	return func(t *testing.T, api platform.API, args ...string) (stdout, stderr string, err error) {
		t.Helper()

		out, stdoutBuf, stderrBuf := Writer(false, slices.Contains(args, "--json"))

		root := &cobra.Command{Use: "musher", SilenceErrors: true, SilenceUsage: true}
		root.PersistentFlags().Bool("json", false, "")
		// The program's own root also answers a flag it does not know with a usage error.
		root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return clierrors.UsageFailure(err.Error(), "") })
		root.AddCommand(build(func(context.Context) (*platform.Service, error) {
			return platform.New(api, platform.Scope{}), nil
		})...)
		root.SetArgs(args)

		err = root.ExecuteContext(out.WithContext(t.Context()))

		return stdoutBuf.String(), stderrBuf.String(), err
	}
}

// Recorder is the part of a fake API that keeps what it is asked to change, and
// can refuse it.
type Recorder struct {
	// Refuse is how a change fails.
	Refuse error

	sent []string
}

// Record keeps a change. The fake then answers Refuse.
func (r *Recorder) Record(format string, args ...any) {
	r.sent = append(r.sent, fmt.Sprintf(format, args...))
}

// Recorded are the changes that were asked for.
func (r *Recorder) Recorded() []string { return r.sent }

// ChangedAPI is a fake API that keeps what it is asked to change.
type ChangedAPI interface {
	platform.API
	Recorded() []string
}

// Acme is the organization that the fakes of a resource are in.
type Acme struct{ platform.API }

// ListOrganizations is Acme alone.
func (Acme) ListOrganizations(context.Context) ([]client.Organization, error) {
	return []client.Organization{{ID: "org-1", Handle: "acme", Name: "Acme"}}, nil
}

// WantChanges runs each command line and checks the one change it asks for.
func WantChanges[A ChangedAPI](t *testing.T, run Runner, build func() A, cases map[string]string) {
	t.Helper()

	for args, want := range cases {
		t.Run(args, func(t *testing.T) {
			api := build()

			if _, _, err := run(t, api, strings.Fields(args)...); err != nil {
				t.Fatal(err)
			}

			if got := strings.Join(api.Recorded(), "; "); got != want {
				t.Errorf("sent = %q, want %q", got, want)
			}
		})
	}
}

// WantRefusals runs each command line and checks that it fails with its code and
// changes nothing.
func WantRefusals[A ChangedAPI](t *testing.T, run Runner, build func() A, cases map[string]int) {
	t.Helper()

	for args, code := range cases {
		t.Run(args, func(t *testing.T) {
			api := build()
			_, _, err := run(t, api, strings.Fields(args)...)
			WantExit(t, err, code, "")

			if sent := api.Recorded(); len(sent) != 0 {
				t.Errorf("sent = %q, want nothing", sent)
			}
		})
	}
}

// WantNone checks that a text has no part.
func WantNone(t *testing.T, text string, parts ...string) {
	t.Helper()

	for _, part := range parts {
		if strings.Contains(text, part) {
			t.Errorf("text = %q, want no %q", text, part)
		}
	}
}
