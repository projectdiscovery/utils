package mapsutil

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHTTPRequestToMapNilBody(t *testing.T) {
	req, err := http.NewRequest("GET", "http://example.com/", nil) // nil body
	require.NoError(t, err)
	m, err := HTTPRequestToMap(req)
	require.NoError(t, err, "a request without a body must not panic or error")
	require.Equal(t, "", m["body"])
}

func TestAllHeadersSeparated(t *testing.T) {
	req, err := http.NewRequest("POST", "http://example.com/", strings.NewReader("b"))
	require.NoError(t, err)
	req.Header.Set("X-One", "1")
	req.Header.Set("X-Two", "2")
	m, err := HTTPRequestToMap(req)
	require.NoError(t, err)
	ah := m["all_headers"].(string)
	require.Contains(t, ah, "x_one: 1\r\n", "headers must be line separated, got %q", ah)
	require.Contains(t, ah, "x_two: 2\r\n")

	resp := &http.Response{StatusCode: 200, Header: http.Header{"X-One": {"1"}, "X-Two": {"2"}}, Body: http.NoBody}
	m2, err := HTTPResponseToMap(resp)
	require.NoError(t, err)
	ah2 := m2["all_headers"].(string)
	require.Contains(t, ah2, "x_one: 1\r\n")
	require.Contains(t, ah2, "x_two: 2\r\n")
}
