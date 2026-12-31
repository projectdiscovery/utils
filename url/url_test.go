package urlutil

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	// full url
	U, err := Parse("http://127.0.0.1/a")
	require.Nil(t, err, "could not parse url")
	require.Equal(t, "http", U.Scheme, "different scheme")
	require.Equal(t, "127.0.0.1", U.Hostname(), "different host")
	require.Equal(t, "/a", U.Path, "different request uri")

	// full url with port
	U, err = Parse("http://127.0.0.1:1000/a")
	require.Nil(t, err, "could not parse url")
	require.Equal(t, "http", U.Scheme, "different scheme")
	require.Equal(t, "127.0.0.1", U.Hostname(), "different host")
	require.Equal(t, "1000", U.Port(), "different host")
	require.Equal(t, "/a", U.Path, "different request uri")

	// partial url without port
	U, err = Parse("a.b.c.d")
	require.Nil(t, err, "could not parse url")
	require.Equal(t, "a.b.c.d", U.Hostname(), "different host")
	require.Equal(t, "", U.Path, "different request uri")

	// partial url with protocol and no port
	U, err = Parse("https://a.b.c.d")
	require.Nil(t, err, "could not parse url")
	require.Equal(t, "https", U.Scheme, "different scheme")
	require.Equal(t, "a.b.c.d", U.Hostname(), "different host")
	require.Equal(t, "", U.Path, "different request uri")

	// replacing port
	U, err = Parse("https://a.b.c.d")
	require.Nil(t, err, "could not parse url")
	U.UpdatePort("15000")
	require.Equal(t, "https://a.b.c.d:15000", U.String(), "port not replaced")

	// replacing port
	U, err = Parse("https://a.b.c.d//d")
	require.Nil(t, err, "could not parse url")
	require.Equal(t, "https://a.b.c.d//d", U.String(), "unexpected url")

	// fragmented url
	U, err = Parse("http://127.0.0.1/#a")
	require.Nil(t, err, "could not parse url")
	require.Equal(t, "http", U.Scheme, "different scheme")
	require.Equal(t, "127.0.0.1", U.Hostname(), "different host")
	require.Equal(t, "a", U.Fragment, "different fragment")
	require.Equal(t, "http://127.0.0.1/#a", U.String(), "different full url")

	// websocket
	U, err = Parse("wss://127.0.0.1")
	require.Nil(t, err, "could not parse url")
	require.Equal(t, "wss", U.Scheme, "different scheme")
	require.Equal(t, "127.0.0.1", U.Hostname(), "different host")
	require.Equal(t, "wss://127.0.0.1", U.String(), "different full url")
}

func TestClone(t *testing.T) {
	U, err := Parse("https://scanme.sh/some/path?with=param#fragment")
	require.Nil(t, err)
	cloned := U.Clone()
	require.Equal(t, U, cloned)

	U, err = Parse("https://secret:secret@scanme.sh/some/path?with=param#fragment")
	require.Nil(t, err)
	cloned = U.Clone()
	require.Equal(t, U, cloned)
}

func TestPortUpdate(t *testing.T) {
	expected := "http://localhost:8000/test"
	urlx, err := Parse("http://localhost:53/test")
	require.Nil(t, err)
	urlx.UpdatePort("8000")
	require.Equalf(t, urlx.String(), expected, "expected %v but got %v", expected, urlx.String())
}

func TestPortUpdateWhenPortMatchesHost(t *testing.T) {
	// UpdatePort uses strings.Replace on the whole Host, so the port substring
	// can accidentally match a piece of the IP/hostname instead of the actual port.
	testcases := []struct {
		inputURL string
		newport  string
		expected string
	}{
		// last octet "80" matches before the real ":80" port
		{"http://37.228.93.80:80/", "443", "http://37.228.93.80:443/"},
		{"http://37.228.93.443:80/", "8080", "http://37.228.93.443:8080/"},
		{"http://[2001:db8::80]:80/", "8080", "http://[2001:db8::80]:8080/"},
	}
	for _, tc := range testcases {
		urlx, err := Parse(tc.inputURL)
		require.Nil(t, err)
		urlx.UpdatePort(tc.newport)
		require.Equalf(t, tc.expected, urlx.String(), "expected %v but got %v", tc.expected, urlx.String())
	}
}

func TestUpdateRelPath(t *testing.T) {
	// updates existing relative path with new one
	exURL := "https://scanme.sh/somepath/abc?key=true"
	urlx, err := Parse(exURL)
	require.Nil(t, err)
	err = urlx.UpdateRelPath("/newpath/?with=params", true)
	require.Nil(t, err)
	require.Equalf(t, urlx.Path, "/newpath/", "failed to update relative path")
}

