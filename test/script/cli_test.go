package script_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/rogpeppe/go-internal/testscript"
)

// The editions of the program (docs/decisions/0007). A test runs with both.
const (
	full = "full"
	slim = "slim"
)

// builds makes each edition when a test first needs it.
var builds = map[string]func() (string, error){
	full: sync.OnceValues(func() (string, error) { return build(full) }),
	slim: sync.OnceValues(func() (string, error) { return build(slim, "-tags", "slim") }),
}

var binDir string

func TestMain(m *testing.M) { os.Exit(runTests(m)) }

// runTests removes the binaries that the tests built. They are about 100 MB, and /tmp can
// be memory, so what every run leaves behind adds up.
func runTests(m *testing.M) int {
	var err error

	binDir, err = os.MkdirTemp("", "musher-script-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "make a directory for the test binaries:", err)

		return 1
	}

	defer func() {
		if err := os.RemoveAll(binDir); err != nil {
			fmt.Fprintln(os.Stderr, "remove the test binaries:", err)
		}
	}()

	return m.Run()
}

// forEachEdition runs a test with the binary of each edition. The slim one is released for
// Linux alone.
func forEachEdition(t *testing.T, test func(t *testing.T, edition, binary string)) {
	t.Helper()

	for edition, built := range builds {
		if edition == slim && runtime.GOOS != "linux" {
			continue
		}

		t.Run(edition, func(t *testing.T) {
			t.Parallel()

			binary, err := built()
			if err != nil {
				t.Fatal(err)
			}

			test(t, edition, binary)
		})
	}
}

func TestCLI(t *testing.T) {
	t.Parallel()
	runScripts(t, "testdata/script")
}

func TestDocs(t *testing.T) {
	t.Parallel()
	runScripts(t, "testdata/docs")
}

// runScripts runs every script with both editions. One that needs a command the slim
// edition lacks begins with a [slim] skip that says so.
func runScripts(t *testing.T, dir string) {
	t.Helper()

	forEachEdition(t, func(t *testing.T, edition, binary string) {
		t.Helper()

		testscript.Run(t, testscript.Params{
			Dir:                 dir,
			RequireExplicitExec: true,
			Setup:               func(env *testscript.Env) error { return setupCLI(env, binary) },
			Condition: func(name string) (bool, error) {
				if builds[name] == nil {
					return false, repoerrors.Errorf("no condition %q", name)
				}

				return name == edition, nil
			},
		})
	})
}

func setupCLI(env *testscript.Env, binary string) error {
	homeDir := filepath.Join(env.WorkDir, "home")
	configDir := filepath.Join(env.WorkDir, "config")
	dataDir := filepath.Join(env.WorkDir, "data")
	cacheDir := filepath.Join(env.WorkDir, "cache")
	stateDir := filepath.Join(env.WorkDir, "state")

	for _, dir := range []string{homeDir, configDir, dataDir, cacheDir, stateDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return repoerrors.Errorf("create test dir %s: %w", dir, err)
		}
	}

	env.Setenv("HOME", homeDir)
	env.Setenv("MUSHER_CONFIG_HOME", configDir)
	env.Setenv("MUSHER_DATA_HOME", dataDir)
	env.Setenv("MUSHER_CACHE_HOME", cacheDir)
	env.Setenv("MUSHER_STATE_HOME", stateDir)
	env.Setenv("MUSHER_BIN", binary)
	env.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")

	return nil
}

func build(edition string, flags ...string) (string, error) {
	root, err := repoRoot()
	if err != nil {
		return "", err
	}

	binary := filepath.Join(binDir, "musher-"+edition)
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}

	args := append(append([]string{"build"}, flags...), "-o", binary, "./cmd/musher")
	cmd := exec.CommandContext(context.Background(), "go", args...)
	cmd.Dir = root

	if output, err := cmd.CombinedOutput(); err != nil {
		return "", repoerrors.Errorf("build the %s edition: %w\n%s", edition, err, output)
	}

	return binary, nil
}

func repoRoot() (string, error) {
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		return "", repoerrors.Errorf("resolve test file path")
	}

	return filepath.Clean(filepath.Join(filepath.Dir(filename), "..", "..")), nil
}
