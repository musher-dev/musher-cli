package document_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/musher-dev/musher-cli/internal/document"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

func digest(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// TestVendoredReleasesMatchTheirPins proves offline that each archive is the
// pinned release's asset, byte for byte, that it is the release it is pinned
// as, and that the schema in the binary is the one it holds.
func TestVendoredReleasesMatchTheirPins(t *testing.T) {
	t.Parallel()

	for _, rel := range testutil.LoadSpecReleases(t) {
		t.Run(rel.Family(), func(t *testing.T) {
			t.Parallel()

			if got := digest(rel.Bytes); got != rel.Archive.SHA256 {
				t.Errorf("%s has sha256 %s, the pin says %s", rel.Archive.Path, got, rel.Archive.SHA256)
			}

			var record struct {
				Version string `json:"version"`
				Tag     string `json:"tag"`
				Commit  string `json:"commit"`
			}

			rel.Decode(t, "release.json", &record)

			if record.Version != rel.Version || record.Tag != rel.Tag || record.Commit != rel.Commit {
				t.Errorf("%s is %+v, the pin says %s %s", rel.Archive.Path, record, rel.Tag, rel.Commit)
			}

			if rel.Schema == nil {
				return
			}

			schema, err := os.ReadFile(filepath.Join("schemas", filepath.Base(rel.Schema.Path)))
			if err != nil {
				t.Fatal(err)
			}

			if got := digest(schema); got != rel.Schema.SHA256 {
				t.Errorf("%s has sha256 %s, the pin says %s", rel.Schema.Path, got, rel.Schema.SHA256)
			}

			if !bytes.Equal(schema, rel.Files[rel.Family()+".schema.json"]) {
				t.Errorf("%s is not the schema in %s", rel.Schema.Path, rel.Archive.Path)
			}
		})
	}
}

// awaitingRebuild is the one release built on older ones than those pinned:
// agent 2.1.3, built on them, was not out when they were vendored. Moving agent
// to it means removing this, and the test fails until then.
const awaitingRebuild = "agent/v2.1.2"

// TestVendoredReleasesAgree holds every family to the releases it was built on,
// so that one cannot move without the others it names.
func TestVendoredReleasesAgree(t *testing.T) {
	t.Parallel()

	releases := testutil.LoadSpecReleases(t)
	pinned := map[string]string{}

	for _, rel := range releases {
		pinned[rel.Family()] = rel.Version
	}

	if !slices.ContainsFunc(releases, func(r *testutil.SpecRelease) bool { return r.Tag == awaitingRebuild }) {
		t.Errorf("%s is not vendored any more: remove awaitingRebuild", awaitingRebuild)
	}

	for _, rel := range releases {
		var specification struct {
			Requires map[string]string `json:"requires"`
		}

		rel.Decode(t, "specification.json", &specification)

		if rel.Tag == awaitingRebuild {
			behind := false
			for family, version := range specification.Requires {
				behind = behind || pinned[family] != version
			}

			if !behind {
				t.Errorf("%s agrees with the others: remove awaitingRebuild", rel.Tag)
			}

			continue
		}

		for family, version := range specification.Requires {
			if pinned[family] != version {
				t.Errorf("%s is built on %s %s, and %q is vendored", rel.Tag, family, version, pinned[family])
			}
		}
	}
}

// TestNothingIsVendoredWithoutAPin catches an archive or schema left behind by
// an update, and a family with a schema but no corpus to prove it.
func TestNothingIsVendoredWithoutAPin(t *testing.T) {
	t.Parallel()

	var archives, schemas, families []string

	for _, rel := range testutil.LoadSpecReleases(t) {
		archives = append(archives, filepath.Join(testutil.SpecVendorDir(), rel.Archive.Path))

		if rel.Schema != nil {
			schemas = append(schemas, filepath.Join("schemas", filepath.Base(rel.Schema.Path)))
			families = append(families, rel.Family())
		}
	}

	for pattern, want := range map[string][]string{
		filepath.Join(testutil.SpecVendorDir(), "*.tar.gz"): archives,
		filepath.Join("schemas", "*.*"):                     schemas,
	} {
		got, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}

		slices.Sort(want)

		if !slices.Equal(got, want) {
			t.Errorf("%s holds %v, vendored.json pins %v", pattern, got, want)
		}
	}

	slices.Sort(families)

	var known []string
	for _, family := range document.Families() {
		known = append(known, string(family))
	}

	if !slices.Equal(known, families) {
		t.Errorf("the package checks %v, vendored.json pins schemas for %v", known, families)
	}
}
