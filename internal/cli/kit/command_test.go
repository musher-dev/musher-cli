package kit

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// signedOut is a program that nobody is signed in to.
var signedOut = Factory{Service: func(context.Context) (*platform.Service, error) { return nil, clierrors.NotAuthenticated() }}

type widget struct {
	Name string `json:"name"`
	Size string `json:"size"`
}

// widgets lists what fetch returns. It is Local, so nobody has to be signed in.
func widgets(page *client.Page[widget]) *ListSpec[widget] {
	return &ListSpec[widget]{
		Use: "list", Local: true,
		Things: "widgets",
		Empty:  "No widgets yet.",
		Columns: []Column[widget]{
			{Title: "NAME", Value: func(w *widget) string { return w.Name }},
			{Title: "SIZE", Value: func(w *widget) string { return w.Size }},
		},
		Fetch: func(context.Context, *Call, platform.PageInput) (*client.Page[widget], error) { return page, nil },
	}
}

func TestListPrintsATable(t *testing.T) {
	t.Parallel()

	page := &client.Page[widget]{Data: []widget{{Name: "one", Size: "big"}, {Name: "another"}}}

	stdout, stderr, err := clitest.Execute(t, NewListCmd(signedOut, widgets(page)), false)
	if err != nil || stderr != "" {
		t.Fatalf("err = %v, stderr = %q", err, stderr)
	}

	if want := "NAME     SIZE\none      big\nanother  -\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestListSaysWhenItIsEmptyOrCutShort(t *testing.T) {
	t.Parallel()

	stdout, stderr, err := clitest.Execute(t, NewListCmd(signedOut, widgets(&client.Page[widget]{})), false)
	if err != nil || stdout != "" || !strings.Contains(stderr, "No widgets yet.") {
		t.Errorf("stdout = %q, stderr = %q, err = %v, want the hint on stderr", stdout, stderr, err)
	}

	cut := &client.Page[widget]{Data: []widget{{Name: "one"}}, Meta: client.PageMeta{HasMore: true, NextCursor: "abc"}}

	stdout, stderr, err = clitest.Execute(t, NewListCmd(signedOut, widgets(cut)), false)
	if err != nil || strings.Contains(stdout, "more") {
		t.Errorf("stdout = %q, err = %v, want only the table", stdout, err)
	}

	for _, want := range []string{"first 1 widgets", "--all", "--cursor abc"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want %q", stderr, want)
		}
	}
}

// TestListCutInTheMiddleHasNoCursor: a hint may not name an empty one.
func TestListCutInTheMiddleHasNoCursor(t *testing.T) {
	t.Parallel()

	cut := &client.Page[widget]{Data: []widget{{Name: "one"}}, Meta: client.PageMeta{HasMore: true}}

	_, stderr, err := clitest.Execute(t, NewListCmd(signedOut, widgets(cut)), false)
	if err != nil || !strings.Contains(stderr, "List them all with --all\n") || strings.Contains(stderr, "--cursor") {
		t.Errorf("stderr = %q, err = %v", stderr, err)
	}
}

func TestListWithATextOfItsOwn(t *testing.T) {
	t.Parallel()

	for _, written := range []bool{true, false} {
		spec := widgets(&client.Page[widget]{Data: []widget{{Name: "one"}}})
		spec.Text = func(_ context.Context, out *output.Writer) (bool, error) {
			out.Print("in words\n")

			return written, nil
		}

		stdout, _, err := clitest.Execute(t, NewListCmd(signedOut, spec), false)
		if err != nil || !strings.HasPrefix(stdout, "in words\n") || strings.Contains(stdout, "NAME") == written {
			t.Errorf("written = %t: stdout = %q, err = %v", written, stdout, err)
		}

		stdout, _, err = clitest.Execute(t, NewListCmd(signedOut, spec), true)
		if err != nil || strings.Contains(stdout, "in words") {
			t.Errorf("with --json: stdout = %q, err = %v", stdout, err)
		}
	}
}

