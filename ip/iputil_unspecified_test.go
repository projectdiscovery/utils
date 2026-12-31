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
		"64:ff9b:1:ffff:ffff:ffff:ffff:ffff",
	} {
		require.True(t, IsInternal(addr), "expected IsInternal(%q) to be true", addr)
		require.True(t, IsInIpv6List(addr), "expected IsInIpv6List(%q) to be true", addr)
	}
	// Global IPv6 addresses, including those just outside the new ranges,
	// must remain non-internal.
	for _, addr := range []string{
		"2606:4700:4700::1111",
		"::2",
		"64:ff9b:2::1",
		"64:ff9b:0:ffff::1",
	} {
		require.False(t, IsInternal(addr), "expected IsInternal(%q) to be false", addr)
		require.False(t, IsInIpv6List(addr), "expected IsInIpv6List(%q) to be false", addr)
	}
}
