package update

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/Masterminds/semver/v3"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

const (
	stateFileName        = "update-check.json"
	defaultCheckInterval = 24 * time.Hour
)

// State holds cached update check results.
type State struct {
	LastCheckedAt  time.Time `json:"lastCheckedAt"`
	LatestVersion  string    `json:"latestVersion,omitempty"`
	CurrentVersion string    `json:"currentVersion,omitempty"`
	ReleaseURL     string    `json:"releaseURL,omitempty"`

	StagedVersion string    `json:"stagedVersion,omitempty"`
	StagedAt      time.Time `json:"stagedAt,omitzero"`

	LastApplyAttemptAt time.Time `json:"lastApplyAttemptAt,omitzero"`
	LastApplyError     string    `json:"lastApplyError,omitempty"`

	InstallSource          string `json:"installSource,omitempty"`
	AutoApplyBlockedReason string `json:"autoApplyBlockedReason,omitempty"`

	// UpdatedFrom is the version that started an update of itself, until the new
	// one has said so.
	UpdatedFrom string `json:"updatedFrom,omitempty"`
}

// statePath returns the path to the state file.
func statePath() (string, error) {
	path, err := paths.UpdateStateFile()
	if err != nil {
		return "", repoerrors.Errorf("resolve update state path: %w", err)
	}

	return filepath.Clean(path), nil
}

// LoadState reads the state file. Returns zero-value State if the file doesn't exist.
func LoadState() (*State, error) {
	path, ok := statePathOrEmpty()
	if !ok {
		return &State{}, nil
	}

	data, err := safeio.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &State{}, nil
		}

		return nil, repoerrors.Errorf("read update state file: %w", err)
	}

	state, ok := decodeState(data)
	if !ok {
		// Corrupted state file; treat as empty
		return &State{}, nil
	}

	return state, nil
}

// SaveState writes the state file atomically.
func SaveState(state *State) error {
	path, err := statePath()
	if err != nil {
		return repoerrors.Errorf("resolve update state path: %w", err)
	}

	dir := filepath.Dir(path)
	if mkdirErr := safeio.MkdirAll(dir, 0o700); mkdirErr != nil {
		return repoerrors.Errorf("create update state directory: %w", mkdirErr)
	}

	data, err := json.Marshal(state)
	if err != nil {
		return repoerrors.Errorf("marshal update state: %w", err)
	}

	if err := safeio.WriteFileAtomic(path, data, 0o600); err != nil {
		return repoerrors.Errorf("write update state: %w", err)
	}

	return nil
}

// ShouldCheck returns true if enough time has passed since the last check.
func (s *State) ShouldCheck(interval time.Duration) bool {
	if interval <= 0 {
		interval = defaultCheckInterval
	}

	if s.LastCheckedAt.IsZero() {
		return true
	}

	return time.Since(s.LastCheckedAt) >= interval
}

// ShouldApply returns true if enough time has passed since the last attempt to
// apply a staged update.
func (s *State) ShouldApply(interval time.Duration) bool {
	if interval <= 0 {
		interval = defaultCheckInterval
	}

	return time.Since(s.LastApplyAttemptAt) >= interval
}

// HasUpdated returns true if currentVersion replaced the version that started an
// update of itself.
func (s *State) HasUpdated(currentVersion string) bool {
	if s.UpdatedFrom == "" {
		return false
	}

	before := State{LatestVersion: currentVersion}

	return before.HasUpdate(s.UpdatedFrom)
}

// HasUpdate returns true if the cached latest version is newer than current.
func (s *State) HasUpdate(currentVersion string) bool {
	if s.LatestVersion == "" || currentVersion == "" {
		return false
	}

	current, err := semver.NewVersion(currentVersion)
	if err != nil {
		return false
	}

	latest, err := semver.NewVersion(s.LatestVersion)
	if err != nil {
		return false
	}

	return latest.GreaterThan(current)
}

// HasStagedUpdate returns true if a newer staged version exists.
func (s *State) HasStagedUpdate(currentVersion string) bool {
	if s.StagedVersion == "" {
		return false
	}

	current, err := semver.NewVersion(currentVersion)
	if err != nil {
		return false
	}

	staged, err := semver.NewVersion(s.StagedVersion)
	if err != nil {
		return false
	}

	return staged.GreaterThan(current)
}

// ClearStaged resets staged-update related fields.
func (s *State) ClearStaged() {
	s.StagedVersion = ""
	s.StagedAt = time.Time{}
}

func statePathOrEmpty() (string, bool) {
	path, err := statePath()
	if err != nil {
		return "", false
	}

	return path, true
}

func decodeState(data []byte) (*State, bool) {
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, false
	}

	return &state, true
}
