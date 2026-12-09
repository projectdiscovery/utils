package fileutil

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSafeOpenWriteTruncates(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f.txt")
	require.NoError(t, os.WriteFile(p, []byte("abcdefghij"), 0644))

	f, err := SafeOpenWrite(p)
	require.NoError(t, err)
	_, err = f.WriteString("xyz")
	require.NoError(t, err)
	require.NoError(t, f.Close())

	got, err := os.ReadFile(p)
	require.NoError(t, err)
	require.Equal(t, "xyz", string(got), "write mode must truncate, stale bytes remained")
}
