//go:build linux || darwin

package computer

import "syscall"

// diskSize is the size in bytes of the disk that holds a folder, or 0.
func diskSize(folder string) uint64 {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(folder, &stat); err != nil {
		return 0
	}

	return stat.Blocks * uint64(stat.Bsize)
}