func TestInvalidURLs(t *testing.T) {
	testcases := []string{
		"https://scanme.sh/%invalid/%0D%0A",
		"https://scanme.sh/%invalid2/and/path",
		"https://scanme.sh",
		"https://scanme.sh/%invalid?with=param",
		"https://127.0.0.1:52272/%invalid",
		"http.s3.amazonaws.com",
		"https.s3.amazonaws.com",
		"scanme.sh/xyz/invalid",
		"scanme.sh/xyz/%u2s/%invalid",
	}
	for _, v := range testcases {
		urlx, err := ParseAbsoluteURL(v, true)
		require.Nilf(t, err, "got error for url %v", v)
		require.Equal(t, v, urlx.String())
	}
}

func TestParseRelativePath(t *testing.T) {
	testcases := []struct {
		inputURL     string
		unsafe       bool
		expectedPath string
	}{
		{"//CFIDE/wizards/common/utils.cfc", false, "//CFIDE/wizards/common/utils.cfc"},
	}

	for _, v := range testcases {
		urlx, err := ParseRelativePath(v.inputURL, v.unsafe)
		require.Nilf(t, err, "got error for url %v", v.inputURL)
		require.Equal(t, v.expectedPath, urlx.GetRelativePath())
	}
}

func TestParseFragmentRelativePath(t *testing.T) {
	testcases := []struct {
		inputURL         string
		unsafe           bool
		expectedFragment string
	}{
		{"/?param=value#highlight", false, "highlight"},
		{"/somepath/#highlight", true, "highlight"},
		{"/somepath/?with=param#highlight", false, "highlight"},
	}

	for _, v := range testcases {
		urlx, err := ParseURL(v.inputURL, v.unsafe)
		require.Nilf(t, err, "got error for url %v", v.inputURL)
		require.Equal(t, v.expectedFragment, urlx.Fragment)
	}
}

func TestParseInvalidUnsafe(t *testing.T) {
	testcases := []string{
		"https://127.0.0.1/%25",
		"https://127.0.0.1/%25/aaaa",
		"https://127.0.0.1/%25/bb/%45?a=1",
	}

	for _, input := range testcases {
		u, err := ParseURL(input, true)
		require.Nilf(t, err, "got error for url %v", input)
		require.Equal(t, input, u.URL.String())
	}
}

func TestParseParam(t *testing.T) {
	testcases := []struct {
		inputURL      string
		unsafe        bool
		expectedParam string
	}{
		{"https://scanme.sh/?param=value#highlight", false, "param=value"},
	}

	for _, v := range testcases {
		urlx, err := ParseURL(v.inputURL, v.unsafe)
		require.Nilf(t, err, "got error for url %v", v.inputURL)
		require.Equal(t, v.expectedParam, urlx.Params.Encode())
	}
}

func TestURLFragment(t *testing.T) {
	testcases := []struct {
		inputURL         string
		unsafe           bool
		expectedFragment string
	}{
		{"https://scanme.sh/admin?param=value#highlight", false, "highlight"},
		{"https://scanme.sh/#highlight", true, "highlight"},
	}

	for _, v := range testcases {
		urlx, err := ParseURL(v.inputURL, v.unsafe)
		require.Nilf(t, err, "got error for url %v", v.inputURL)
		require.Equalf(t, v.expectedFragment, urlx.Fragment, "got error for url %v", v.inputURL)
	}
}

func TestUnicodeEscapeWithUnsafe(t *testing.T) {
	testcases := []struct {
		input    string
		expected string
	}{
		{"https://scanme.sh/%u002e%u002e/%u002e%u002e/1.txt.it", "https://scanme.sh/%u002e%u002e/%u002e%u002e/1.txt.it"},
	}

	for _, v := range testcases {
		urlx, err := ParseAbsoluteURL(v.input, true)
		require.Nilf(t, err, "got error for url %v", v.input)
		require.Equal(t, v.expected, urlx.String())
	}
}

func TestInvalidScheme(t *testing.T) {
	testcases := []struct {
		input       string
		expectedErr bool
	}{
		{"//:foo", true},
		{"://foo", true},
	}
	for _, v := range testcases {
		urlx, err := ParseAbsoluteURL(v.input, true)
		if v.expectedErr {
			require.NotNil(t, err)
			require.Nil(t, urlx)
		} else {
			require.Nil(t, err)
			require.NotNil(t, urlx)
		}
	}
}

