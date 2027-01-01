package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestChanceChoosesNoSetting reads files again and again in which a setting stands twice.
// viper read them one way or the other, so they are no samples.
func TestChanceChoosesNoSetting(t *testing.T) {
	for name, content := range map[string]string{
		"with its dots and in a group": "deploy:\n  api.url: dots\n  api:\n    url: group\n    retries: 1\n",
		"as a setting and as a group":  "deploy.size: small\ndeploy:\n  size:\n    a: 1\n",
		"a number and the same text":   "foo:\n  1: number\n  \"1\": text\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := isolateConfig(t)
			writeSample(t, dir, "config.yaml", content)

			first := Load().All()
			for range 100 {
				if again := Load().All(); !reflect.DeepEqual(again, first) {
					t.Fatalf("read as %v, and then as %v", first, again)
				}
			}
		})
	}
}

// FuzzReadFile: no file makes a command crash, however broken it is.
func FuzzReadFile(f *testing.F) {
	for _, content := range yamlFiles {
		f.Add([]byte(content))
	}

	path := filepath.Join(f.TempDir(), "config.yaml")

	f.Fuzz(func(t *testing.T, content []byte) {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}

		read, err := readFile(path)
		if err != nil {
			return
		}

		file := newSettings()
		file.file = read

		for key := range defaults {
			value := file.get(key)
			_, _, _ = toText(value), toNumber(value), toBool(value)
		}

		if err := writeFile(path, file.all()); err != nil {
			t.Logf("not written: %v", err)
		}
	})
}
