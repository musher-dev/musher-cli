package document_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/document"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

// TestPackMatchesItsPin proves offline that the archive is the pinned release's
// asset, byte for byte, and that it is the release it is pinned as, here and in
// .repo/dependencies.toml.
func TestPackMatchesItsPin(t *testing.T) {
	t.Parallel()

	pack := testutil.LoadSpecPack(t)

	sum := sha256.Sum256(pack.Bytes)
	if got := hex.EncodeToString(sum[:]); got != pack.Archive.SHA256 {
		t.Errorf("%s has sha256 %s, the pin says %s", pack.Archive.Path, got, pack.Archive.SHA256)
	}

	var record struct {
		Version string `json:"version"`
		Tag     string `json:"tag"`
		Commit  string `json:"commit"`
	}

	if err := json.Unmarshal(pack.Files["release.json"], &record); err != nil {
		t.Fatal(err)
	}

	if record.Version != pack.Version || record.Tag != pack.Tag || record.Commit != pack.Commit {
		t.Errorf("%s is %+v, the pin says %s %s", pack.Archive.Path, record, pack.Tag, pack.Commit)
	}

	declared, err := os.ReadFile(filepath.Join("..", "..", ".repo", "dependencies.toml"))
	if err != nil {
		t.Fatal(err)
	}

	entry := "repository = \"specifications\"\noutput = \"pack\"\nversion = \"" + pack.Version + "\"\n"
	if !strings.Contains(string(declared), entry) {
		t.Errorf(".repo/dependencies.toml does not declare the pack at %s", pack.Version)
	}

	archives, err := filepath.Glob(filepath.Join(testutil.SpecVendorDir(), "*.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}

	if len(archives) != 1 {
		t.Errorf("%v are vendored, and one pack is pinned", archives)
	}
}

// TestSchemasAreThePacks holds each schema in the binary to the pack, and the
// schemas there are to the families this package checks.
func TestSchemasAreThePacks(t *testing.T) {
	t.Parallel()

	var want []string

	for _, family := range document.Families() {
		name := string(family) + ".schema.json"
		want = append(want, filepath.Join("schemas", name))

		schema, err := os.ReadFile(filepath.Join("schemas", name))
		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(schema, testutil.LoadSpecification(t, string(family)).Files[name]) {
			t.Errorf("%s is not the pack's; copy it from there", name)
		}
	}

	got, err := filepath.Glob(filepath.Join("schemas", "*.*"))
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(got, want) {
		t.Errorf("schemas/ holds %v, and the package checks %v", got, want)
	}
}
