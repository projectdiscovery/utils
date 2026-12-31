package stringsutil

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLongestRepeatingSequenceNoRepeat(t *testing.T) {
	res := LongestRepeatingSequence("abcdef")
	require.Equal(t, "", res.Sequence)
	require.Equal(t, 0, res.Count, "empty sequence must not report a bogus count")

	res = LongestRepeatingSequence("abcabc")
	require.Equal(t, "abc", res.Sequence)
	require.Equal(t, 2, res.Count)
}
