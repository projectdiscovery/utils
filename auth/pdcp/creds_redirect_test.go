package pdcp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// ValidateAPIKey must not send the API key to another host that a redirect
// points at.
func TestValidateAPIKeyKeepsKeyOnTheRequestHost(t *testing.T) {
	var otherKey atomic.Value
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherKey.Store(r.Header.Get(ApiKeyHeaderName))
		_, _ = w.Write([]byte(`{"name":"test","email":"test@example.com"}`))
	}))
	t.Cleanup(other.Close)
	_, otherPort, err := net.SplitHostPort(other.Listener.Addr().String())
	require.NoError(t, err)

	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// example.com is in the httptest certificate, so the TLS handshake
		// with the other server succeeds and only the redirect policy decides
		http.Redirect(w, r, "https://example.com:"+otherPort+r.URL.RequestURI(), http.StatusFound)
	}))
	t.Cleanup(origin.Close)

	pool := x509.NewCertPool()
	pool.AddCert(origin.Certificate())
	orig := apiClient
	t.Cleanup(func() { apiClient = orig })
	apiClient = newAPIClient()
	transport, ok := apiClient.HTTPClient.Transport.(*http.Transport)
	require.True(t, ok)
	transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	transport.Proxy = nil
	dialer := &net.Dialer{}
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if strings.HasPrefix(addr, "example.com:") {
			addr = other.Listener.Addr().String()
		}
		return dialer.DialContext(ctx, network, addr)
	}

	h := &PDCPCredHandler{}
	_, _ = h.ValidateAPIKey("test-key", origin.URL, "test")
	got, _ := otherKey.Load().(string)
	require.NotNil(t, otherKey.Load(), "the redirect should reach the other host")
	require.Empty(t, got, "the other host must not receive the API key")
}

func TestIsDomainOrSubdomain(t *testing.T) {
	require.True(t, isDomainOrSubdomain("api.projectdiscovery.io", "api.projectdiscovery.io"))
	require.True(t, isDomainOrSubdomain("v2.api.example.com", "api.example.com"))
	require.True(t, isDomainOrSubdomain("API.Example.com", "api.example.com"))
	require.False(t, isDomainOrSubdomain("example.com", "api.example.com"))
	require.False(t, isDomainOrSubdomain("evilapi.example.com", "api.example.com"))
	require.False(t, isDomainOrSubdomain("1.2.3.4", "2.3.4"))
	require.True(t, isDomainOrSubdomain("api.example.com.", "api.example.com"))
	require.True(t, isDomainOrSubdomain("xn--bcher-kva.example", "bücher.example"))
	require.True(t, isDomainOrSubdomain("api.bücher.example", "xn--bcher-kva.example"))
	// a zoned IPv6 address is never a subdomain, whatever its zone says
	require.False(t, isDomainOrSubdomain("2001:db8::1%.api.example.com", "api.example.com"))
	require.False(t, isDomainOrSubdomain("::1%25.api.example.com", "api.example.com"))
}

// A redirect chain that leaves the host and comes back to it, or to a
// subdomain, must not get the key back: net/http copies the headers from the
// first request again for each redirect.
func TestCheckRedirectKeepsKeyOffAfterLeavingTheHost(t *testing.T) {
	newReq := func(target string) *http.Request {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		require.NoError(t, err)
		req.Header.Set(ApiKeyHeaderName, "secret")
		return req
	}
	origin := newReq("https://api.projectdiscovery.io/v1/user")
	away := newReq("https://other.example/hop")

	back := newReq("https://old.api.projectdiscovery.io/any/path")
	require.NoError(t, checkRedirect(back, []*http.Request{origin, away}))
	require.Empty(t, back.Header.Get(ApiKeyHeaderName))

	stayed := newReq("https://eu.api.projectdiscovery.io/v1/user")
	require.NoError(t, checkRedirect(stayed, []*http.Request{origin, newReq("https://api.projectdiscovery.io/v2/user")}))
	require.Equal(t, "secret", stayed.Header.Get(ApiKeyHeaderName))
}

// A hop from https to plain http drops the key, also on the same host, and it
// stays off when a later hop goes back to https. A chain that starts on plain
// http was cleartext already and keeps it.
func TestCheckRedirectDropsKeyOnAnyDowngrade(t *testing.T) {
	run := func(chain ...string) string {
		via := make([]*http.Request, 0, len(chain)-1)
		for _, u := range chain[:len(chain)-1] {
			r, err := http.NewRequest(http.MethodGet, u, nil)
			require.NoError(t, err)
			via = append(via, r)
		}
		next, err := http.NewRequest(http.MethodGet, chain[len(chain)-1], nil)
		require.NoError(t, err)
		next.Header.Set(ApiKeyHeaderName, "secret")
		require.NoError(t, checkRedirect(next, via))
		return next.Header.Get(ApiKeyHeaderName)
	}
	require.Empty(t, run("https://api.example.com/a", "http://api.example.com/b"))
	require.Empty(t, run("https://api.example.com/a", "http://api.example.com/b", "https://api.example.com/c"))
	require.Empty(t, run("http://api.example.com/a", "https://api.example.com/b", "http://api.example.com/c"))
	require.Equal(t, "secret", run("https://api.example.com/a", "https://v2.api.example.com/b"))
	require.Equal(t, "secret", run("http://api.example.com/a", "http://api.example.com/b"))
}
