package kit

import (
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

func TestParseParams(t *testing.T) {
	t.Parallel()

	given, err := parseParams([]string{"adminEmail=a@example.com", "query=a=b"})
	if err != nil || given["adminEmail"] != "a@example.com" || given["query"] != "a=b" {
		t.Errorf("parseParams() = %v, %v", given, err)
	}

	_, err = parseParams([]string{"hunter2"})
	clitest.WantExit(t, err, clierrors.ExitUsage, "Invalid --param")

	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("err = %v repeats what was typed, which can be a secret", err)
	}
}
