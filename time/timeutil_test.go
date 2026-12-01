package timeutil

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRFC3339ToTime(t *testing.T) {
	orig := time.Now()
	// converts back
	tt, err := RFC3339ToTime(orig.Format(time.RFC3339))
	require.Nil(t, err, "couldn't parse string time")
	require.Equal(t, orig.Unix(), tt.Unix(), "times don't match")
}

func TestMsToTime(t *testing.T) {
	// TBD in chaos + bbsh
}

func TestSToTime(t *testing.T) {
	// TBD in chaos + bbsh
}

func TestParseDuration(t *testing.T) {
	tt, err := ParseDuration("2d")
	require.Nil(t, err, "couldn't parse duration")
	require.Equal(t, time.Hour*24*2, tt, "times don't match")

	tt, err = ParseDuration("2")
	require.Nil(t, err, "couldn't parse duration")
	require.Equal(t, time.Second*2, tt, "times don't match")
}

func TestParseDurationDays(t *testing.T) {
	tests := map[string]time.Duration{
		"1d12h":  36 * time.Hour,
		"1.5d":   36 * time.Hour,
		"2d":     48 * time.Hour,
		"2D":     48 * time.Hour,
		"-1d":    -24 * time.Hour,
		"1d30m":  24*time.Hour + 30*time.Minute,
		"90":     90 * time.Second,
		"1h30m":  90 * time.Minute,
		"0.5d6h": 18 * time.Hour,
	}
	for in, want := range tests {
		got, err := ParseDuration(in)
		require.NoError(t, err, in)
		require.Equal(t, want, got, in)
	}
	for _, in := range []string{"d", "1w", "xd", "1dd", ""} {
		_, err := ParseDuration(in)
		require.Error(t, err, in)
	}
}
