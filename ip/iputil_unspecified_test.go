package iputil

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIPv6UnspecifiedAndLocalTranslationInternal(t *testing.T) {
	for _, addr := range []string{
		"::",
		"0000:0000:0000:0000:0000:0000:0000:0000",
		"64:ff9b:1::1",
	} {
		require.True(t, IsInternal(addr), "expected IsInternal(%q) to be true", addr)
		require.True(t, IsInIpv6List(addr), "expected IsInIpv6List(%q) to be true", addr)
	}
	// Existing global IPv6 addresses must remain non-internal.
	require.False(t, IsInternal("2606:4700:4700::1111"))
	require.False(t, IsInIpv6List("2606:4700:4700::1111"))
}
