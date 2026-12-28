package testutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"testing"
)

// LinkedPackage is a package that a program links.
type LinkedPackage struct {
	ImportPath string   `json:"ImportPath"`
	Dir        string   `json:"Dir"`
	GoFiles    []string `json:"GoFiles"`
}

// LinkedPackages asks the go command what cmd/musher links when it is built with tags,
// for Linux. That follows build constraints and other people's packages too.
func LinkedPackages(t *testing.T, tags string) []LinkedPackage {
	t.Helper()

	list := exec.CommandContext(t.Context(), "go", "list", "-deps", "-tags", tags, //nolint:gosec // a test names the tags
		"-json=ImportPath,Dir,GoFiles", "github.com/musher-dev/musher-cli/cmd/musher")

	list.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")

	stderr := &bytes.Buffer{}
	list.Stderr = stderr

	stdout, err := list.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}

	var linked []LinkedPackage

	for decoder := json.NewDecoder(bytes.NewReader(stdout)); ; {
		var pkg LinkedPackage
		if err := decoder.Decode(&pkg); errors.Is(err, io.EOF) {
			return linked
		} else if err != nil {
			t.Fatal(err)
		}

		linked = append(linked, pkg)
	}
}
