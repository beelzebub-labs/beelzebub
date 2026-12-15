package resourceguard

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMemoryUsageBoundary(t *testing.T) {
	for _, tc := range []struct {
		total, available  uint64
		pressure, invalid bool
	}{
		{100, 21, false, false}, {100, 20, true, false}, {100, 19, true, false},
		{100, 0, true, false}, {101, 21, true, false}, {101, 22, false, false},
		{math.MaxUint64, math.MaxUint64 / 4, false, false},
		{0, 0, false, true}, {100, 101, false, true},
	} {
		err := checkMemory(tc.total, tc.available)

		if tc.invalid {
			require.Error(t, err)
			require.NotErrorIs(t, err, ErrMemoryPressure)
		} else if tc.pressure {
			require.ErrorIs(t, err, ErrMemoryPressure)
		} else {
			require.NoError(t, err)
		}
	}
}
