package rundir_test

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/musher-dev/musher-cli/internal/rundir"
)

// runsIn is where the process of TestADeadRunIsRemoved opens a run.
const runsIn = "TEST_RUNS_IN"

// TestMain is also the run that a test kills.
func TestMain(m *testing.M) {
	parent := os.Getenv(runsIn)
	if parent == "" {
		os.Exit(m.Run())
	}

	dir, err := rundir.Open(parent, parent)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	if err := dir.Write(filepath.Join(dir.Path, "briefing.md"), "You are Atlas.", 0o400); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	if err := dir.Lend(lentBy(dir, filepath.Join(parent, "settings")), "You are Atlas.", 0o400); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	if err := dir.Occupy(occupiedIn(filepath.Join(parent, "workspace")), "You are Atlas.", 0o400); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	fmt.Println(dir.Path)

	_, _ = io.Copy(io.Discard, os.Stdin)
}

// lentBy is a name in a folder that a run may use.
func lentBy(dir *rundir.Dir, folder string) string {
	return filepath.Join(folder, "musher-"+filepath.Base(dir.Path)+".config.toml")
}

// occupiedIn is the file of a run in a folder of somebody else's.
func occupiedIn(folder string) string { return filepath.Join(folder, ".ours", "AGENTS.md") }

// newRoot is a folder that only this user can write in, whatever the umask is.
func newRoot(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}

	return root
}

func open(t *testing.T, root, parent string) *rundir.Dir {
	t.Helper()

	dir, err := rundir.Open(root, parent)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(dir.Close)

	return dir
}

// here are the names in a folder.
func here(t *testing.T, folder string) []string {
	t.Helper()

	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	return names
}

func exists(t *testing.T, path string) bool {
	t.Helper()

	_, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}

	return err == nil
}

func TestARunHasAFolderOfItsOwn(t *testing.T) {
	t.Parallel()

	root := newRoot(t)
	parent := filepath.Join(root, "agent", "runs")
	dir := open(t, root, parent)
	briefing := filepath.Join(dir.Path, "briefing.md")

	if err := dir.Write(briefing, "You are Atlas.\n", 0o400); err != nil {
		t.Fatal(err)
	}

	if content, err := os.ReadFile(briefing); err != nil || string(content) != "You are Atlas.\n" {
		t.Errorf("the file holds %q, %v", content, err)
	}

	if runtime.GOOS != "windows" {
		for path, want := range map[string]os.FileMode{parent: 0o700, dir.Path: 0o700, dir.Path + ".lock": 0o600, briefing: 0o400} {
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
				t.Errorf("%s has %v, %v, want %v", path, info.Mode(), err, want)
			}
		}
	}

	dir.Close()

	if left := here(t, parent); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestWriteKeepsToTheFolder(t *testing.T) {
	t.Parallel()

	root := newRoot(t)
	dir := open(t, root, root)
	inside := filepath.Join(dir.Path, "briefing.md")

	if err := dir.Write(inside, "first", 0o600); err != nil {
		t.Fatal(err)
	}

	for name, path := range map[string]string{
		"beside the folder":    filepath.Join(root, "briefing.md"),
		"above it":             filepath.Join(dir.Path, "..", "briefing.md"),
		"below it":             filepath.Join(dir.Path, "more", "briefing.md"),
		"a file that is there": inside,
	} {
		if err := dir.Write(path, "second", 0o600); err == nil {
			t.Errorf("%s: it was written", name)
		}
	}

	if content, err := os.ReadFile(inside); err != nil || string(content) != "first" {
		t.Errorf("the file holds %q, %v", content, err)
	}
}

func TestALiveRunIsKept(t *testing.T) {
	t.Parallel()

	root := newRoot(t)
	first := open(t, root, root)
	second := open(t, root, root)

	if first.Path == second.Path || !exists(t, first.Path) || !exists(t, second.Path) {
		t.Errorf("%s and %s are not two folders", first.Path, second.Path)
	}

	second.Close()

	if !exists(t, first.Path) || exists(t, second.Path) {
		t.Errorf("closing the second run left %v", here(t, root))
	}
}

