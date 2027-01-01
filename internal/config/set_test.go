package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSetWritesTheFileThatIsRead has every name that the base file may have at once, and
// takes away the one that is read until none is left. Beside each, what it holds stays.
func TestSetWritesTheFileThatIsRead(t *testing.T) {
	names := []string{
		"config.json", "config.toml", "config.yaml", "config.yml", "config.properties", "config.props", "config.prop",
		"config.hcl", "config.tfvars", "config.dotenv", "config.env", "config.ini", "config",
	}

	dir := isolateConfig(t)
	for _, name := range names {
		writeSample(t, dir, name, `{"context": {"organization": "`+name+`"}, "foo": 1}`)
	}

	for index, name := range names {
		if err := Load().Set("deploy.size", "small"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if cfg := Load(); cfg.DeploySize() != "small" || cfg.Organization() != name || cfg.GetInt("foo") != 1 {
			t.Errorf("after a change of %s it reads %v", name, cfg.All())
		}

		written, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}

		if isJSON := strings.HasPrefix(string(written), "{"); isJSON != (name == "config.json") {
			t.Errorf("%s became %s", name, written)
		}

		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}

		if len(entries) != len(names)-index {
			t.Fatalf("a change of %s left %d files, want %d", name, len(entries), len(names)-index)
		}

		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}

// TestSetRefusesAFileInAnotherFormat: it is read as YAML and cannot be, so a value
// written beside it would never be read.
func TestSetRefusesAFileInAnotherFormat(t *testing.T) {
	const content = "[api]\nurl = \"https://x\"\n"

	dir := isolateConfig(t)
	writeSample(t, dir, "config.toml", content)

	err := Load().Set("deploy.size", "small")
	if err == nil || !strings.Contains(err.Error(), "config.toml") {
		t.Errorf("Set = %v, want an error that names the file", err)
	}

	if written, readErr := os.ReadFile(filepath.Join(dir, "config.toml")); readErr != nil || string(written) != content {
		t.Errorf("the file became %q (%v)", written, readErr)
	}

	if _, err := os.Stat(filepath.Join(dir, "config.yaml")); err == nil {
		t.Error("a second file was written")
	}
}

// TestSetInAFolderWithAVariable writes where the base file is read.
func TestSetInAFolderWithAVariable(t *testing.T) {
	root := isolateConfig(t)
	t.Setenv("MUSHER_SAMPLE", "filled")
	t.Setenv("MUSHER_CONFIG_HOME", filepath.Join(root, "$MUSHER_SAMPLE"))

	if err := Load().Set("deploy.size", "small"); err != nil {
		t.Fatal(err)
	}

	if got := Load().DeploySize(); got != "small" {
		t.Errorf("read %q after it was set", got)
	}
}
