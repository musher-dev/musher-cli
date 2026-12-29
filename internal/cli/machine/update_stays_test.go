package machine

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// The receipt says whether a copy updates itself. These tests run what the update left there,
// because a program that replaced itself is another file than the one it was started from.

func (p *program) receipt(t *testing.T) string {
	t.Helper()

	content, err := os.ReadFile(p.receiptPath())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}

	return strings.TrimSpace(string(content))
}

func (p *program) receiptPath() string { return filepath.Join(p.dir, "DATA_HOME", "install-receipt") }

// byInstaller gives the copy the receipt that the install script writes.
func (p *program) byInstaller(t *testing.T) {
	t.Helper()
	p.write(t, p.receiptPath(), p.path+"\n")
}

// finds makes an earlier command of the copy have found a version, so that the next one
// installs it.
func (p *program) finds(t *testing.T, version string) {
	t.Helper()

	now := time.Now().UTC().Format(time.RFC3339)
	p.write(t, p.statePath(), `{"lastCheckedAt":"`+now+`","latestVersion":"`+version+`","stagedVersion":"`+version+`"}`)
}

func (p *program) statePath() string { return filepath.Join(p.dir, "STATE_HOME", "update-check.json") }

func (p *program) write(t *testing.T, name, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// publishItself releases this test binary as a version, so that the copy still runs after it.
func (h *gitHub) publishItself(t *testing.T, version string) {
	t.Helper()

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}

	archive := archiveWith(t, []string{programName()}, string(content))
	h.release("v"+version, map[string][]byte{archiveName(version): archive, "checksums.txt": []byte(sumLine(archive, archiveName(version)))})
}

// eventually waits for what another process does.
func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()

	for end := time.Now().Add(30 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("waited in vain for " + what)
		}
	}
}

// TestAChosenVersionStays installs a version by name on a copy that updates itself, runs it
// when a later one is known, and then lets `musher update` make it update itself again.
func TestAChosenVersionStays(t *testing.T) {
	t.Parallel()

	hub := newGitHub(t)
	hub.publishItself(t, "1.2.3")

	musher := install(t, hub, "1.0.0")
	musher.byInstaller(t)

	if got := musher.run(t, "update", "--version", "1.2.3"); got.code != 0 || !strings.Contains(got.stderr, "Installed v1.2.3") {
		t.Fatal(got.String())
	}

	if receipt := musher.receipt(t); receipt != "" {
		t.Errorf("the receipt still names %s", receipt)
	}

	asked := len(hub.requests())

	musher.becomes("1.2.3")
	musher.finds(t, "1.3.0")

	if got := musher.run(t, "ordinary"); got.code != 0 || got.installed != "" {
		t.Error(got.String())
	}

	eventually(t, "the copy to leave the update alone", func() bool {
		state, err := os.ReadFile(musher.statePath())

		return err == nil && strings.Contains(string(state), `"autoApplyBlockedReason":"managed_install"`)
	})

	if requests := hub.requests(); len(requests) != asked {
		t.Errorf("it asked for %q after it was installed by name", requests[asked:])
	}
}

// TestAnUpdatedCopyUpdatesItself starts with one that nobody gave a receipt.
func TestAnUpdatedCopyUpdatesItself(t *testing.T) {
	t.Parallel()

	hub := newGitHub(t)
	hub.publishItself(t, "1.2.3")

	musher := install(t, hub, "1.0.0")
	if got := musher.run(t, "update"); got.code != 0 || !strings.Contains(got.stderr, "Updated to v1.2.3") || strings.Contains(got.stderr, "will not update itself") {
		t.Fatal(got.String())
	}

	named, err := os.Stat(musher.receipt(t))
	if err != nil {
		t.Fatalf("the update left no receipt that names a file: %v", err)
	}

	if program, err := os.Stat(musher.path); err != nil || !os.SameFile(named, program) {
		t.Errorf("the receipt names %s, not the program: %v", musher.receipt(t), err)
	}

	if state, err := os.ReadFile(musher.statePath()); err != nil || !strings.Contains(string(state), `"installSource":"standalone"`) {
		t.Errorf("the state is %s, %v", state, err)
	}

	hub.mu.Lock()
	hub.publish(t, "1.3.0")
	hub.mu.Unlock()

	musher.becomes("1.2.3")
	musher.finds(t, "1.3.0")

	if got := musher.run(t, "ordinary"); got.code != 0 {
		t.Error(got.String())
	}

	eventually(t, "the copy to update itself", func() bool {
		content, err := os.ReadFile(musher.path)

		return err == nil && string(content) == newProgram+" 1.3.0"
	})

	// The process that did it writes its state last, into a folder this test then removes.
	eventually(t, "the update to end", func() bool {
		state, err := os.ReadFile(musher.statePath())

		return err == nil && strings.Contains(string(state), `"releaseURL"`)
	})
}

// becomes is the version that the program says it is from now on. A released one has it
// built in.
func (p *program) becomes(version string) {
	p.version = version
	p.env = append(p.env, programVersion+"="+version)
}

// TestUpdateSaysWhenTheReceiptFails also holds that the program is installed all the same.
func TestUpdateSaysWhenTheReceiptFails(t *testing.T) {
	t.Parallel()

	hub := newGitHub(t)
	hub.publish(t, "1.2.3")

	// A file is where the folder of the receipt should be.
	musher := install(t, hub, "1.0.0")
	musher.write(t, filepath.Dir(musher.receiptPath()), "in the way")

	got := musher.run(t, "update")
	if got.code != 0 || got.installed != newProgram+" 1.2.3" || !strings.Contains(got.stderr, "musher will not update itself") {
		t.Errorf("an update that could write no receipt:\n%s", got.String())
	}

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a file can be deleted here whatever the mode of its folder is")
	}

	for _, args := range [][]string{nil, {"--json"}} {
		musher = install(t, hub, "1.0.0")
		musher.byInstaller(t)

		dir := filepath.Dir(musher.receiptPath())
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}

		got = musher.run(t, slices.Concat([]string{"update", "--version", "1.2.3"}, args)...)
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}

		if got.code != 1 || got.installed != newProgram+" 1.2.3" || args != nil && got.stdout != "" ||
			!strings.Contains(got.stderr, "Installed v1.2.3, but musher may still update itself") ||
			!strings.Contains(got.stderr, "musher config set update.auto_apply false") {
			t.Errorf("%q could not remove the receipt:\n%s", args, got.String())
		}
	}
}