// TestADeadRunIsRemoved kills a process that has a run, as nothing of its own cleans up
// after that. Its lock must go with it.
func TestADeadRunIsRemoved(t *testing.T) {
	t.Parallel()

	root := newRoot(t)
	settings := filepath.Join(root, "settings")

	if err := os.Mkdir(settings, 0o700); err != nil {
		t.Fatal(err)
	}

	running := exec.CommandContext(t.Context(), os.Args[0])

	running.Env = append(os.Environ(), runsIn+"="+root)

	stdin, err := running.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()

	stdout, err := running.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err = running.Start(); err != nil {
		t.Fatal(err)
	}

	line, err := bufio.NewReader(stdout).ReadString('\n')
	dead := strings.TrimSpace(line)

	if err != nil || !exists(t, filepath.Join(dead, "briefing.md")) {
		t.Fatalf("the run said %q, %v", line, err)
	}

	open(t, root, root)

	if !exists(t, dead) || len(here(t, settings)) != 1 {
		t.Error("the files of a run that lives were removed")
	}

	if err := open(t, root, root).Occupy(occupiedIn(filepath.Join(root, "workspace")), "You are Forge.", 0o400); err == nil {
		t.Error("the place of a run that lives was taken")
	}

	if err := running.Process.Kill(); err != nil {
		t.Fatal(err)
	}

	_ = running.Wait() // it was killed

	if !exists(t, dead) {
		t.Fatal("a killed run cleaned up after itself, so this shows nothing")
	}

	// A machine that is made again has the workspace, and nothing else of the dead run.
	workspace := filepath.Join(root, "workspace")
	next := open(t, root, root)

	if err := next.Occupy(occupiedIn(workspace), "You are Forge.", 0o400); err != nil {
		t.Fatal(err)
	}

	if content, err := os.ReadFile(occupiedIn(workspace)); err != nil || string(content) != "You are Forge." {
		t.Errorf("it holds %q, %v", content, err)
	}

	if exists(t, dead) || exists(t, dead+".lock") || len(here(t, settings)) != 0 {
		t.Errorf("a dead run is still there: %v, %v", here(t, root), here(t, settings))
	}
}

// TestOnlyRunsAreRemoved: the folder can hold what is not this package's.
func TestOnlyRunsAreRemoved(t *testing.T) {
	t.Parallel()

	root := newRoot(t)
	others := []string{"notes.lock", "run-0123456789abcdef.lock.txt", "run-0123456789ABCDEF.lock", "run-short.lock"}

	for _, name := range others {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// A folder without a lock is not known to be a run's.
	for _, name := range []string{"run-0123456789abcdef", "notes"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}

		others = append(others, name)
	}

	open(t, root, root).Close()

	left := here(t, root)

	slices.Sort(others)

	if !slices.Equal(left, others) {
		t.Errorf("left are %q, want %q", left, others)
	}
}

// TestRunsStartAtOnce has each run look for dead ones while others begin and end.
func TestRunsStartAtOnce(t *testing.T) {
	t.Parallel()

	root := newRoot(t)

	var starts sync.WaitGroup

	for range 8 {
		starts.Go(func() {
			for range 10 {
				dir, err := rundir.Open(root, root)
				if err != nil {
					t.Error(err)

					return
				}

				path := filepath.Join(dir.Path, "briefing.md")
				if err := dir.Write(path, dir.Path, 0o400); err != nil {
					t.Error(err)
				}

				if content, err := os.ReadFile(path); err != nil || string(content) != dir.Path {
					t.Errorf("a run that lives lost its file: %q, %v", content, err)
				}

				dir.Close()
			}
		})
	}

	starts.Wait()

	open(t, root, root).Close()

	if left := here(t, root); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// link makes a link, where this user may make one.
func link(t *testing.T, target, path string) {
	t.Helper()

	if err := os.Symlink(target, path); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("no links here: %v", err)
		}

		t.Fatal(err)
	}
}

