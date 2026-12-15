//go:build linux || darwin || freebsd

package plugins

import (
	"os"
	"syscall"
)

const eventSpoolSupported = true

func lockEventSpool(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}

func unlockEventSpool(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
