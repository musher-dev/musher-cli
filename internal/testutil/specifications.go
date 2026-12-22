package testutil

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// SpecVendorDir is where the specification releases are vendored.
func SpecVendorDir() string {
	_, file, _, _ := runtime.Caller(0) //nolint:dogsled // only the file is wanted

	return filepath.Join(filepath.Dir(file), "..", "..", "contracts", "vendor", "specifications")
}

// PinnedFile is a vendored file and the digest its release publishes for it.
type PinnedFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// PinnedRelease is one release in vendored.json.
type PinnedRelease struct {
	Version string      `json:"version"`
	Tag     string      `json:"tag"`
	Commit  string      `json:"commit"`
	Archive PinnedFile  `json:"archive"`
	Schema  *PinnedFile `json:"schema"`
}

// Family is the specification family the release is of: core, or one with a
// schema.
func (r *PinnedRelease) Family() string {
	family, _, _ := strings.Cut(r.Tag, "/")

	return family
}

// SpecRelease is a vendored release with its archive read into memory.
type SpecRelease struct {
	PinnedRelease

	// Bytes is the archive as vendored.
	Bytes []byte
	// Files are the archive's files by their path under its one directory.
	Files map[string][]byte
}

// specReleases reads every vendored release once, in the order pinned.
var specReleases = sync.OnceValues(func() ([]*SpecRelease, error) {
	raw, err := os.ReadFile(filepath.Join(SpecVendorDir(), "vendored.json"))
	if err != nil {
		return nil, clierrors.Errorf("read the pins: %w", err)
	}

	var pin struct {
		Releases []PinnedRelease `json:"releases"`
	}

	if err = json.Unmarshal(raw, &pin); err != nil {
		return nil, clierrors.Errorf("parse the pins: %w", err)
	}

	releases := make([]*SpecRelease, len(pin.Releases))

	for i := range pin.Releases {
		releases[i] = &SpecRelease{PinnedRelease: pin.Releases[i]}

		releases[i].Bytes, err = os.ReadFile(filepath.Join(SpecVendorDir(), pin.Releases[i].Archive.Path))
		if err != nil {
			return nil, clierrors.Errorf("read an archive: %w", err)
		}

		releases[i].Files, err = readArchive(releases[i].Bytes)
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

// LoadSpecReleases reads every vendored release of musher-dev/specifications.
func LoadSpecReleases(t *testing.T) []*SpecRelease {
	t.Helper()

	releases, err := specReleases()
	if err != nil {
		t.Fatal(err)
	}

	if len(releases) == 0 {
		t.Fatal("vendored.json pins nothing")
	}

	return releases
}

// Decode parses one of the archive's JSON files.
func (r *SpecRelease) Decode(t *testing.T, path string, into any) {
	t.Helper()

	data, ok := r.Files[path]
	if !ok {
		t.Fatalf("%s holds no %s", r.Archive.Path, path)
	}

	if err := json.Unmarshal(data, into); err != nil {
		t.Fatalf("%s in %s: %v", path, r.Archive.Path, err)
	}
}
