package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func archiveOf(t *testing.T, binary string) []byte {
	t.Helper()

	var packed bytes.Buffer

	zipped := gzip.NewWriter(&packed)
	files := tar.NewWriter(zipped)

	headerErr := files.WriteHeader(&tar.Header{Name: "musher", Mode: 0o755, Size: int64(len(binary)), Typeflag: tar.TypeReg})
	_, writeErr := io.WriteString(files, binary)

	if err := errors.Join(headerErr, writeErr, files.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}

	return packed.Bytes()
}

// TestUpdateRefusesAnotherAssetsChecksum installs the full archive only with the
// checksum under its own name. One of the slim archive, or a slim archive served in
// its place, leaves the program as it is.
func TestUpdateRefusesAnotherAssetsChecksum(t *testing.T) {
	t.Parallel()

	const fullName, slimName = "musher_1.2.3_linux_amd64.tar.gz", "musher_1.2.3_linux_amd64_slim.tar.gz"

	full, slim := archiveOf(t, "the full program"), archiveOf(t, "the slim program")
	line := func(content []byte, name string) string {
		sum := sha256.Sum256(content)

		return hex.EncodeToString(sum[:]) + "  " + name + "\n"
	}

	for name, test := range map[string]struct {
		served    []byte
		checksums string
		want      error
	}{
		"its own checksum":              {full, line(slim, slimName) + line(full, fullName), nil},
		"the slim checksum in its line": {full, line(slim, slimName) + line(slim, fullName), errChecksum},
		"only the slim line":            {full, line(slim, slimName), errNoChecksum},
		"the slim archive in its place": {slim, line(slim, slimName) + line(full, fullName), errChecksum},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			updater := newUpdaterFrom(newGitHub(releases{
				tag:     "v1.2.3",
				assets:  []string{slimName, fullName, "checksums.txt"},
				content: map[string][]byte{slimName: slim, fullName: test.served, "checksums.txt": []byte(test.checksums)},
			}, ""), "linux", "amd64")

			release, err := updater.FindVersion(t.Context(), "1.2.3")
			if err != nil {
				t.Fatal(err)
			}

			program := filepath.Join(t.TempDir(), "musher")
			if err = os.WriteFile(program, []byte("the old program"), 0o600); err != nil {
				t.Fatal(err)
			}

			// Apply does this for the running program, which here is the test.
			if err = updater.replace(t.Context(), release, program); !errors.Is(err, test.want) {
				t.Errorf("replace = %v, want %v", err, test.want)
			}

			want := "the old program"
			if test.want == nil {
				want = "the full program"
			}

			if got, err := os.ReadFile(program); err != nil || string(got) != want {
				t.Errorf("the program is %q, %v, want %q", got, err, want)
			}
		})
	}
}