func TestEncodedSlashInPath(t *testing.T) {
	tests := []struct{ input, rel string }{
		{"http://example.com/a%2fb?x=1", "/a%2fb?x=1"},
		{"http://example.com/a%2Fb/c%252f", "/a%2Fb/c%252f"},
		{"example.com/a%2fb", "/a%2fb"},
	}
	for _, tt := range tests {
		u, err := Parse(tt.input)
		require.Nil(t, err, tt.input)
		require.Equal(t, tt.rel, u.GetRelativePath(), tt.input)
		require.Equal(t, tt.rel, u.Clone().GetRelativePath(), tt.input)
	}
	u, err := Parse("http://example.com/a%2fb")
	require.Nil(t, err)
	require.Equal(t, "http://example.com/a%2fb", u.String())
	require.Nil(t, u.UpdateRelPath("/other", false))
	require.Equal(t, "/other", u.GetRelativePath())

	// replacing the path with its decoded form must not bring back the old raw path
	u, err = Parse("http://example.com/a%2fb")
	require.Nil(t, err)
	require.Nil(t, u.UpdateRelPath("/a/b", false))
	require.Equal(t, "http://example.com/a/b", u.String())
	require.Equal(t, "", u.RawPath)

	// merging a path clears the old raw path
	u, err = Parse("http://example.com/a%2fb")
	require.Nil(t, err)
	require.Nil(t, u.MergePath("/c", false))
	require.Equal(t, "http://example.com/a/b/c", u.String())
	require.Equal(t, "", u.RawPath)

	// merging only params keeps the encoded path
	u, err = Parse("http://example.com/a%2fb")
	require.Nil(t, err)
	require.Nil(t, u.MergePath("?y=2", false))
	require.Equal(t, "http://example.com/a%2fb?y=2", u.String())
}

func TestEncodedCharsInPath(t *testing.T) {
	for _, path := range []string{"/a%3Fb", "/a%23b", "/100%25", "/a%20b", "/..%252f..%252fetc", "/%C3%A9", "/é", "/a%3fb%2fc"} {
		for _, base := range []string{"https://example.com", "example.com"} {
			input := base + path + "?x=1"
			u, err := Parse(input)
			require.Nil(t, err, input)
			require.Equal(t, input, u.String())
			require.Equal(t, input, u.Clone().String())
			require.Equal(t, path+"?x=1", u.GetRelativePath())
		}
	}
	u, err := Parse("https://example.com/a%3Fb")
	require.Nil(t, err)
	require.Equal(t, "/a?b", u.Path)
	u.Path = "/c"
	require.Equal(t, "https://example.com/c", u.String())
}

func TestTrimPort(t *testing.T) {
	tests := []struct{ input, host, str string }{
		{"http://example.com:8080/a?x=1", "example.com", "http://example.com/a?x=1"},
		{"http://example.com/a", "example.com", "http://example.com/a"},
		{"http://[::1]:8080/a?x=1", "[::1]", "http://[::1]/a?x=1"},
		{"https://[2001:db8::1]/a", "[2001:db8::1]", "https://[2001:db8::1]/a"},
	}
	for _, tt := range tests {
		u, err := Parse(tt.input)
		require.Nil(t, err, tt.input)
		u.TrimPort()
		require.Equal(t, tt.host, u.Host, tt.input)
		require.Equal(t, tt.str, u.String(), tt.input)
	}
}

func TestParseSchemeIsCaseInsensitive(t *testing.T) {
	testcases := []struct {
		input    string
		unsafe   bool
		expected string
	}{
		{"HTTP://example.com/a", false, "http://example.com/a"},
		{"Https://example.com:8443/a?b=c", false, "https://example.com:8443/a?b=c"},
		{"WSS://example.com/socket", false, "wss://example.com/socket"},
		{"HTTPS://example.com/%invalid", true, "https://example.com/%invalid"},
	}
	for _, tc := range testcases {
		urlx, err := ParseURL(tc.input, tc.unsafe)
		require.Nilf(t, err, "got error for url %v", tc.input)
		require.Equal(t, "example.com", urlx.Hostname(), tc.input)
		require.Equal(t, tc.expected, urlx.String(), tc.input)
	}

	// a scheme that is not allowed is still rejected in any case
	_, err := Parse("GOPHER://example.com/")
	require.NotNil(t, err)
}

func TestParseSingleLabelHostWithScheme(t *testing.T) {
	testcases := []struct {
		input string
		host  string
		path  string
	}{
		{"http://intranet/x", "intranet", "/x"},
		{"https://web", "web", ""},
		{"http://intranet/a?b=c#d", "intranet", "/a"},
		{"wss://gateway/socket", "gateway", "/socket"},
	}
	for _, tc := range testcases {
		urlx, err := Parse(tc.input)
		require.Nilf(t, err, "got error for url %v", tc.input)
		require.Falsef(t, urlx.IsRelative, "%v parsed as a relative path", tc.input)
		require.Equal(t, tc.host, urlx.Host, tc.input)
		require.Equal(t, tc.path, urlx.Path, tc.input)
		require.Equal(t, tc.input, urlx.String())
	}

	// without a scheme a single word is still a relative path
	urlx, err := Parse("intranet")
	require.Nil(t, err)
	require.True(t, urlx.IsRelative)
	require.Equal(t, "intranet", urlx.Path)
}
