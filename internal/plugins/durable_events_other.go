//go:build !(linux || darwin || freebsd)

package plugins

import (
	"errors"
	"os"
)

const eventSpoolSupported = false

func lockEventSpool(*os.File) error   { return errors.ErrUnsupported }
func unlockEventSpool(*os.File) error { return nil }
