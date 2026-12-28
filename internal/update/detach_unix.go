//go:build !windows

package update

import "syscall"

// detached gives the process a session of its own, so closing the terminal does
// not end it.
func detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
