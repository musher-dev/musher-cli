package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// execute runs one command without the root, and returns what it wrote.
func execute(t *testing.T, cmd *cobra.Command, asJSON bool, args ...string) (stdout, stderr string, err error) {
	t.Helper()

	out, stdoutBuf, stderrBuf := testWriter(false, asJSON)

	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetArgs(args)
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetContext(out.WithContext(t.Context()))

	err = cmd.Execute()

	return stdoutBuf.String(), stderrBuf.String(), err
}

func exitError(t *testing.T, err error, code int) *clierrors.CLIError {
	t.Helper()

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || cliErr.Code != code {
		t.Fatalf("err = %v, want exit code %d", err, code)
	}

	return cliErr
}

type widget struct {
	Name string `json:"name"`
	Size string `json:"size"`
}

// widgets lists what fetch returns. It is Local, so nobody has to be signed in.
func widgets(page *client.Page[widget]) *listSpec[widget] {
	return &listSpec[widget]{
		Use: "list", Local: true,
		Things: "widgets",
		Empty:  "No widgets yet.",
		Columns: []column[widget]{
			{Title: "NAME", Value: func(w *widget) string { return w.Name }},
			{Title: "SIZE", Value: func(w *widget) string { return w.Size }},
		},
		Fetch: func(context.Context, *call, platform.PageInput) (*client.Page[widget], error) { return page, nil },
	}
}

func TestListPrintsATable(t *testing.T) {
	t.Parallel()

	page := &client.Page[widget]{Data: []widget{{Name: "one", Size: "big"}, {Name: "another"}}}

	stdout, stderr, err := execute(t, newListCmd(widgets(page)), false)
	if err != nil || stderr != "" {
		t.Fatalf("err = %v, stderr = %q", err, stderr)
	}

	if want := "NAME     SIZE\none      big\nanother  -\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestListSaysWhenItIsEmptyOrCutShort(t *testing.T) {
	t.Parallel()

	stdout, stderr, err := execute(t, newListCmd(widgets(&client.Page[widget]{})), false)
	if err != nil || stdout != "" || !strings.Contains(stderr, "No widgets yet.") {
		t.Errorf("stdout = %q, stderr = %q, err = %v, want the hint on stderr", stdout, stderr, err)
	}

	cut := &client.Page[widget]{Data: []widget{{Name: "one"}}, Meta: client.PageMeta{HasMore: true, NextCursor: "abc"}}

	stdout, stderr, err = execute(t, newListCmd(widgets(cut)), false)
	if err != nil || strings.Contains(stdout, "more") {
		t.Errorf("stdout = %q, err = %v, want only the table", stdout, err)
	}

	for _, want := range []string{"first 1 widgets", "--all", "--cursor abc"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want %q", stderr, want)
		}
	}
}

func TestListJSONIsAnEnvelopeOnOneLine(t *testing.T) {
	t.Parallel()

	page := &client.Page[widget]{Data: []widget{{Name: "one"}}, Meta: client.PageMeta{HasMore: true, NextCursor: "abc"}}

	stdout, stderr, err := execute(t, newListCmd(widgets(page)), true)
	if err != nil || stderr != "" {
		t.Fatalf("err = %v, stderr = %q", err, stderr)
	}

	want := `{"data":[{"name":"one","size":""}],"meta":{"hasMore":true,"nextCursor":"abc"}}` + "\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

// TestListPagingFlags drives a list that is not Local up to where it would sign
// in, so it checks the flags alone.
func TestListPagingFlags(t *testing.T) {
	t.Parallel()

	spec := widgets(&client.Page[widget]{})
	spec.Local = false
	cmd := newListCmd(spec)

	for _, flag := range []string{"limit", "all", "cursor"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Errorf("missing flag --%s", flag)
		}
	}

	_, _, err := execute(t, cmd, false, "--limit", "0")
	exitError(t, err, clierrors.ExitUsage)

	if newListCmd(widgets(&client.Page[widget]{})).Flags().Lookup("all") != nil {
		t.Error("a Local list offers --all, and it has no pages")
	}
}

func getWidget(fetched *call) *cobra.Command {
	return newGetCmd(&getSpec[widget]{
		Use: "get [name]", Local: true,
		Default: func(*output.Writer) (string, error) { return "here", nil },
		Fetch: func(_ context.Context, c *call) (widget, error) {
			*fetched = *c

			return widget{Name: c.Name}, nil
		},
		Text: func(out *output.Writer, item widget) { out.Println("widget", item.Name) },
	})
}

func TestGet(t *testing.T) {
	t.Parallel()

	fetched := &call{}

	stdout, _, err := execute(t, getWidget(fetched), false, " one ")
	if err != nil || stdout != "widget one\n" || fetched.Name != "one" {
		t.Errorf("stdout = %q, name = %q, err = %v", stdout, fetched.Name, err)
	}

	stdout, _, err = execute(t, getWidget(fetched), true)
	if err != nil || stdout != `{"name":"here","size":""}`+"\n" {
		t.Errorf("stdout = %q, err = %v, want the default as one object", stdout, err)
	}

	_, _, err = execute(t, getWidget(fetched), false, "one", "two")
	if cliErr := exitError(t, err, clierrors.ExitUsage); !strings.Contains(cliErr.Message, "at most one argument") {
		t.Errorf("message = %q", cliErr.Message)
	}
}

func deleteWidget(ran *bool) *cobra.Command {
	return newActionCmd(&actionSpec[widget]{
		Use: "delete <name>", Local: true,
		Confirm: func(_ context.Context, c *call) (confirmation, error) {
			return confirmation{Question: "Delete " + c.Name + "?"}, nil
		},
		Run: func(_ context.Context, c *call) (widget, error) {
			*ran = true

			return widget{Name: c.Name}, nil
		},
		Text: func(out *output.Writer, done widget) { out.Success("Deleted %s", done.Name) },
	})
}

