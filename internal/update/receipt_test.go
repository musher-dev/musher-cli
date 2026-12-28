package update

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	selfupdate "github.com/creativeprojects/go-selfupdate"
)

// installed makes a copy of musher in a directory of its own, keeps musher's
// files there too, and makes that copy the running one.
func installed(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	t.Setenv("MUSHER_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("MUSHER_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("MUSHER_RUNTIME_DIR", filepath.Join(dir, "run"))
	t.Setenv("MUSHER_UPDATE_DISABLED", "")
	t.Setenv("CI", "")
	t.Setenv("SUDO_USER", "")

	binary := filepath.Join(dir, "musher")
	if err := os.WriteFile(binary, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}

	original := executablePath

	t.Cleanup(func() { executablePath = original })

	executablePath = func() (string, error) { return binary, nil }

	return binary
}

func writeReceiptFile(t *testing.T, line string) {
	t.Helper()

	dir := os.Getenv("MUSHER_DATA_HOME")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "install-receipt"), []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// countUpdates replaces the background update with a count of its starts.
func countUpdates(t *testing.T, result error) *int {
	t.Helper()

	original := startUpdate

	t.Cleanup(func() { startUpdate = original })

	count := 0
	startUpdate = func(string) error {
		count++

		return result
	}

	return &count
}

func TestReceipt(t *testing.T) {
	binary := installed(t)

	if HasReceipt(binary) {
		t.Fatal("a copy without a receipt has one")
	}

	if err := WriteReceipt(); err != nil {
		t.Fatalf("WriteReceipt: %v", err)
	}

	if !HasReceipt(binary) {
		t.Fatal("WriteReceipt left no receipt")
	}

	if HasReceipt(filepath.Join(filepath.Dir(binary), "other")) {
		t.Error("the receipt covers another copy")
	}

	if err := RemoveReceipt(); err != nil {
		t.Fatalf("RemoveReceipt: %v", err)
	}

	if HasReceipt(binary) {
		t.Error("RemoveReceipt left the receipt")
	}
}

func TestReceiptThroughSymlink(t *testing.T) {
	binary := installed(t)

	link := filepath.Join(filepath.Dir(binary), "link")
	if err := os.Symlink(binary, link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}

	writeReceiptFile(t, link)

	if !HasReceipt(binary) {
		t.Error("a receipt that names a link does not cover its target")
	}
}

func TestRemoveReceiptKeepsAnotherCopys(t *testing.T) {
	binary := installed(t)
	other := filepath.Join(filepath.Dir(binary), "other")
	writeReceiptFile(t, other)

	if err := RemoveReceipt(); err != nil {
		t.Fatalf("RemoveReceipt: %v", err)
	}

	if !HasReceipt(other) {
		t.Error("RemoveReceipt removed the receipt of another copy")
	}
}

func TestNoReceiptUnderSudo(t *testing.T) {
	binary := installed(t)
	t.Setenv("SUDO_USER", "somebody")

	if err := WriteReceipt(); err != nil {
		t.Fatalf("WriteReceipt: %v", err)
	}

	if HasReceipt(binary) {
		t.Error("a receipt was written under sudo")
	}
}

func TestRunAgentStartsAStagedUpdateOncePerInterval(t *testing.T) {
	binary := installed(t)
	writeReceiptFile(t, binary)

	count := countUpdates(t, nil)

	if err := SaveState(&State{LastCheckedAt: time.Now(), LatestVersion: "2.0.0", StagedVersion: "2.0.0"}); err != nil {
		t.Fatal(err)
	}

	cfg := AgentConfig{CurrentVersion: "1.0.0", CheckInterval: time.Hour, AutoApply: true}

	for range 3 {
		if err := RunAgent(cfg); err != nil {
			t.Fatalf("RunAgent: %v", err)
		}
	}

	if *count != 1 {
		t.Errorf("started %d updates, want 1", *count)
	}

	// What the update itself records must keep who started it.
	if err := SaveCheckResult("1.0.0", "2.0.0", ""); err != nil {
		t.Fatal(err)
	}

	notice := CheckNotice("2.0.0")
	if notice == nil || notice.Kind != NoticeUpdated || notice.CurrentVersion != "1.0.0" {
		t.Fatalf("notice after the update = %+v, want NoticeUpdated from 1.0.0", notice)
	}

	if err := AcknowledgeUpdated(); err != nil {
		t.Fatal(err)
	}

	if notice := CheckNotice("2.0.0"); notice != nil {
		t.Errorf("the update is said twice: %+v", notice)
	}
}

func TestRunAgentLeavesACopyWithoutReceipt(t *testing.T) {
	installed(t)

	count := countUpdates(t, nil)

	if err := SaveState(&State{LastCheckedAt: time.Now(), LatestVersion: "2.0.0", StagedVersion: "2.0.0"}); err != nil {
		t.Fatal(err)
	}

	if err := RunAgent(AgentConfig{CurrentVersion: "1.0.0", CheckInterval: time.Hour, AutoApply: true}); err != nil {
		t.Fatalf("RunAgent: %v", err)
	}

	if *count != 0 {
		t.Error("a copy the installer did not put there updated itself")
	}

	if notice := CheckNotice("1.0.0"); notice == nil || notice.Kind != NoticeUpdateAvailable {
		t.Errorf("notice = %+v, want NoticeUpdateAvailable", notice)
	}
}

func TestFailedBackgroundUpdateAsksTheUser(t *testing.T) {
	binary := installed(t)
	writeReceiptFile(t, binary)
	countUpdates(t, errors.New("no process"))

	if err := SaveState(&State{LastCheckedAt: time.Now(), LatestVersion: "2.0.0", StagedVersion: "2.0.0"}); err != nil {
		t.Fatal(err)
	}

	if err := RunAgent(AgentConfig{CurrentVersion: "1.0.0", CheckInterval: time.Hour, AutoApply: true}); err != nil {
		t.Fatalf("RunAgent: %v", err)
	}

	if notice := CheckNotice("1.0.0"); notice == nil || notice.Kind != NoticeUpdateAvailable {
		t.Errorf("notice = %+v, want NoticeUpdateAvailable", notice)
	}

	// An update that started and never finished is a failed one too.
	if err := SaveState(&State{
		LatestVersion: "2.0.0", StagedVersion: "2.0.0", LastApplyAttemptAt: time.Now().Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	if notice := CheckNotice("1.0.0"); notice == nil || notice.Kind != NoticeUpdateAvailable {
		t.Errorf("notice an hour later = %+v, want NoticeUpdateAvailable", notice)
	}
}

// releases is a release source with one release, tagged as ours are.
type releases struct {
	tag    string
	assets []string
}

func (r releases) ListReleases(context.Context, selfupdate.Repository) ([]selfupdate.SourceRelease, error) {
	return []selfupdate.SourceRelease{r}, nil
}

func (releases) DownloadReleaseAsset(context.Context, *selfupdate.Release, int64) (io.ReadCloser, error) {
	return nil, errors.New("nothing to download")
}

func (releases) GetID() int64              { return 1 }
func (r releases) GetTagName() string      { return r.tag }
func (releases) GetDraft() bool            { return false }
func (releases) GetPrerelease() bool       { return false }
func (releases) GetPublishedAt() time.Time { return time.Time{} }
func (releases) GetReleaseNotes() string   { return "" }
func (r releases) GetName() string         { return r.tag }
func (releases) GetURL() string            { return "" }

func (r releases) GetAssets() []selfupdate.SourceAsset {
	assets := make([]selfupdate.SourceAsset, 0, len(r.assets))
	for i, name := range r.assets {
		assets = append(assets, asset{int64(i + 1), name})
	}

	return assets
}

type asset struct {
	id   int64
	name string
}

func (a asset) GetID() int64                { return a.id }
func (a asset) GetName() string             { return a.name }
func (asset) GetSize() int                  { return 1 }
func (asset) GetBrowserDownloadURL() string { return "" }

func TestFindVersion(t *testing.T) {
	t.Parallel()

	updater, err := newUpdaterFrom(releases{tag: "v1.2.3", assets: fullArchives("1.2.3")}, "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}

	for _, version := range []string{"1.2.3", "v1.2.3"} {
		release, err := updater.FindVersion(t.Context(), version)
		if err != nil {
			t.Fatalf("FindVersion(%q): %v", version, err)
		}

		if release.Version() != "1.2.3" {
			t.Errorf("FindVersion(%q) = %s, want 1.2.3", version, release.Version())
		}
	}

	if _, err := updater.FindVersion(t.Context(), "9.9.9"); err == nil {
		t.Error("FindVersion found a version that was never released")
	}
}