// TestALinkIsNoPlaceForARun: whoever made it could lead the files elsewhere later.
func TestALinkIsNoPlaceForARun(t *testing.T) {
	t.Parallel()

	for name, linked := range map[string]string{"the folder of runs": "root/agent/runs", "one above it": "root/agent", "ours": "root"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			base := newRoot(t)
			at := filepath.Join(base, filepath.FromSlash(linked))

			target := filepath.Join(base, "elsewhere")
			for _, folder := range []string{target, filepath.Dir(at)} {
				if err := os.MkdirAll(folder, 0o700); err != nil {
					t.Fatal(err)
				}
			}

			link(t, target, at)

			root := filepath.Join(base, "root")

			dir, err := rundir.Open(root, filepath.Join(root, "agent", "runs"))
			if err == nil {
				dir.Close()
				t.Fatalf("a run was opened in %s", dir.Path)
			}

			if !strings.Contains(err.Error(), "is a link") {
				t.Errorf("the error is %v", err)
			}

			err = filepath.WalkDir(target, func(path string, entry os.DirEntry, err error) error {
				if err == nil && !entry.IsDir() {
					t.Errorf("something was written: %s", path)
				}

				return err
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
}

// TestNoLinkIsFollowed is about removing what a dead run left. Where a link is, only the
// link goes, if anything does.
func TestNoLinkIsFollowed(t *testing.T) {
	t.Parallel()

	const dead = "run-0123456789abcdef"

	root, precious := newRoot(t), newRoot(t)
	kept := filepath.Join(precious, "kept")

	if err := os.WriteFile(kept, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}

	write := func(name string) {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// A link in the place of a folder.
	write(dead + ".lock")
	link(t, precious, filepath.Join(root, dead))

	// A link in a folder.
	const other = "run-fedcba9876543210"

	write(other + ".lock")

	if err := os.Mkdir(filepath.Join(root, other), 0o700); err != nil {
		t.Fatal(err)
	}

	link(t, precious, filepath.Join(root, other, "in"))
	link(t, kept, filepath.Join(root, other, "file"))

	// A link in the place of a lock is no lock, and its folder nobody's.
	const third = "run-0011223344556677"

	link(t, kept, filepath.Join(root, third+".lock"))

	open(t, root, root).Close()

	if left := here(t, root); !slices.Equal(left, []string{third + ".lock"}) {
		t.Errorf("left are %q", left)
	}

	if content, err := os.ReadFile(kept); err != nil || string(content) != "kept" {
		t.Errorf("behind the link is %q, %v", content, err)
	}
}

func TestAFileIsLent(t *testing.T) {
	t.Parallel()

	root, settings := newRoot(t), newRoot(t)

	const theirs = "config.toml"
	if err := os.WriteFile(filepath.Join(settings, theirs), []byte("model = 1"), 0o600); err != nil {
		t.Fatal(err)
	}

	dir := open(t, root, root)
	path := lentBy(dir, settings)

	for name, wrong := range map[string]string{
		"a name of the person's": filepath.Join(settings, theirs),
		"no whole path":          filepath.Base(path),
	} {
		if err := dir.Lend(wrong, "x", 0o400); err == nil {
			t.Errorf("%s: it was written", name)
		}
	}

	// Windows puts no file in the place of one that is read-only.
	if err := dir.Lend(path, "You are Atlas.", 0o600); err != nil {
		t.Fatal(err)
	}

	// Codex writes what a person chooses by putting a new file in the place of this one.
	replaced := filepath.Join(settings, "new")
	if err := os.WriteFile(replaced, []byte("You are Atlas. More."), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(replaced, path); err != nil {
		t.Fatal(err)
	}

	dir.Close()

	if left := here(t, settings); !slices.Equal(left, []string{theirs}) || len(here(t, root)) != 0 {
		t.Errorf("left behind: %v, %v", left, here(t, root))
	}
}

func TestNothingIsLentWhereOthersCanWrite(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("who may write is not read there")
	}

	root, settings := newRoot(t), newRoot(t)
	if err := os.Chmod(settings, 0o770); err != nil {
		t.Fatal(err)
	}

	dir := open(t, root, root)
	if err := dir.Lend(lentBy(dir, settings), "You are Atlas.", 0o400); err == nil || len(here(t, settings)) != 0 {
		t.Errorf("it was written: %v, %v", err, here(t, settings))
	}
}

func TestAFolderIsOccupied(t *testing.T) {
	t.Parallel()

	root, workspace := newRoot(t), newRoot(t)
	path := occupiedIn(workspace)

	first, second := open(t, root, root), open(t, root, root)
	if err := first.Occupy(path, "You are Atlas.", 0o400); err != nil {
		t.Fatal(err)
	}

	if err := second.Occupy(path, "You are Forge.", 0o400); err == nil {
		t.Error("two runs have it at once")
	}

	second.Close()

	if content, err := os.ReadFile(path); err != nil || string(content) != "You are Atlas." {
		t.Errorf("it holds %q, %v", content, err)
	}

	first.Close()

	if left := here(t, workspace); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}

	// Each run finds it under the same name.
	if err := open(t, root, root).Occupy(path, "You are Forge.", 0o400); err != nil {
		t.Error(err)
	}
}

// TestNothingOfThePersonsIsReplaced: a folder of that name may be somebody's own.
func TestNothingOfThePersonsIsReplaced(t *testing.T) {
	t.Parallel()

	root, workspace := newRoot(t), newRoot(t)
	path := occupiedIn(workspace)
	theirs := filepath.Join(filepath.Dir(path), "notes.md")

	if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{theirs, path} {
		if err := os.WriteFile(name, []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	dir := open(t, root, root)
	if err := dir.Occupy(path, "You are Atlas.", 0o400); err == nil {
		t.Error("it was written")
	}

	dir.Close()

	for _, name := range []string{theirs, path} {
		if content, err := os.ReadFile(name); err != nil || string(content) != "mine" {
			t.Errorf("%s holds %q, %v", name, content, err)
		}
	}
}

// TestALoneFileOfThePersonsIsKept: it has the name of a run's, and no lock beside it.
func TestALoneFileOfThePersonsIsKept(t *testing.T) {
	t.Parallel()

	root, workspace := newRoot(t), newRoot(t)
	path := occupiedIn(workspace)

	if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}

	dir := open(t, root, root)
	if err := dir.Occupy(path, "You are Atlas.", 0o400); err == nil {
		t.Error("it was written")
	}

	dir.Close()

	if content, err := os.ReadFile(path); err != nil || string(content) != "mine" {
		t.Errorf("it holds %q, %v", content, err)
	}
}

// TestABriefingThatCannotBeRemovedKeepsItsLock: without the lock it would be taken for a
// person's, and refused for good.
func TestABriefingThatCannotBeRemovedKeepsItsLock(t *testing.T) {
	t.Parallel()

	root, workspace := newRoot(t), newRoot(t)
	path := occupiedIn(workspace)

	dir := open(t, root, root)
	if err := dir.Occupy(path, "You are Atlas.", 0o600); err != nil {
		t.Fatal(err)
	}

	// Nothing removes a folder that is not empty.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}

	dir.Close()

	if _, err := rundir.Vacate(path); err == nil {
		t.Error("it was said to be removed")
	}

	if !exists(t, filepath.Join(filepath.Dir(path), ".lock")) {
		t.Fatal("the lock is gone")
	}

	if err := os.Remove(filepath.Join(path, "x")); err != nil {
		t.Fatal(err)
	}

	if err := open(t, root, root).Occupy(path, "You are Forge.", 0o400); err != nil {
		t.Errorf("the next run was refused: %v", err)
	}
}

func TestOnlyADeadRunsPlaceIsVacated(t *testing.T) {
	t.Parallel()

	root, workspace := newRoot(t), newRoot(t)
	path := occupiedIn(workspace)

	if removed, err := rundir.Vacate(path); removed || err != nil {
		t.Errorf("nothing was there: %v, %v", removed, err)
	}

	dir := open(t, root, root)
	if err := dir.Occupy(path, "You are Atlas.", 0o400); err != nil {
		t.Fatal(err)
	}

	if removed, err := rundir.Vacate(path); removed || err == nil {
		t.Errorf("a living run has it: %v, %v", removed, err)
	}

	if content, err := os.ReadFile(path); err != nil || string(content) != "You are Atlas." {
		t.Errorf("it holds %q, %v", content, err)
	}

	dir.Close()

	// What a dead run leaves: the file, and a lock that nobody holds.
	if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{path, filepath.Join(filepath.Dir(path), ".lock")} {
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if removed, err := rundir.Vacate(path); !removed || err != nil {
		t.Errorf("a dead run's is still there: %v, %v", removed, err)
	}

	if left := here(t, workspace); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestNoLinkIsOccupied(t *testing.T) {
	t.Parallel()

	root, workspace, elsewhere := newRoot(t), newRoot(t), newRoot(t)
	path := occupiedIn(workspace)
	link(t, elsewhere, filepath.Dir(path))

	if err := open(t, root, root).Occupy(path, "You are Atlas.", 0o400); err == nil || len(here(t, elsewhere)) != 0 {
		t.Errorf("it was written: %v, %v", err, here(t, elsewhere))
	}
}

func TestNothingIsOccupiedWhereOthersCanWrite(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("who may write is not read there")
	}

	root, workspace := newRoot(t), newRoot(t)
	if err := os.Chmod(workspace, 0o770); err != nil {
		t.Fatal(err)
	}

	if err := open(t, root, root).Occupy(occupiedIn(workspace), "You are Atlas.", 0o400); err == nil || len(here(t, workspace)) != 0 {
		t.Errorf("it was written: %v, %v", err, here(t, workspace))
	}
}
