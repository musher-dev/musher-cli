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

// SpecVendorDir is where the specifications pack is vendored.
func SpecVendorDir() string {
	_, file, _, _ := runtime.Caller(0) //nolint:dogsled // only the file is wanted

	return filepath.Join(filepath.Dir(file), "..", "..", "contracts", "vendor", "specifications")
}

// SpecPack is the vendored release of musher-dev/specifications: what
// vendored.json says of it, and its archive read into memory.
type SpecPack struct {
	Version string `json:"version"`
	Tag     string `json:"tag"`
	Commit  string `json:"commit"`
	Archive struct {
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
	} `json:"archive"`

	// Bytes is the archive as vendored.
	Bytes []byte `json:"-"`
	// Files are the archive's files by their path in it.
	Files map[string][]byte `json:"-"`
}

// CoreSpecification is the specification that every family applies. It has a
// corpus for the parser and no schema.
const CoreSpecification = "core"

// Specification is core or one family, as the pack holds it.
type Specification struct {
	Name string
	// Files are its files by their path in its own directory.
	Files map[string][]byte
}

var specPack = sync.OnceValues(func() (*SpecPack, error) {
	raw, err := os.ReadFile(filepath.Join(SpecVendorDir(), "vendored.json"))
	if err != nil {
		return nil, clierrors.Errorf("read the pin: %w", err)
	}

	pack := &SpecPack{}
	if err = json.Unmarshal(raw, pack); err != nil {
		return nil, clierrors.Errorf("parse the pin: %w", err)
	}

	pack.Bytes, err = os.ReadFile(filepath.Join(SpecVendorDir(), pack.Archive.Path))
	if err != nil {
		return nil, clierrors.Errorf("read the archive: %w", err)
	}

	pack.Files, err = readArchive(pack.Bytes)
	if err != nil {
		return nil, clierrors.Errorf("extract %s: %w", pack.Archive.Path, err)
	}

	return pack, nil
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

		files[header.Name] = data
	}
}

// LoadSpecPack reads the vendored specifications pack.
func LoadSpecPack(t *testing.T) *SpecPack {
	t.Helper()

	pack, err := specPack()
	if err != nil {
		t.Fatal(err)
	}

	return pack
}

// LoadSpecification reads core or one family from the vendored pack.
func LoadSpecification(t *testing.T, name string) *Specification {
	t.Helper()

	directory := "families/" + name + "/"
	if name == CoreSpecification {
		directory = "core/"
	}

	spec := &Specification{Name: name, Files: map[string][]byte{}}

	for file, data := range LoadSpecPack(t).Files {
		if inside, found := strings.CutPrefix(file, directory); found {
			spec.Files[inside] = data
		}
	}

	if len(spec.Files) == 0 {
		t.Fatalf("the pack holds no %s", name)
	}

	return spec
}

// Decode parses one of the specification's JSON files.
func (s *Specification) Decode(t *testing.T, path string, into any) {
	t.Helper()

	data, ok := s.Files[path]
	if !ok {
		t.Fatalf("%s holds no %s", s.Name, path)
	}

	if err := json.Unmarshal(data, into); err != nil {
		t.Fatalf("%s of %s: %v", path, s.Name, err)
	}
}
