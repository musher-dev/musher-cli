package agenthealth

import (
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/safeio"
)

// ReporterID answers the random id this machine's reporter goes by, which is kept
// in file and made on first use. It says nothing about the machine. With an error
// the id is still good to use, and only lasts as long as this process.
func ReporterID(file string) (string, error) {
	if kept, err := safeio.ReadFile(file); err == nil {
		if id, parseErr := uuid.Parse(strings.TrimSpace(string(kept))); parseErr == nil {
			return id.String(), nil
		}
	}

	id := uuid.NewString()

	if err := safeio.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return id, err //nolint:wrapcheck // it says what failed
	}

	return id, safeio.WriteFileAtomic(file, []byte(id+"\n"), 0o600) //nolint:wrapcheck // it says what failed
}
