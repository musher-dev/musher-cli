//go:build linux || darwin

package computer

import "syscall"

// diskSize is the size in bytes of the disk that holds a folder, or 0.
func diskSize(folder string) uint64 {
	size, _ := disk(folder)

	return size
}

// diskUsage is what is in use of that disk. What is kept back for the system is not.
func diskUsage(folder string) Amount {
	size, free := disk(folder)
	if size == 0 {
		return Amount{}
	}

	return amountOf(size, size-min(free, size))
}

func disk(folder string) (size, free uint64) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(folder, &stat); err != nil {
		return 0, 0
	}

	block := uint64(stat.Bsize)

	return stat.Blocks * block, stat.Bfree * block
}
