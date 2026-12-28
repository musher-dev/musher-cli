package kit

import (
	"errors"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// fakeValuePrompter types an answer.
type fakeValuePrompter struct {
	answer string
	failed error
	hidden bool
}

func (*fakeValuePrompter) CanPrompt() bool { return true }

func (f *fakeValuePrompter) Input(string, string) (string, error) { return f.answer, f.failed }

func (f *fakeValuePrompter) Password(string) (string, error) {
	f.hidden = true

	return f.answer, f.failed
}

func TestAskForAValue(t *testing.T) {
	prompter := &fakeValuePrompter{answer: "x y"}

	value, err := (&ValueSource{What: "The password"}).Read(prompter)
	if err != nil || value != "x y" || prompter.hidden {
		t.Errorf("read() = %q, %v, hidden %v", value, err, prompter.hidden)
	}

	value, err = (&ValueSource{What: "The password", Secret: true}).Read(prompter)
	if err != nil || value != "x y" || !prompter.hidden {
		t.Errorf("read() = %q, %v, hidden %v", value, err, prompter.hidden)
	}

	prompter.answer = " "
	_, err = (&ValueSource{What: "The password", Secret: true}).Read(prompter)
	clitest.ExitError(t, err, clierrors.ExitUsage)

	prompter.failed = errors.New("no terminal")
	_, err = (&ValueSource{What: "The password", Secret: true}).Read(prompter)
	clitest.ExitError(t, err, clierrors.ExitGeneral)
}

func TestShowValue(t *testing.T) {
	for value, want := range map[client.JSON]string{`"a b"`: "a b", "5432": "5432", `{"a":1}`: `{"a":1}`} {
		if got := ShowValue(value); got != want {
			t.Errorf("showValue(%s) = %q, want %q", value, got, want)
		}
	}

	for value, want := range map[client.JSON]bool{`"5432"`: true, `"true"`: true, `"eu"`: false, "5432": false, `"[1]"`: false} {
		if got := LooksLikeJSON(value); got != want {
			t.Errorf("looksLikeJSON(%s) = %v, want %v", value, got, want)
		}
	}
}
