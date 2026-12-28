package update

import "time"

// NoticeKind describes the type of update notice to display.
type NoticeKind int

const (
	// NoticeNone indicates no notice should be shown.
	NoticeNone NoticeKind = iota
	// NoticeUpdateAvailable indicates a newer version can be installed.
	NoticeUpdateAvailable
	// NoticeStagedPending indicates a staged update will apply on a future run.
	NoticeStagedPending
	// NoticeManagedUpgrade indicates the program that installed musher updates it.
	NoticeManagedUpgrade
	// NoticeUpdated indicates musher updated itself since the last notice.
	NoticeUpdated
)

// applyGrace is how long a background update may take before the notice asks the
// user to run it instead.
const applyGrace = 15 * time.Minute

// Notice holds information for an update notice display.
type Notice struct {
	Kind           NoticeKind
	CurrentVersion string
	LatestVersion  string
	UpgradeHint    string
}

// CheckNotice loads persisted state and returns a Notice if the user should be
// informed about an available update. Returns nil when there is nothing to show.
func CheckNotice(currentVersion string) *Notice {
	if IsDisabled() || currentVersion == "" || currentVersion == "dev" {
		return nil
	}

	state, err := LoadState()
	if err != nil {
		return nil
	}

	if state.HasUpdated(currentVersion) {
		return &Notice{
			Kind:           NoticeUpdated,
			CurrentVersion: state.UpdatedFrom,
			LatestVersion:  currentVersion,
		}
	}

	if !state.HasUpdate(currentVersion) {
		return nil
	}

	source := InstallSource(state.InstallSource)

	if hint := UpgradeHint(source); hint != "" {
		return &Notice{
			Kind:           NoticeManagedUpgrade,
			CurrentVersion: currentVersion,
			LatestVersion:  state.LatestVersion,
			UpgradeHint:    hint,
		}
	}

	attemptFailed := !state.LastApplyAttemptAt.IsZero() && time.Since(state.LastApplyAttemptAt) > applyGrace

	if state.HasStagedUpdate(currentVersion) && state.AutoApplyBlockedReason == "" && !attemptFailed {
		return &Notice{
			Kind:           NoticeStagedPending,
			CurrentVersion: currentVersion,
			LatestVersion:  state.StagedVersion,
		}
	}

	return &Notice{
		Kind:           NoticeUpdateAvailable,
		CurrentVersion: currentVersion,
		LatestVersion:  state.LatestVersion,
	}
}

// AcknowledgeUpdated records that the user was told musher updated itself.
func AcknowledgeUpdated() error {
	state, err := LoadState()
	if err != nil {
		return err
	}

	state.UpdatedFrom = ""

	return SaveState(state)
}
