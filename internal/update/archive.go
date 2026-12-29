package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"path"
	"path/filepath"
	"strings"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// maxUnpacked bounds what an archive may unpack to. The program has about 60 MB.
const maxUnpacked = 512 << 20

var (
	errChecksumFile = errors.New("incorrect checksum file format")
	errNoChecksum   = errors.New("hash not found in checksum file")
	errChecksum     = errors.New("sha256 validation failed")
	errArchive      = errors.New("failed to decompress")
	errNoProgram    = errors.New("executable not found")
	errEscapes      = errors.New("a file of the archive is outside its folder")
)

// verify holds a file to the line that checksums.txt has for its name.
func verify(name string, content, checksums []byte) error {
	want, err := checksumOf(name, checksums)
	if err != nil {
		return err
	}

	if got := sha256.Sum256(content); !bytes.Equal(got[:], want) {
		return repoerrors.Errorf("expected %x, found %x: %w", want, got, errChecksum)
	}

	return nil
}

func checksumOf(name string, checksums []byte) ([]byte, error) {
	for line := range strings.Lines(string(checksums)) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}

		sum, of, ok := strings.Cut(line, "  ")
		if !ok || strings.Contains(of, "  ") {
			return nil, errChecksumFile
		}

		if of != name {
			continue
		}

		decoded, err := hex.DecodeString(sum)
		if err != nil || len(decoded) != sha256.Size {
			return nil, errChecksumFile
		}

		return decoded, nil
	}

	return nil, errNoChecksum
}

// unpack returns the program that an archive holds, by the name it has on this machine. It
// writes no file, and still refuses an archive whose names lead elsewhere: ours has none.
func unpack(archiveName string, archive []byte, program string, limit int64) ([]byte, error) {
	program = strings.TrimSuffix(program, ".exe")

	if strings.HasSuffix(archiveName, ".zip") {
		return unzip(archive, program, limit)
	}

	return untar(archive, program, limit)
}

func unzip(archive []byte, program string, limit int64) ([]byte, error) {
	files, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, repoerrors.Errorf("%w zip file: %v", errArchive, err)
	}

	for _, entry := range files.File {
		if escapes(entry.Name) {
			return nil, repoerrors.Errorf("%w: %q", errEscapes, entry.Name)
		}

		if !entry.Mode().IsRegular() || !isProgram(entry.Name, program) {
			continue
		}

		return readEntry(entry, limit)
	}

	return nil, repoerrors.Errorf("%w in zip file: %q", errNoProgram, program)
}

func readEntry(entry *zip.File, limit int64) ([]byte, error) {
	content, err := entry.Open()
	if err != nil {
		return nil, repoerrors.Errorf("%w zip file: %v", errArchive, err)
	}
	defer content.Close()

	return readProgram(content, limit)
}

func untar(archive []byte, program string, limit int64) ([]byte, error) {
	unzipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, repoerrors.Errorf("%w tar.gz file: %v", errArchive, err)
	}

	// The limit is for all of it, because what comes before the program is unpacked too.
	files := tar.NewReader(io.LimitReader(unzipped, limit))

	for {
		entry, err := files.Next()
		if errors.Is(err, io.EOF) {
			return nil, repoerrors.Errorf("%w in tar: %q", errNoProgram, program)
		}

		if err != nil {
			return nil, repoerrors.Errorf("%w tar file: %v", errArchive, err)
		}

		if escapes(entry.Name) {
			return nil, repoerrors.Errorf("%w: %q", errEscapes, entry.Name)
		}

		if entry.Typeflag == tar.TypeReg && isProgram(entry.Name, program) {
			return readProgram(files, limit)
		}
	}
}

func readProgram(from io.Reader, limit int64) ([]byte, error) {
	content, err := readAtMost(from, limit)
	if err != nil {
		return nil, repoerrors.Errorf("%w the program: %v", errArchive, err)
	}

	return content, nil
}

func isProgram(name, program string) bool {
	base := path.Base(name)

	return base == program || base == program+".exe"
}

// escapes also refuses a backslash, which is a part of a name here and a separator on Windows.
func escapes(name string) bool {
	return strings.Contains(name, `\`) || !filepath.IsLocal(filepath.FromSlash(name))
}
