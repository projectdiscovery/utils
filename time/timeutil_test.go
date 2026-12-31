package timeutil

import (
	"encoding/json"
	"math"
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
		"0.7d":   16*time.Hour + 48*time.Minute,
		"0.1d":   2*time.Hour + 24*time.Minute,
		"1.d":    24 * time.Hour,
		".5d":    12 * time.Hour,
		"0.3d":   7*time.Hour + 12*time.Minute,
		"1h2d":   49 * time.Hour,
		"1.5":    1500 * time.Millisecond,
		"0.25":   250 * time.Millisecond,
		".5":     500 * time.Millisecond,
		"5.":     5 * time.Second,
		"-1.5":   -1500 * time.Millisecond,
		"+5":     5 * time.Second,
	}
	for in, want := range tests {
		got, err := ParseDuration(in)
		require.NoError(t, err, in)
		require.Equal(t, want, got, in)
	}
	for _, in := range []string{"d", "1w", "xd", "1dd", "", "1..5d", "1.5.5d", "1..5d6h", "1d1..5d", ".d", "-", "1000000d", ".", "1.5.5", "1e3"} {
		_, err := ParseDuration(in)
		require.Error(t, err, in)
	}
}

func TestMsToTimeAcceptsNumericTypes(t *testing.T) {
	want := time.UnixMilli(1700000000123)
	for _, v := range []interface{}{
		int64(1700000000123), int(1700000000123), uint64(1700000000123), uint(1700000000123),
		float64(1700000000123), json.Number("1700000000123"), "1700000000123",
	} {
		require.True(t, MsToTime(v).Equal(want), "%T %v gave %v", v, v, MsToTime(v))
	}
	require.True(t, MsToTime(int32(5)).Equal(time.UnixMilli(5)))
	require.True(t, MsToTime(int64(-1500)).Equal(time.UnixMilli(-1500)))
	for _, v := range []interface{}{"abc", nil, true, math.NaN()} {
		require.True(t, MsToTime(v).IsZero(), "%T %v", v, v)
	}
}

func TestSToTimeAcceptsNumericTypes(t *testing.T) {
	want := time.Unix(1700000000, 0)
	for _, v := range []interface{}{
		int64(1700000000), int(1700000000), uint64(1700000000), uint32(1700000000),
		float64(1700000000), json.Number("1700000000"), "1700000000",
	} {
		require.True(t, SToTime(v).Equal(want), "%T %v gave %v", v, v, SToTime(v))
	}
}

func TestToTimeRejectsUint64AboveMaxInt64(t *testing.T) {
	for _, v := range []interface{}{uint64(math.MaxUint64), "18446744073709551615", json.Number("0xffffffffffffffff")} {
		require.True(t, MsToTime(v).IsZero(), "%T %v gave %v", v, v, MsToTime(v))
		require.WithinDuration(t, time.Now(), SToTime(v), time.Minute, "%T %v", v, v)
	}
}
