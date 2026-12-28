//go:build !linux

package service

// Hide does nothing here: only Linux is asked to keep other processes out.
func Hide() error { return nil }