func TestActionNeedsConfirmation(t *testing.T) {
	t.Parallel()

	ran := false

	_, _, err := execute(t, deleteWidget(&ran), false, "one")
	if cliErr := exitError(t, err, clierrors.ExitConfirmation); !strings.Contains(cliErr.Hint, "--yes") || ran {
		t.Errorf("hint = %q, ran = %v, want nothing done and --yes named", cliErr.Hint, ran)
	}

	stdout, _, err := execute(t, deleteWidget(&ran), true, "one", "--yes")
	if err != nil || !ran {
		t.Fatalf("err = %v, ran = %v", err, ran)
	}

	var done widget
	if err = json.Unmarshal([]byte(stdout), &done); err != nil || done.Name != "one" {
		t.Errorf("stdout = %q, want what was deleted", stdout)
	}

	_, _, err = execute(t, deleteWidget(&ran), false)
	exitError(t, err, clierrors.ExitUsage)
}

// scriptedPrompter answers with what a person would type.
type scriptedPrompter struct {
	terminal bool
	yes      bool
	typed    string
	err      error
}

func (s scriptedPrompter) CanPrompt() bool                      { return s.terminal }
func (s scriptedPrompter) Confirm(string, bool) (bool, error)   { return s.yes, s.err }
func (s scriptedPrompter) Input(string, string) (string, error) { return s.typed, s.err }

func TestConfirm(t *testing.T) {
	t.Parallel()

	question := confirmation{Question: "Delete it?"}
	typed := confirmation{Question: "Delete it?", TypeName: "api"}

	tests := []struct {
		name     string
		prompter scriptedPrompter
		asked    confirmation
		code     int
	}{
		{name: "yes", prompter: scriptedPrompter{terminal: true, yes: true}, asked: question},
		{name: "no", prompter: scriptedPrompter{terminal: true}, asked: question, code: clierrors.ExitConfirmation},
		{name: "nobody to ask", prompter: scriptedPrompter{yes: true}, asked: question, code: clierrors.ExitConfirmation},
		{name: "the name typed", prompter: scriptedPrompter{terminal: true, typed: " api "}, asked: typed},
		{
			name: "yes is not the name", prompter: scriptedPrompter{terminal: true, yes: true, typed: "yes"},
			asked: typed, code: clierrors.ExitConfirmation,
		},
		{
			name: "input ends", prompter: scriptedPrompter{terminal: true, err: clierrors.Errorf("eof")},
			asked: question, code: clierrors.ExitGeneral,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := confirm(tt.prompter, tt.asked)
			if tt.code == 0 {
				if err != nil {
					t.Fatalf("confirm() error = %v", err)
				}

				return
			}

			exitError(t, err, tt.code)
		})
	}
}

func TestWriteJSONLineRejectsUnencodableValues(t *testing.T) {
	t.Parallel()

	out, _, _ := testWriter(false, true)

	if err := writeJSONLine(out, make(chan int)); err == nil {
		t.Fatal("expected an encode error")
	}
}

// TestDeploymentFlagDefaultsToTheProject checks --deployment, which a command for
// something inside a deployment takes.
func TestDeploymentFlagDefaultsToTheProject(t *testing.T) {
	owner := ""
	build := func() *cobra.Command {
		return newGetCmd(&getSpec[widget]{
			Use: "get <name>", Local: true, OfDeployment: true,
			Fetch: func(_ context.Context, c *call) (widget, error) {
				owner = c.Deployment

				return widget{Name: c.Name}, nil
			},
			Text: func(*output.Writer, widget) {},
		})
	}

	inProject(t, map[string]string{})

	if _, _, err := execute(t, build(), false, "data"); err != nil || owner != "shop" {
		t.Errorf("deployment = %q, %v, want the project's", owner, err)
	}

	if _, _, err := execute(t, build(), false, "data", "--deployment", "api"); err != nil || owner != "api" {
		t.Errorf("deployment = %q, %v, want the flag's", owner, err)
	}

	t.Chdir(t.TempDir())

	_, _, err := execute(t, build(), false, "data")
	exitError(t, err, clierrors.ExitUsage)
}

func TestSignInStateSaysWhetherTheNextCommandWorks(t *testing.T) {
	t.Setenv("MUSHER_HOME", t.TempDir())
	t.Setenv("MUSHER_API_KEY", "")

	if state := signInStateOf(config.Load(), false); state.SignedIn || state.Stored || state.Profile != config.DefaultProfile {
		t.Errorf("state = %+v, want signed out", state)
	}

	t.Setenv("MUSHER_API_KEY", "key")

	if state := signInStateOf(config.Load(), false); !state.SignedIn || state.Stored {
		t.Errorf("state = %+v, want signed in by the variable", state)
	}
}

func TestDoctorAnswersWithJSON(t *testing.T) {
	t.Setenv("MUSHER_HOME", t.TempDir())
	t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")
	t.Setenv("MUSHER_API_KEY", "")

	stdout, stderr, err := execute(t, newDoctorCmd(), true)
	if err != nil || stderr != "" {
		t.Fatalf("err = %v, stderr = %q", err, stderr)
	}

	var report struct {
		Checks []struct{ Name, Status, Message string }
		Passed int
		Failed int
	}
	if err = json.Unmarshal([]byte(stdout), &report); err != nil || len(report.Checks) == 0 || report.Failed == 0 {
		t.Errorf("report = %+v, %v, want the checks, with the API unreachable", report, err)
	}
}
