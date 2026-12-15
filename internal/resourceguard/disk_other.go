//go:build !(linux || darwin || freebsd)

package resourceguard

import (
	"errors"
	"fmt"
)

// FilesystemHasRoom reports errors.ErrUnsupported on this platform.
func FilesystemHasRoom(string, int64) error {
	return fmt.Errorf("measure spool filesystem capacity: %w", errors.ErrUnsupported)
}
