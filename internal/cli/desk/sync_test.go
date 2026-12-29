package desk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/desktest"
)

// withWorklist gives this test a machine of its own, with work at the desk.
func withWorklist(t *testing.T, titles ...string) *deskwork.Service {
	t.Helper()
	t.Setenv("MUSHER_DATA_HOME", t.TempDir())
	t.Setenv("MUSHER_API_URL", desktest.URL)

	list, closeFile, err := openWorklists(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(closeFile)

	for _, title := range titles {
		if _, err := list.Apply(t.Context(), desktest.Handle,
			deskwork.Caller{Name: desktest.Handle, Role: deskwork.RoleCoordinator}, &deskwork.Add{Title: title}); err != nil {
			t.Fatal(err)
		}
	}

	return list
}

func TestSyncClaimsOnlyWhenTold(t *testing.T) {
	withWorklist(t, "First", "Second")

	musher := desktest.New(t)
	api := musher.Client(desktest.Agent)

	stdout, stderr, err := runAgainst(t, api, "desk", "work", "sync", "--desk", "Support", "--once")
	clitest.WantExit(t, err, clierrors.ExitConfirmation, "Let this machine keep the worklist")

	if !strings.Contains(stderr, "2 open items") || stdout != "" || musher.Count(desktest.Claim) != 0 {
		t.Errorf("before it asked it said %q", stderr)
	}

	stdout, stderr, err = runAgainst(t, api, "desk", "work", "sync", "--desk", desktest.Desk, "--once", "--yes")
	if err != nil || stdout != "" || !strings.Contains(stderr, "2 open items") || !strings.Contains(stderr, "Sent 2 changes of 2 items") {
		t.Errorf("got %q, %q, %v", stdout, stderr, err)
	}

	// Another machine of the same agent.
	withWorklist(t)

	_, _, err = runAgainst(t, api, "desk", "work", "sync", "--desk", "support", "--once", "--yes")
	clitest.WantExit(t, err, clierrors.ExitConflict, "writer 1")

	_, stderr, err = runAgainst(t, api, "desk", "work", "sync", "--desk", "support", "--once", "--take-over", "1")
	if err != nil || !strings.Contains(stderr, "takes nothing more from agent") {
		t.Errorf("got %q, %v", stderr, err)
	}
}

func TestSyncSaysWhatIsWrong(t *testing.T) {
	withWorklist(t, "First")

	musher := desktest.New(t)
	musher.SetFault(func(string, int) desktest.Fault { return desktest.Fault{Status: 503} })

	_, _, err := runAgainst(t, musher.Client(desktest.Agent), "desk", "work", "sync", "--desk", "support", "--once", "--yes")
	clitest.WantExit(t, err, clierrors.ExitNetwork, "")

	_, _, err = runAgainst(t, musher.Client(desktest.Agent), "desk", "work", "sync", "--once")
	clitest.WantExit(t, err, clierrors.ExitUsage, "--desk")

	_, _, err = runAgainst(t, musher.Client(desktest.Agent), "desk", "work", "sync", "--desk", "support", "--take-over", "-1")
	clitest.WantExit(t, err, clierrors.ExitUsage, "--take-over")

	// A file that no musher wrote.
	path := filepath.Join(t.TempDir(), "work", "worklists.db")
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	if err = os.WriteFile(path, []byte(strings.Repeat("no database ", 100)), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("MUSHER_DATA_HOME", filepath.Dir(filepath.Dir(path)))

	_, _, err = runAgainst(t, musher.Client(desktest.Agent), "desk", "work", "sync", "--desk", "support", "--once")
	clitest.WantExit(t, err, clierrors.ExitGeneral, "Cannot use the worklists")
}

// TestEndAtADeskWithAWriter names the list that has to change instead.
func TestEndAtADeskWithAWriter(t *testing.T) {
	musher := desktest.New(t)
	musher.Put(desktest.Agent, desktest.Object{"id": desktest.Desk, "phase": client.WorkInProgress})
	musher.ClaimAs(desktest.Agent)

	_, _, err := runAgainst(t, musher.Client(desktest.Agent), "desk", "work", "end", "w-aaaa", "--desk", "support", "--unfinished", "handed-back", "--summary", "x")
	clitest.WantExit(t, err, clierrors.ExitConflict, "kept by agent")
}
