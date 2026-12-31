package iputil

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// IsInIpv4List must report whether an IP belongs to one of the declared
// internal IPv4 ranges, not whether the query is a substring of a range
// string.
func TestIsInIpv4List(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		// inside declared ranges
		{"10.0.0.1", true},
		{"10.255.255.255", true},
		{"192.168.1.5", true},
		{"172.16.0.1", true},
		{"127.0.0.1", true},
		{"169.254.0.1", true},
		// outside every range
		{"8.8.8.8", false},
		{"192.167.1.1", false},
		{"172.32.0.1", false},
		// 0.0.0.0/8 is a declared range (current network)
		{"0.0.0.0", true},
		// garbage must not substring-match a range string
		{"0/16", false},
		{"1", false},
		{"not-an-ip", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			require.Equal(t, tt.want, IsInIpv4List(tt.input))
		})
	}
}

func TestIsInIpv6List(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"::1", true},
		{"fc00::1", true},
		{"fd00::1", true},
		{"fe80::1", true},
		{"2001:db8::1", true},
		{"2001:4860:4860::8888", false},
		{"8.8.8.8", false},
		{"not-an-ip", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			require.Equal(t, tt.want, IsInIpv6List(tt.input))
		})
	}
}
