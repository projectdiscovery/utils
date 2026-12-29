package wildcard

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	sliceutil "github.com/projectdiscovery/utils/slice"
	"github.com/stretchr/testify/require"
)

func TestGenerateWildcardPermutations(t *testing.T) {
	var tests = []struct {
		subdomain string
		domain    string
		expected  []string
	}{
		{"test", "example.com", []string{"*.example.com"}},
		{"abc.test", "example.com", []string{"*.example.com", "*.test.example.com"}},
		{"xyz.abc.test", "example.com", []string{"*.example.com", "*.test.example.com", "*.abc.test.example.com"}},
	}
	for _, test := range tests {
		t.Run(fmt.Sprintf("%s.%s", test.subdomain, test.domain), func(t *testing.T) {
			result := generateWildcardPermutations(test.subdomain, test.domain)
			require.Equal(t, test.expected, result)
		})
	}
}

func TestResolverLookupHostSkipsUnknownDomain(t *testing.T) {
	resolver := NewResolver([]string{"example.com"}, func(host string) ([]string, error) {
		t.Fatalf("unexpected lookup for %s", host)
		return nil, nil
	})

	isWildcard, wildcards := resolver.LookupHost("www.other.com", []string{"1.1.1.1"})
	require.False(t, isWildcard)
	require.Nil(t, wildcards)
}

func TestResolverLookupHostReturnsCachedWildcardIPs(t *testing.T) {
	resolver := NewResolver([]string{"example.com"}, func(host string) ([]string, error) {
		return []string{"1.1.1.1", "2.2.2.2"}, nil
	})

	isWildcard, wildcards := resolver.LookupHost("www.example.com", []string{"1.1.1.1"})
	require.True(t, isWildcard)
	require.Equal(t, map[string]struct{}{"1.1.1.1": {}, "2.2.2.2": {}}, wildcards)
	require.Equal(t, wildcards, resolver.GetAllWildcardIPs())
}

func TestResolverLookupHostReturnsObservedWildcardIPsForNonMatch(t *testing.T) {
	resolver := NewResolver([]string{"example.com"}, func(host string) ([]string, error) {
		if host == "www.example.com" {
			return []string{"3.3.3.3"}, nil
		}
		return []string{"1.1.1.1", "2.2.2.2"}, nil
	})

	isWildcard, wildcards := resolver.LookupHost("www.example.com", []string{"3.3.3.3"})
	require.False(t, isWildcard)
	require.Equal(t, map[string]struct{}{"1.1.1.1": {}, "2.2.2.2": {}}, wildcards)
}

func TestResolverLookupHostReprobesCachedWildcard(t *testing.T) {
	var count atomic.Int32
	resolver := NewResolver([]string{"example.com"}, func(host string) ([]string, error) {
		c := count.Add(1)
		if c == 1 {
			return []string{"1.1.1.1"}, nil
		}
		return []string{"1.1.1.1", "2.2.2.2"}, nil
	})

	isWildcard, _ := resolver.LookupHost("www.example.com", []string{"1.1.1.1"})
	require.True(t, isWildcard)

	isWildcard, wildcards := resolver.LookupHost("api.example.com", []string{"2.2.2.2"})
	require.True(t, isWildcard)
	require.Contains(t, wildcards, "2.2.2.2")
}

func TestResolverLookupHostRevalidatesCurrentHost(t *testing.T) {
	hostLookups := 0
	resolver := NewResolver([]string{"example.com"}, func(host string) ([]string, error) {
		if host == "target.example.com" {
			hostLookups++
			if hostLookups < 3 {
				return []string{"3.3.3.3"}, nil
			}
			return []string{"2.2.2.2"}, nil
		}
		return []string{"2.2.2.2"}, nil
	})

	isWildcard, wildcards := resolver.LookupHost("target.example.com", []string{"3.3.3.3"})
	require.True(t, isWildcard)
	require.Contains(t, wildcards, "2.2.2.2")
	require.Equal(t, 3, hostLookups)
}

func TestResolverLookupHostIgnoresProbeErrors(t *testing.T) {
	resolver := NewResolver([]string{"example.com"}, func(host string) ([]string, error) {
		return nil, errors.New("lookup failed")
	})

	isWildcard, wildcards := resolver.LookupHost("www.example.com", []string{"1.1.1.1"})
	require.False(t, isWildcard)
	require.Empty(t, wildcards)
}

func TestResolverLookupHostDoesNotCacheProbeErrorsAsNormal(t *testing.T) {
	var probeCalls atomic.Int32
	resolver := NewResolver([]string{"example.com"}, func(host string) ([]string, error) {
		switch host {
		case "target.example.com", "api.example.com":
			return []string{"1.1.1.1"}, nil
		default:
			if strings.HasSuffix(host, ".example.com") {
				c := probeCalls.Add(1)
				if c <= DefaultWildcardProbeCount {
					return nil, errors.New("temporary failure")
				}
				return []string{"1.1.1.1"}, nil
			}
			return nil, nil
		}
	})

	isWildcard, wildcards := resolver.LookupHost("target.example.com", []string{"1.1.1.1"})
	require.False(t, isWildcard)
	require.Empty(t, wildcards)

	isWildcard, wildcards = resolver.LookupHost("api.example.com", []string{"1.1.1.1"})
	require.True(t, isWildcard)
	require.Equal(t, map[string]struct{}{"1.1.1.1": {}}, wildcards)
}

