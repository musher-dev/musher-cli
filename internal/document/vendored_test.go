package document_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/musher-dev/musher-cli/internal/document"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

const (
	repoRoot   = "../.."
	vendorRoot = repoRoot + "/contracts/vendor/specifications"
)

// pinnedFile is a vendored file and the digest its release publishes for it.
type pinnedFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// pinnedRelease is one release in vendored.json.
type pinnedRelease struct {
	Version string      `json:"version"`
	Tag     string      `json:"tag"`
	Commit  string      `json:"commit"`
	Archive pinnedFile  `json:"archive"`
	Schema  *pinnedFile `json:"schema"`
}

// family is the specification family the release is of: core, or one with a
// schema.
func (r *pinnedRelease) family() string {
	family, _, _ := strings.Cut(r.Tag, "/")

	return family
}

// release is a vendored release with its archive read into memory.
type release struct {
	pinnedRelease

	archive []byte
	// files are the archive's files by their path under its one directory.
	files map[string][]byte
}

// vendoredReleases reads every vendored release once, in the order pinned.
var vendoredReleases = sync.OnceValues(func() ([]*release, error) {
	raw, err := os.ReadFile(filepath.Join(vendorRoot, "vendored.json"))
	if err != nil {
		return nil, clierrors.Errorf("read the pins: %w", err)
	}

	var pin struct {
		Releases []pinnedRelease `json:"releases"`
	}

	if err = json.Unmarshal(raw, &pin); err != nil {
		return nil, clierrors.Errorf("parse the pins: %w", err)
	}

	releases := make([]*release, len(pin.Releases))

	for i := range pin.Releases {
		releases[i] = &release{pinnedRelease: pin.Releases[i]}

		releases[i].archive, err = os.ReadFile(filepath.Join(vendorRoot, pin.Releases[i].Archive.Path))
		if err != nil {
			return nil, clierrors.Errorf("read an archive: %w", err)
		}

		releases[i].files, err = readArchive(releases[i].archive)
		if err != nil {
			return nil, clierrors.Errorf("extract %s: %w", pin.Releases[i].Archive.Path, err)
		}
	}

	return releases, nil
})

func readArchive(archive []byte) (map[string][]byte, error) {
	unzipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, clierrors.Errorf("unzip: %w", err)
	}

	files := map[string][]byte{}
	entries := tar.NewReader(unzipped)

	for {
		header, err := entries.Next()
		if errors.Is(err, io.EOF) {
			return files, nil
		}

		if err != nil {
			return nil, clierrors.Errorf("read the next entry: %w", err)
		}

		if header.Typeflag != tar.TypeReg {
			continue
		}

		data, err := io.ReadAll(entries)
		if err != nil {
			return nil, clierrors.Errorf("read %s: %w", header.Name, err)
		}

		_, path, _ := strings.Cut(header.Name, "/")
		files[path] = data
	}
}

func loadReleases(t *testing.T) []*release {
	t.Helper()

	releases, err := vendoredReleases()
	if err != nil {
		t.Fatal(err)
	}

	if len(releases) == 0 {
		t.Fatal("vendored.json pins nothing")
	}

	return releases
}

func (r *release) decode(t *testing.T, path string, into any) {
	t.Helper()

	data, ok := r.files[path]
	if !ok {
		t.Fatalf("%s holds no %s", r.Archive.Path, path)
	}

	if err := json.Unmarshal(data, into); err != nil {
		t.Fatalf("%s in %s: %v", path, r.Archive.Path, err)
	}
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// TestVendoredReleasesMatchTheirPins proves offline that each archive is the
// pinned release's asset, byte for byte, that it is the release it is pinned
// as, and that the schema in the binary is the one it holds.
func TestVendoredReleasesMatchTheirPins(t *testing.T) {
	t.Parallel()

	for _, rel := range loadReleases(t) {
		t.Run(rel.family(), func(t *testing.T) {
			t.Parallel()

			if got := digest(rel.archive); got != rel.Archive.SHA256 {
				t.Errorf("%s has sha256 %s, the pin says %s", rel.Archive.Path, got, rel.Archive.SHA256)
			}

			var record struct {
				Version string `json:"version"`
				Tag     string `json:"tag"`
				Commit  string `json:"commit"`
			}

			rel.decode(t, "release.json", &record)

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

			if !bytes.Equal(schema, rel.files[rel.family()+".schema.json"]) {
				t.Errorf("%s is not the schema in %s", rel.Schema.Path, rel.Archive.Path)
			}
		})
	}
}

// TestVendoredReleasesAgree holds every family to the releases it was built on,
// so that one cannot move without the others it names.
func TestVendoredReleasesAgree(t *testing.T) {
	t.Parallel()

	releases := loadReleases(t)
	pinned := map[string]string{}

	for _, rel := range releases {
		pinned[rel.family()] = rel.Version
	}

	for _, rel := range releases {
		var specification struct {
			Requires map[string]string `json:"requires"`
		}

		rel.decode(t, "specification.json", &specification)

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

	for _, rel := range loadReleases(t) {
		archives = append(archives, filepath.Join(vendorRoot, rel.Archive.Path))

		if rel.Schema != nil {
			schemas = append(schemas, filepath.Join("schemas", filepath.Base(rel.Schema.Path)))
			families = append(families, rel.family())
		}
	}

	for pattern, want := range map[string][]string{
		filepath.Join(vendorRoot, "*.tar.gz"): archives,
		filepath.Join("schemas", "*.*"):       schemas,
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
