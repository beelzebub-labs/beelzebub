//go:build !(linux || darwin || freebsd)

package plugins

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDurableEventsUnsupported(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "events")
	_, err := NewDurableEvents("http://synthetic.invalid", "synthetic-token", directory, 0, 0)
	require.ErrorIs(t, err, errors.ErrUnsupported)
	require.NoDirExists(t, directory)
}
