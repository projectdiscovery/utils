package httputil

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A request that the client created while following a redirect has no
// protocol set. Its dump must still carry a real HTTP version.
func TestGetChainRedirectRequestHasProtocol(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/b", http.StatusFound) })
	mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/a")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	chain, err := GetChain(resp)
	require.NoError(t, err)
	require.Len(t, chain, 2)
	for i, item := range chain {
		line := strings.SplitN(string(item.Request), "\r\n", 2)[0]
		require.True(t, strings.HasSuffix(line, " HTTP/1.1"), "hop %d request line %q", i, line)
	}
}

func TestSetMaxLargeBuffersAppliesValue(t *testing.T) {
	orig := maxLargeBuffers
	defer func() { maxLargeBuffers = orig; resetBuffer() }()

	SetMaxLargeBuffers(DefaultMaxLargeBuffers + 30)
	require.Equal(t, DefaultMaxLargeBuffers+30, maxLargeBuffers)
	require.Equal(t, DefaultMaxLargeBuffers+30, cap(largeBufferSem))

	SetMaxLargeBuffers(1)
	require.Equal(t, DefaultMaxLargeBuffers, maxLargeBuffers)
}
