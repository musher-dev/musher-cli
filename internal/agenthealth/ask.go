package agenthealth

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/env"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/healthreport"
)

const (
	// askTimeout is how long one question to a harness may take.
	askTimeout = 10 * time.Second
	// mostOutput is the most that is read of one answer.
	mostOutput = 1 << 20
)

// errNotInstalled says that the harness is not on the PATH.
var errNotInstalled = errors.New("the harness is not on the PATH")

// question runs a harness with arguments and returns its stdout, whatever it exits with.
type question func(ctx context.Context, args ...string) ([]byte, error)

// versionOf asks a harness for its version. shape finds that in the answer.
func versionOf(ctx context.Context, ask question, shape *regexp.Regexp) (version string, ready Reading) {
	answer, err := ask(ctx, "--version")

	switch found := shape.FindSubmatch(answer); {
	case errors.Is(err, errNotInstalled):
		return "", bad(healthreport.ReasonNotInstalled)
	case err != nil:
		return "", bad(healthreport.ReasonNotAnswering)
	case found != nil:
		return string(found[1]), good
	default:
		return "", unknown
	}
}

// ask runs a harness itself and no shell. What it writes to stderr is dropped.
func ask(ctx context.Context, name string, added, args []string) ([]byte, error) {
	program, err := exec.LookPath(name)
	if err != nil {
		return nil, errNotInstalled
	}

	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()

	answer := &limitedBuffer{left: mostOutput}

	cmd := exec.CommandContext(ctx, program, args...) //nolint:gosec // G204: a harness, with arguments that its reader fixes
	cmd.Stdout = answer
	cmd.Env = environmentOf(os.Environ(), added)
	// Something it started could keep its stdout open after it was killed.
	cmd.WaitDelay = time.Second

	// The directory the reporter was started in may go, and a harness may not start
	// in one that is gone.
	if home, homeErr := os.UserHomeDir(); homeErr == nil {
		cmd.Dir = home
	}

	if err := cmd.Run(); err != nil {
		return answer.held.Bytes(), repoerrors.Errorf("run %s: %w", name, err)
	}

	return answer.held.Bytes(), nil
}

// keysOfMusher are the variables with a key that is for Musher alone.
var keysOfMusher = []string{env.APIKey, env.ChatKey}

// environmentOf is what a harness is given of this process's environment: all but the
// agent's Musher keys, which it has no use for, and what is added.
func environmentOf(own, added []string) []string {
	given := slices.DeleteFunc(slices.Clone(own), func(each string) bool {
		name, _, _ := strings.Cut(each, "=")

		return slices.Contains(keysOfMusher, name)
	})

	return append(given, added...)
}

// limitedBuffer holds up to so many bytes and refuses more. The buffer is a field
// of its own, because io.Copy would go past the limit through its ReadFrom.
type limitedBuffer struct {
	held bytes.Buffer
	left int
}

// Write implements io.Writer.
func (b *limitedBuffer) Write(data []byte) (int, error) {
	if len(data) > b.left {
		return 0, errors.New("it said more than expected")
	}

	b.left -= len(data)

	return b.held.Write(data) //nolint:wrapcheck // a buffer's write never fails
}