func TestListJSONIsAnEnvelopeOnOneLine(t *testing.T) {
	t.Parallel()

	page := &client.Page[widget]{Data: []widget{{Name: "one"}}, Meta: client.PageMeta{HasMore: true, NextCursor: "abc"}}

	stdout, stderr, err := clitest.Execute(t, NewListCmd(signedOut, widgets(page)), true)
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
	cmd := NewListCmd(signedOut, spec)

	for _, flag := range []string{"limit", "all", "cursor"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Errorf("missing flag --%s", flag)
		}
	}

	_, _, err := clitest.Execute(t, cmd, false, "--limit", "0")
	clitest.ExitError(t, err, clierrors.ExitUsage)

	if NewListCmd(signedOut, widgets(&client.Page[widget]{})).Flags().Lookup("all") != nil {
		t.Error("a Local list offers --all, and it has no pages")
	}
}

func getWidget(fetched *Call) *cobra.Command {
	return NewGetCmd(signedOut, &GetSpec[widget]{
		Use: "get [name]", Local: true,
		Default: func(*output.Writer) (string, error) { return "here", nil },
		Fetch: func(_ context.Context, c *Call) (widget, error) {
			*fetched = *c

			return widget{Name: c.Name}, nil
		},
		Text: func(out *output.Writer, item widget) { out.Println("widget", item.Name) },
	})
}

func TestGet(t *testing.T) {
	t.Parallel()

	fetched := &Call{}

	stdout, _, err := clitest.Execute(t, getWidget(fetched), false, " one ")
	if err != nil || stdout != "widget one\n" || fetched.Name != "one" {
		t.Errorf("stdout = %q, name = %q, err = %v", stdout, fetched.Name, err)
	}

	stdout, _, err = clitest.Execute(t, getWidget(fetched), true)
	if err != nil || stdout != `{"name":"here","size":""}`+"\n" {
		t.Errorf("stdout = %q, err = %v, want the default as one object", stdout, err)
	}

	_, _, err = clitest.Execute(t, getWidget(fetched), false, "one", "two")
	if cliErr := clitest.ExitError(t, err, clierrors.ExitUsage); !strings.Contains(cliErr.Message, "at most one argument") {
		t.Errorf("message = %q", cliErr.Message)
	}
}

func deleteWidget(ran *bool) *cobra.Command {
	return NewActionCmd(signedOut, &ActionSpec[widget]{
		Use: "delete <name>", Local: true,
		Confirm: func(_ context.Context, c *Call) (Confirmation, error) {
			return Confirmation{Question: "Delete " + c.Name + "?"}, nil
		},
		Run: func(_ context.Context, c *Call) (widget, error) {
			*ran = true

			return widget{Name: c.Name}, nil
		},
		Text: func(out *output.Writer, done widget) { out.Success("Deleted %s", done.Name) },
	})
}

func TestActionNeedsConfirmation(t *testing.T) {
	t.Parallel()

	ran := false

	_, _, err := clitest.Execute(t, deleteWidget(&ran), false, "one")
	if cliErr := clitest.ExitError(t, err, clierrors.ExitConfirmation); !strings.Contains(cliErr.Hint, "--yes") || ran {
		t.Errorf("hint = %q, ran = %v, want nothing done and --yes named", cliErr.Hint, ran)
	}

	stdout, _, err := clitest.Execute(t, deleteWidget(&ran), true, "one", "--yes")
	if err != nil || !ran {
		t.Fatalf("err = %v, ran = %v", err, ran)
	}

	var done widget
	if err = json.Unmarshal([]byte(stdout), &done); err != nil || done.Name != "one" {
		t.Errorf("stdout = %q, want what was deleted", stdout)
	}

	_, _, err = clitest.Execute(t, deleteWidget(&ran), false)
	clitest.ExitError(t, err, clierrors.ExitUsage)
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

	question := Confirmation{Question: "Delete it?"}
	typed := Confirmation{Question: "Delete it?", TypeName: "api"}

	tests := []struct {
		name     string
		prompter scriptedPrompter
		asked    Confirmation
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

			clitest.ExitError(t, err, tt.code)
		})
	}
}

func TestWriteJSONLineRejectsUnencodableValues(t *testing.T) {
	t.Parallel()

	out, _, _ := clitest.Writer(false, true)

	if err := WriteJSONLine(out, make(chan int)); err == nil {
		t.Fatal("expected an encode error")
	}
}
