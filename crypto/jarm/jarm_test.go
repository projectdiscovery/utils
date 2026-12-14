package jarm_test

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	gojarm "github.com/projectdiscovery/jarm-go"    //nolint:depguard // the module's own dependency
	"github.com/projectdiscovery/utils/crypto/jarm" //nolint:depguard // package under test
	"github.com/stretchr/testify/require"           //nolint:depguard // used by the repo's other tests
)

// countingDialer counts the connections it opened.
type countingDialer struct{ opened atomic.Int64 }

func (c *countingDialer) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	var d net.Dialer

	conn, err := d.DialContext(ctx, network, address)
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}

	c.opened.Add(1)

	return conn, nil
}

var errDialFailed = errors.New("dial failed")

// failingDialer fails its failOn-th dial, counting from 1, and dials normally
// otherwise.
type failingDialer struct {
	failOn int64
	calls  atomic.Int64
}

func (f *failingDialer) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	if f.calls.Add(1) == f.failOn {
		return nil, errDialFailed
	}

	var d net.Dialer

	conn, err := d.DialContext(ctx, network, address)
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}

	return conn, nil
}

func hostPort(t *testing.T, addr string) (string, int) {
	t.Helper()

	host, p, err := net.SplitHostPort(addr)
	require.NoError(t, err)

	port, err := strconv.Atoi(p)
	require.NoError(t, err)

	return host, port
}

func tlsServer(t *testing.T, minVersion uint16) string {
	t.Helper()

	srv := httptest.NewUnstartedServer(nil)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{MinVersion: minVersion} //nolint:exhaustruct,exhaustruct_v5 // only the version matters
	srv.StartTLS()
	t.Cleanup(srv.Close)

	return srv.Listener.Addr().String()
}

func TestOneConnectionPerProbe(t *testing.T) {
	t.Parallel()

	host, port := hostPort(t, tlsServer(t, tls.VersionTLS10))

	var counter countingDialer

	hash, err := jarm.HashWithDialer(&counter, host, port, 1)
	require.NoError(t, err)
	require.Len(t, hash, 62)
	require.EqualValues(t, len(gojarm.GetProbes(host, port)), counter.opened.Load())
}

func TestFailedDialIsPartOfTheHash(t *testing.T) {
	t.Parallel()

	host, port := hostPort(t, tlsServer(t, tls.VersionTLS10))
	dialer := &failingDialer{failOn: 3, calls: atomic.Int64{}}

	hash, err := jarm.HashWithDialer(dialer, host, port, 1)
	require.NoError(t, err)
	require.Len(t, hash, 62)
	require.NotEqual(t, gojarm.ZeroHash, hash)
}
