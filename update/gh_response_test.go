package updateutils

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/google/go-github/v92/github"
	"github.com/stretchr/testify/require"
)

type trackingReadCloser struct {
	io.Reader
	closed atomic.Bool
}

func (t *trackingReadCloser) Close() error {
	t.closed.Store(true)
	return nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestDownloadAssetWithIDClosesBodyOnNon200(t *testing.T) {
	var body *trackingReadCloser
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://download.invalid/asset", http.StatusFound)
	}))
	defer srv.Close()

	base := srv.URL + "/"
	hc := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "download.invalid" {
				body = &trackingReadCloser{Reader: bytes.NewReader([]byte("not found"))}
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Status:     "404 Not Found",
					Body:       body,
					Request:    r,
				}, nil
			}
			return http.DefaultTransport.RoundTrip(r)
		}),
	}
	client, err := github.NewClient(github.WithHTTPClient(hc), github.WithURLs(&base, &base))
	require.NoError(t, err)

	d := &GHReleaseDownloader{
		organization: "o",
		repoName:     "tool",
		client:       client,
		httpClient:   hc,
	}
	_, err = d.downloadAssetwithID(1)
	require.Error(t, err)
	require.NotNil(t, body)
	require.True(t, body.closed.Load(), "expected non-200 response body to be closed")
}

func TestDownloadSourceWithCallbackRejectsNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found"}`))
	}))
	defer srv.Close()

	zipURL := srv.URL + "/source.zip"
	d := &GHReleaseDownloader{
		repoName:   "tool",
		Latest:     &github.RepositoryRelease{ZipballURL: &zipURL},
		httpClient: srv.Client(),
	}
	err := d.DownloadSourceWithCallback(false, func(string, fs.FileInfo, io.Reader) error { return nil })
	require.Error(t, err)
	require.Contains(t, err.Error(), "404")
}

func TestUnpackAssetWithCallbackErrorAndTarClose(t *testing.T) {
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	f, err := zw.Create("a.txt")
	require.NoError(t, err)
	_, err = f.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, zw.Close())

	wantErr := errors.New("stop")
	err = UnpackAssetWithCallback(Zip, bytes.NewReader(zbuf.Bytes()), func(string, fs.FileInfo, io.Reader) error {
		return wantErr
	})
	require.ErrorIs(t, err, wantErr)

	var tbuf bytes.Buffer
	gw := gzip.NewWriter(&tbuf)
	tw := tar.NewWriter(gw)
	payload := []byte("ok")
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: "b.txt", Mode: 0o644, Size: int64(len(payload))}))
	_, err = tw.Write(payload)
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	require.NoError(t, gw.Close())

	var got []byte
	err = UnpackAssetWithCallback(Tar, bytes.NewReader(tbuf.Bytes()), func(name string, _ fs.FileInfo, r io.Reader) error {
		if name == "b.txt" {
			got, err = io.ReadAll(r)
			return err
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, payload, got)
}
