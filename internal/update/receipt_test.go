package update

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/paths"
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

	if err := WriteReceipt(binary); err != nil {
		t.Fatalf("WriteReceipt: %v", err)
	}

	if !HasReceipt(binary) {
		t.Fatal("WriteReceipt left no receipt")
	}

	if HasReceipt(filepath.Join(filepath.Dir(binary), "other")) {
		t.Error("the receipt covers another copy")
	}

	if err := RemoveReceipt(binary); err != nil {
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

	if err := RemoveReceipt(binary); err != nil {
		t.Fatalf("RemoveReceipt: %v", err)
	}

	if !HasReceipt(other) {
		t.Error("RemoveReceipt removed the receipt of another copy")
	}
}

func TestNoReceiptUnderSudo(t *testing.T) {
	binary := installed(t)
	t.Setenv("SUDO_USER", "somebody")

	if err := WriteReceipt(binary); err != nil {
		t.Fatalf("WriteReceipt: %v", err)
	}

	if HasReceipt(binary) {
		t.Error("a receipt was written under sudo")
	}
}

// TestSudoRemovesTheReceipt leaves no file that belongs to root.
func TestSudoRemovesTheReceipt(t *testing.T) {
	binary := installed(t)
	writeReceiptFile(t, binary)
	t.Setenv("SUDO_USER", "somebody")

	if err := RemoveReceipt(binary); err != nil {
		t.Fatalf("RemoveReceipt: %v", err)
	}

	if entries, err := os.ReadDir(os.Getenv("MUSHER_DATA_HOME")); err != nil || len(entries) != 0 {
		t.Errorf("the data directory has %v, %v, want nothing", entries, err)
	}
}

// TestSudoWithAnotherHome is `sudo musher update --version` where sudo makes the home folder
// root's: the receipt is in that of the person who ran it.
func TestSudoWithAnotherHome(t *testing.T) {
	binary := installed(t)
	home := t.TempDir()
	receipt := paths.InstallReceiptFileOf(home)

	original := homeOf

	t.Cleanup(func() { homeOf = original })

	homeOf = func(name string) (string, error) {
		if name != "somebody" {
			return "", errors.New("no such user")
		}

		return home, nil
	}

	if err := os.MkdirAll(filepath.Dir(receipt), 0o700); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		sudoUser, named string
		isGone          bool
	}{
		{sudoUser: "", named: binary},
		{sudoUser: "a stranger", named: binary},
		{sudoUser: "somebody", named: binary + "-other"},
		{sudoUser: "somebody", named: binary, isGone: true},
	} {
		if err := os.WriteFile(receipt, []byte(test.named+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		t.Setenv("SUDO_USER", test.sudoUser)

		if err := RemoveReceipt(binary); err != nil {
			t.Fatal(err)
		}

		if _, err := os.Stat(receipt); errors.Is(err, os.ErrNotExist) != test.isGone {
			t.Errorf("sudo of %q, and a receipt of %s: %v", test.sudoUser, test.named, err)
		}

		// Only a file less: nothing there is root's now.
		if entries, err := os.ReadDir(filepath.Dir(receipt)); err != nil || test.isGone && len(entries) != 0 {
			t.Errorf("the folder has %v, %v", entries, err)
		}
	}
}

func TestHomeOf(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}

	if home, err := homeOf(me.Username); err != nil || home != me.HomeDir {
		t.Errorf("homeOf() = %q, %v, want %q", home, err, me.HomeDir)
	}

	if home, err := homeOf("nobody-has-this-name"); err == nil {
		t.Errorf("a stranger has the home %q", home)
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
	if err := SaveCheckResult(InstallSourceStandalone, "1.0.0", "2.0.0", ""); err != nil {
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
