package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"strings"
	"testing"
)

type entry struct {
	name, content string
	link          bool
}

func tarOf(t *testing.T, entries []entry) []byte {
	t.Helper()

	var (
		buffer bytes.Buffer
		errs   []error
	)

	zipped := gzip.NewWriter(&buffer)
	files := tar.NewWriter(zipped)

	for _, entry := range entries {
		header := &tar.Header{Name: entry.name, Mode: 0o755, Size: int64(len(entry.content)), Typeflag: tar.TypeReg}
		if entry.link {
			header = &tar.Header{Name: entry.name, Linkname: "/bin/sh", Typeflag: tar.TypeSymlink}
		}

		errs = append(errs, files.WriteHeader(header))

		if !entry.link {
			_, err := io.WriteString(files, entry.content)
			errs = append(errs, err)
		}
	}

	if err := errors.Join(append(errs, files.Close(), zipped.Close())...); err != nil {
		t.Fatal(err)
	}

	return buffer.Bytes()
}

func zipOf(t *testing.T, entries []entry) []byte {
	t.Helper()

	var buffer bytes.Buffer

	files := zip.NewWriter(&buffer)

	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		if entry.link {
			header.SetMode(fs.ModeSymlink | 0o777)
		}

		file, err := files.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(file, entry.content); err != nil {
			t.Fatal(err)
		}
	}

	if err := files.Close(); err != nil {
		t.Fatal(err)
	}

	return buffer.Bytes()
}

// TestUnpack runs on every system for the archives of each.
func TestUnpack(t *testing.T) {
	t.Parallel()

	const limit = 20000

	for name, test := range map[string]struct {
		entries []entry
		// program is the name it is installed under, when not musher.
		program string
		want    error
	}{
		"among others":           {entries: []entry{{name: "README.md", content: "x"}, {name: "completions/musher.bash", content: "x"}, {name: "musher", content: "it"}}},
		"in a folder":            {entries: []entry{{name: "musher_1.2.3/musher", content: "it"}}},
		"for Windows":            {entries: []entry{{name: "musher.exe", content: "it"}}, program: "musher.exe"},
		"under a name of theirs": {entries: []entry{{name: "musher", content: "it"}}, program: "musher-old", want: errNoProgram},
		"not there":              {entries: []entry{{name: "musher.bash", content: "x"}}, want: errNoProgram},
		"nothing":                {want: errNoProgram},
		"a link":                 {entries: []entry{{name: "musher", link: true}}, want: errNoProgram},
		"above the folder":       {entries: []entry{{name: "../../musher", content: "it"}}, want: errEscapes},
		"from the root":          {entries: []entry{{name: "/usr/bin/musher", content: "it"}}, want: errEscapes},
		"another above it":       {entries: []entry{{name: "a/../../x", content: "x"}, {name: "musher", content: "it"}}, want: errEscapes},
		"above it on Windows":    {entries: []entry{{name: `..\..\musher.exe`, content: "it"}}, want: errEscapes},
		"larger than it may be":  {entries: []entry{{name: "musher", content: strings.Repeat("x", limit+1)}}, want: errArchive},
	} {
		if test.program == "" {
			test.program = "musher"
		}

		for file, archive := range map[string][]byte{"x.tar.gz": tarOf(t, test.entries), "x.zip": zipOf(t, test.entries)} {
			program, err := unpack(file, archive, test.program, limit)
			if !errors.Is(err, test.want) || (err == nil) != (string(program) == "it") {
				t.Errorf("%s in %s: %d bytes, %v, want %v", name, file, len(program), err, test.want)
			}
		}
	}
}

// TestUnpackBoundsWhatComesBefore holds that a file before the program counts too.
func TestUnpackBoundsWhatComesBefore(t *testing.T) {
	t.Parallel()

	archive := tarOf(t, []entry{{name: "large", content: strings.Repeat("x", 1<<20)}, {name: "musher", content: "it"}})
	if _, err := unpack("x.tar.gz", archive, "musher", 1<<16); !errors.Is(err, errArchive) {
		t.Errorf("unpack = %v, want %v", err, errArchive)
	}
}

func TestUnpackOfNoArchive(t *testing.T) {
	t.Parallel()

	for _, file := range []string{"x.tar.gz", "x.zip"} {
		if _, err := unpack(file, []byte("<html>"), "musher", 100); !errors.Is(err, errArchive) {
			t.Errorf("unpack of %s = %v, want %v", file, err, errArchive)
		}
	}
}

func TestVerifyTakesOnlyAWholeChecksum(t *testing.T) {
	t.Parallel()

	const (
		name = "musher.tar.gz"
		sum  = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	)

	for checksums, want := range map[string]error{
		sum + "  " + name + "\n":                             nil,
		"\r\n" + strings.ToUpper(sum) + "  " + name + "\r\n": nil,
		sum + "  " + name:                                    nil,
		sum + "00  " + name:                                  errChecksumFile,
		sum[:62] + "  " + name:                               errChecksumFile,
		"  " + name:                                          errChecksumFile,
		sum + " " + name:                                     errChecksumFile,
		sum + "  " + name + "  ":                             errChecksumFile,
		sum + "  " + name + ".sig":                           errNoChecksum,
		"":                                                   errNoChecksum,
		strings.Repeat("0", 64) + "  " + name:                errChecksum,
	} {
		if err := verify(name, []byte("test"), []byte(checksums)); !errors.Is(err, want) {
			t.Errorf("verify by %q = %v, want %v", checksums, err, want)
		}
	}
}
