//go:build !linux && !darwin

package agenthealth

import "io/fs"

func readVolume(string) (volume, error) { return volume{}, errUnreadable }

func memoryIsLow() (bool, error) { return false, errUnreadable }

// isOwn is true here: the runtime directory is below the user's own temporary one.
func isOwn(fs.FileInfo) bool { return true }
