//go:build linux || darwin

package agenthealth

import (
	"io/fs"
	"os"
	"syscall"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

func readVolume(place string) (volume, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(place, &stat); err != nil {
		return volume{}, repoerrors.Errorf("read the disk: %w", err)
	}

	block := uint64(stat.Bsize)

	return volume{size: stat.Blocks * block, free: stat.Bavail * block, files: stat.Files, freeFiles: stat.Ffree}, nil
}

// isOwn reports whether a file is this user's. Without XDG_RUNTIME_DIR the runtime
// directory is below /tmp, where anybody on the machine can make it first.
func isOwn(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)

	return ok && int(stat.Uid) == os.Getuid()
}
