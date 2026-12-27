package memguardian

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadMemInfo(t *testing.T) {
	tests := []struct {
		name, content    string
		total, available uint64
		fails            bool
	}{
		{"page cache is available", "MemTotal:       16000 kB\nMemFree:          500 kB\nMemAvailable:   14000 kB\nCached:         13500 kB\nHugePages_Total:       0\n", 16000 << 10, 14000 << 10, false},
		{"nothing available", "MemTotal: 16000 kB\nMemAvailable: 0 kB\n", 16000 << 10, 0, false},
		{"kernel without MemAvailable", "MemTotal: 16000 kB\nMemFree: 500 kB\n", 0, 0, true},
		{"more available than total", "MemTotal: 16000 kB\nMemAvailable: 16001 kB\n", 0, 0, true},
		{"empty", "", 0, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "meminfo")
			require.NoError(t, os.WriteFile(path, []byte(tt.content), 0600))
			total, available, err := readMemInfo(path)
			require.Equal(t, tt.fails, err != nil, "%v", err)
			require.Equal(t, tt.total, total)
			require.Equal(t, tt.available, available)
		})
	}

	_, _, err := readMemInfo(filepath.Join(t.TempDir(), "missing"))
	require.Error(t, err)
}

func TestPageCacheIsNotUsedRam(t *testing.T) {
	path := filepath.Join(t.TempDir(), "meminfo")
	require.NoError(t, os.WriteFile(path, []byte("MemTotal: 16000 kB\nMemFree: 500 kB\nMemAvailable: 12000 kB\nCached: 11500 kB\n"), 0600))

	si, err := getSysInfoFrom(path)
	require.NoError(t, err)
	require.EqualValues(t, 16000<<10, si.TotalRam())
	require.EqualValues(t, 4000<<10, si.UsedRam())
	require.InDelta(t, 25, si.UsedPercent(), 0.001)

	// sysinfo is used without the file
	si, err = getSysInfoFrom(filepath.Join(t.TempDir(), "missing"))
	require.NoError(t, err)
	require.NotZero(t, si.UsedRam())
	require.LessOrEqual(t, si.UsedRam(), si.TotalRam())
}
