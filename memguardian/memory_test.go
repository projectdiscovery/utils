package memguardian

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSysInfoUsedRam(t *testing.T) {
	// the result must not depend on the unit of the values
	for _, unit := range []uint64{1, 4096} {
		si := &SysInfo{totalRam: 1000, freeRam: 750, Unit: unit}
		require.Equal(t, 250*unit, si.UsedRam())
		require.InDelta(t, 25, si.UsedPercent(), 0.001)
	}
}

func TestUsedRamMatchesRatio(t *testing.T) {
	si, err := GetSysInfo()
	require.NoError(t, err)
	require.NotZero(t, si.TotalRam())
	require.NotZero(t, si.UsedRam())
	require.LessOrEqual(t, si.UsedRam(), si.TotalRam())
	require.InDelta(t, si.UsedPercent(), 100*float64(si.UsedRam())/float64(si.TotalRam()), 2)
}
