//go:build windows

package update

import "syscall"

// Windows process creation flags that package syscall does not name.
const (
	detachedProcess       = 0x00000008
	createNewProcessGroup = 0x00000200
)

// detached gives the process no console, so closing the terminal does not end it.
func detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: detachedProcess | createNewProcessGroup}
}