// Every sequence of probe results is checked: the host is recognized unless all
// the probes fail.
func TestResolverLookupHostSurvivesFailedProbes(t *testing.T) {
	for failures := range 1 << DefaultWildcardProbeCount {
		var probeCalls atomic.Int32
		resolver := NewResolver([]string{"example.com"}, func(host string) ([]string, error) {
			if host != "target.example.com" {
				if call := probeCalls.Add(1) - 1; failures&(1<<call) != 0 {
					return nil, errors.New("temporary failure")
				}
			}
			return []string{"1.1.1.1"}, nil
		})

		isWildcard, _ := resolver.LookupHost("target.example.com", []string{"1.1.1.1"})
		allFailed := failures == 1<<DefaultWildcardProbeCount-1
		require.Equal(t, !allFailed, isWildcard, "failed probes %03b", failures)
	}
}

// A level whose probes all fail costs a full round once, then one lookup per host.
func TestResolverLookupHostFailedLevelAskedOncePerHost(t *testing.T) {
	var calls atomic.Int32
	resolver := NewResolver([]string{"example.com"}, func(host string) ([]string, error) {
		calls.Add(1)
		return nil, errors.New("servfail")
	})

	for i := 0; i < 10; i++ {
		before := calls.Load()
		isWildcard, _ := resolver.LookupHost(fmt.Sprintf("h%d.example.com", i), []string{"1.1.1.1"})
		require.False(t, isWildcard)
		want := int32(1)
		if i == 0 {
			want = DefaultWildcardProbeCount
		}
		require.Equal(t, want, calls.Load()-before, "host %d", i)
	}
	_, normal := resolver.levelAnswersNormalCache.Get("*.example.com")
	require.False(t, normal)
}

// A level that recovers after failing is detected, and runs all its probes.
func TestResolverLookupHostFailedLevelRecovers(t *testing.T) {
	var failing atomic.Bool
	failing.Store(true)
	var probeCalls atomic.Int32
	resolver := NewResolver([]string{"example.com"}, func(host string) ([]string, error) {
		if host == "target.example.com" {
			return []string{"1.1.1.1"}, nil
		}
		probeCalls.Add(1)
		if failing.Load() {
			return nil, errors.New("servfail")
		}
		return []string{"1.1.1.1"}, nil
	})

	isWildcard, _ := resolver.LookupHost("a.example.com", []string{"1.1.1.1"})
	require.False(t, isWildcard)

	failing.Store(false)
	probeCalls.Store(0)
	isWildcard, _ = resolver.LookupHost("target.example.com", []string{"1.1.1.1"})
	require.True(t, isWildcard)
	require.Equal(t, int32(DefaultWildcardProbeCount), probeCalls.Load())
}

// A first probe that fails on a new level is still retried.
func TestResolverLookupHostFirstProbeFailureRetried(t *testing.T) {
	var probeCalls atomic.Int32
	resolver := NewResolver([]string{"example.com"}, func(host string) ([]string, error) {
		if host == "target.example.com" {
			return []string{"1.1.1.1"}, nil
		}
		if probeCalls.Add(1) == 1 {
			return nil, errors.New("timeout")
		}
		return []string{"1.1.1.1"}, nil
	})
	isWildcard, _ := resolver.LookupHost("target.example.com", []string{"1.1.1.1"})
	require.True(t, isWildcard)
	require.Equal(t, int32(DefaultWildcardProbeCount), probeCalls.Load())
}

func TestRegistrableRoot(t *testing.T) {
	tests := []struct {
		name string
		host string
		root string
		ok   bool
	}{
		{name: "fqdn", host: "WWW.Example.COM.", root: "example.com", ok: true},
		{name: "multi level suffix", host: "Api.Foo.Co.Uk.", root: "foo.co.uk", ok: true},
		{name: "wildcard input", host: "*.sub.example.com", root: "example.com", ok: true},
		{name: "ip address", host: net.ParseIP("127.0.0.1").String(), ok: false},
		{name: "invalid host", host: "localhost", ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, ok := RegistrableRoot(tt.host)
			require.Equal(t, tt.ok, ok)
			require.Equal(t, tt.root, root)
		})
	}
}

func TestNewResolverWithDomainsSharesDomainSlice(t *testing.T) {
	domains := sliceutil.NewSyncSlice[string]()
	domains.Append("example.com")
	resolver := NewResolverWithDomains(domains, func(host string) ([]string, error) {
		return []string{"1.1.1.1"}, nil
	})

	domains.Append("example.org")
	isWildcard, _ := resolver.LookupHost("www.example.org", []string{"1.1.1.1"})
	require.True(t, isWildcard)
}

// A host can answer with a wildcard address and an address of its own. The
// wildcard did not create that second address, so the host exists and must not
// be reported as wildcard: consumers drop wildcard answers, and dropping this
// one loses a host that resolves.
func TestResolverLookupHostKeepsAHostWithItsOwnAddress(t *testing.T) {
	resolver := NewResolver([]string{"example.com"}, func(host string) ([]string, error) {
		// the host answers with the wildcard address and one of its own; every
		// probe of a random name answers with the wildcard set only
		if host == "www.example.com" {
			return []string{"1.1.1.1", "9.9.9.9"}, nil
		}
		return []string{"1.1.1.1", "2.2.2.2"}, nil
	})

	isWildcard, _ := resolver.LookupHost("www.example.com", []string{"1.1.1.1", "9.9.9.9"})
	require.False(t, isWildcard, "a host with an address of its own is not a wildcard")
}

// The other side: a host whose every address came from the wildcard is a
// wildcard answer.
func TestResolverLookupHostReportsAWildcardHost(t *testing.T) {
	resolver := NewResolver([]string{"example.com"}, func(host string) ([]string, error) {
		return []string{"1.1.1.1", "2.2.2.2"}, nil
	})

	isWildcard, wildcards := resolver.LookupHost("www.example.com", []string{"1.1.1.1", "2.2.2.2"})
	require.True(t, isWildcard)
	require.Contains(t, wildcards, "1.1.1.1")
}
