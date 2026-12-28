package source

import (
	"errors"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/document"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/project"
)

func TestValidateFailureKeepsAnUnexpectedCause(t *testing.T) {
	t.Parallel()

	cause := errors.New("disk on fire")

	var failure *clierrors.CLIError
	if err := ValidateFailure(cause); !clierrors.As(err, &failure) || failure.Code != clierrors.ExitGeneral || !errors.Is(err, cause) {
		t.Errorf("the failure is %v", err)
	}
}

// TestProblemIsOneSafeLine checks that a file's name or keys cannot write
// control codes, or a second line, to a terminal or a CI log.
func TestProblemIsOneSafeLine(t *testing.T) {
	t.Parallel()

	line := Problem(&project.Diagnostic{
		Code: "ERR_X", Severity: document.SeverityError, Pointer: "/a\x1b[2J", Message: "bad\nline", File: "a\r.yaml", Line: 2,
	})

	if strings.ContainsAny(line, "\x1b\r\n") {
		t.Errorf("unsafe: %q", line)
	}

	if want := `"a\r.yaml":2: error: "bad\nline" [ERR_X "/a\x1b[2J"]`; line != want {
		t.Errorf("got %s, want %s", line, want)
	}
}

func TestInvalidDocumentsCountsBoth(t *testing.T) {
	t.Parallel()

	report := &project.Report{
		Documents:  []project.Result{{Status: project.StatusInvalid}, {Status: project.StatusValid}},
		Incomplete: []string{"a/.musher", "b/.musher"},
	}

	if got, want := InvalidDocuments(report), "1 of 2 documents are invalid, and 2 projects have no config.yaml"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
