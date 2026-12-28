package projecttest

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

// Dir is a new directory of that name with those files, for init to work in.
func Dir(t *testing.T, name string, files ...string) string {
	t.Helper()

	root := t.TempDir()

	made := map[string]string{name + "/.keep": "FROM scratch\n"}
	for _, file := range files {
		made[name+"/"+file] = "FROM scratch\n"
	}

	testutil.WriteTree(t, root, made)

	return filepath.Join(root, name)
}

// NoPin fails a test that asks a registry for a digest when it should not.
func NoPin(context.Context, string) (string, error) {
	return "", clierrors.Errorf("pin must not be called")
}

// Tree is every file under a directory, by its path with forward slashes.
func Tree(t *testing.T, dir string) map[string]string {
	t.Helper()

	files := map[string]string{}

	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		inside, err := filepath.Rel(dir, path)
		if err != nil {
			return clierrors.Errorf("place %s: %w", path, err)
		}

		raw, err := os.ReadFile(path) //nolint:gosec // a test's own directory
		if err != nil {
			return clierrors.Errorf("read a file: %w", err)
		}

		files[filepath.ToSlash(inside)] = string(raw)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return files
}

// StagingFile is a musher.yaml that sets what a project cannot hold.
const StagingFile = `apiVersion: musher.dev/v1
kind: App
# Runs in staging first.
metadata: {name: shop}
spec:
  environment: staging
  replicas: 2
  workload:
    build:
      repository: ghcr.io/acme/shop
      dockerfile: Dockerfile
      secrets: {TOKEN: {file: token.txt}}
    endpoints: {http: {targetPort: 3000}}
`
