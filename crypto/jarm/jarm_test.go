package jarm_test

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	gojarm "github.com/projectdiscovery/jarm-go"    //nolint:depguard // the module's own dependency
	"github.com/projectdiscovery/utils/crypto/jarm" //nolint:depguard // package under test
	"github.com/stretchr/testify/require"           //nolint:depguard // used by the repo's other tests
)

// countingDialer counts the dial attempts and the connections they opened.
type countingDialer struct{ attempts, opened atomic.Int64 }

func (c *countingDialer) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	c.attempts.Add(1)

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

func listen(t *testing.T) net.Listener {
	t.Helper()

	var lc net.ListenConfig

	listener, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	return listener
}

// rawServer calls handle for every accepted connection. n counts the
// connections from 1.
func rawServer(t *testing.T, handle func(n int64, c net.Conn)) string {
	t.Helper()

	listener := listen(t)

	var (
		lock    sync.Mutex
		conns   []net.Conn
		counter atomic.Int64
	)

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}

			lock.Lock()

			conns = append(conns, conn)

			lock.Unlock()

			go handle(counter.Add(1), conn)
		}
	}()

	t.Cleanup(func() {
		_ = listener.Close()

		lock.Lock()
		defer lock.Unlock()

		for _, conn := range conns {
			_ = conn.Close()
		}
	})

	return listener.Addr().String()
}

// closeAfterRead reads the probe, then closes the connection.
func closeAfterRead(_ int64, c net.Conn) {
	_, _ = c.Read(make([]byte, 4096))
	_ = c.Close()
}

// resetAfterRead reads the probe, then resets the connection.
func resetAfterRead(_ int64, conn net.Conn) {
	_, _ = conn.Read(make([]byte, 4096))

	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetLinger(0)
	}

	_ = conn.Close()
}

func TestClosedPortIsAnError(t *testing.T) {
	t.Parallel()

	listener := listen(t)

	host, port := hostPort(t, listener.Addr().String())
	require.NoError(t, listener.Close())

	var counter countingDialer

	hash, err := jarm.HashWithDialer(&counter, host, port, 1)
	require.Error(t, err)
	require.Equal(t, gojarm.ZeroHash, hash)
	require.EqualValues(t, 1, counter.attempts.Load(), "gave up after the first refused dial")
}

func TestSilentServerIsAnError(t *testing.T) {
	t.Parallel()

	host, port := hostPort(t, rawServer(t, func(int64, net.Conn) {}))

	var counter countingDialer

	hash, err := jarm.HashWithDialer(&counter, host, port, 1)
	require.ErrorIs(t, err, os.ErrDeadlineExceeded)
	require.Equal(t, gojarm.ZeroHash, hash)
	require.EqualValues(t, 1, counter.opened.Load(), "gave up after the first timed-out probe")
}

func TestTimeoutOnOneProbeIsAnError(t *testing.T) {
	t.Parallel()

	const silentProbe = 5

	host, port := hostPort(t, rawServer(t, func(n int64, c net.Conn) {
		if n != silentProbe {
			closeAfterRead(n, c)
		}
	}))

	var counter countingDialer

	hash, err := jarm.HashWithDialer(&counter, host, port, 1)
	require.ErrorIs(t, err, os.ErrDeadlineExceeded)
	require.ErrorContains(t, err, "probe 5 of 10")
	require.Equal(t, gojarm.ZeroHash, hash)
	require.EqualValues(t, silentProbe, counter.opened.Load())
}

func TestRejectedProbesAreTheFingerprint(t *testing.T) {
	t.Parallel()

	for name, addr := range map[string]string{
		"eof":   rawServer(t, closeAfterRead),
		"reset": rawServer(t, resetAfterRead),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			host, port := hostPort(t, addr)

			hash, err := jarm.HashWithDialer(nil, host, port, 1)
			require.NoError(t, err)
			require.Equal(t, gojarm.ZeroHash, hash)
		})
	}
}

func TestTLS13OnlyServerHasAFullHash(t *testing.T) {
	t.Parallel()

	host, port := hostPort(t, tlsServer(t, tls.VersionTLS13))

	hash, err := jarm.HashWithDialer(nil, host, port, 1)
	require.NoError(t, err)
	require.Len(t, hash, 62)
	require.NotEqual(t, gojarm.ZeroHash, hash)
}

func TestFailedDialIsAnError(t *testing.T) {
	t.Parallel()

	host, port := hostPort(t, tlsServer(t, tls.VersionTLS10))
	dialer := &failingDialer{failOn: 3, calls: atomic.Int64{}}

	hash, err := jarm.HashWithDialer(dialer, host, port, 1)
	require.ErrorIs(t, err, errDialFailed)
	require.ErrorContains(t, err, "probe 3 of 10")
	require.Equal(t, gojarm.ZeroHash, hash)
	require.EqualValues(t, 3, dialer.calls.Load(), "gave up after the first failed dial")
}

// resetDialer makes the write on its failOn-th connection fail with
// ECONNRESET, as on a server that resets on accept.
type resetDialer struct {
	failOn int64
	calls  atomic.Int64
}

type resetConn struct{ net.Conn }

func (c *resetConn) Write([]byte) (int, error) {
	_ = c.Close()

	return 0, syscall.ECONNRESET
}

func (r *resetDialer) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	var d net.Dialer

	conn, err := d.DialContext(ctx, network, address)
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}

	if r.calls.Add(1) == r.failOn {
		return &resetConn{Conn: conn}, nil
	}

	return conn, nil
}

func TestWriteResetIsAnAnswer(t *testing.T) {
	t.Parallel()

	host, port := hostPort(t, tlsServer(t, tls.VersionTLS10))
	dialer := &resetDialer{failOn: 3, calls: atomic.Int64{}}

	hash, err := jarm.HashWithDialer(dialer, host, port, 1)
	require.NoError(t, err)
	require.Len(t, hash, 62)
	require.NotEqual(t, gojarm.ZeroHash, hash)
}

// timeoutDialer returns connections whose write times out.
type timeoutDialer struct{}

type timeoutConn struct{ net.Conn }

func (*timeoutConn) Write([]byte) (int, error) { return 0, os.ErrDeadlineExceeded }

func (timeoutDialer) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	var d net.Dialer

	conn, err := d.DialContext(ctx, network, address)
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}

	return &timeoutConn{Conn: conn}, nil
}

func TestWriteTimeoutIsAnError(t *testing.T) {
	t.Parallel()

	host, port := hostPort(t, tlsServer(t, tls.VersionTLS10))

	hash, err := jarm.HashWithDialer(timeoutDialer{}, host, port, 1)
	require.ErrorIs(t, err, os.ErrDeadlineExceeded)
	require.ErrorContains(t, err, "probe 1 of 10: write: ")
	require.Equal(t, gojarm.ZeroHash, hash)
}

// splitConn returns data in two reads, splitting at split.
type splitConn struct {
	net.Conn
	data  []byte
	split int
	off   int
}

func (c *splitConn) Read(b []byte) (int, error) {
	if c.off == len(c.data) {
		return 0, io.EOF
	}

	end := len(c.data)
	if c.off < c.split && c.split < len(c.data) {
		end = c.split
	}
	if end-c.off > len(b) {
		end = c.off + len(b)
	}

	n := copy(b, c.data[c.off:end])
	c.off += n

	return n, nil
}

func (*splitConn) Write(b []byte) (int, error) { return len(b), nil }

func (*splitConn) Close() error { return nil }

func (*splitConn) SetDeadline(time.Time) error { return nil }

func (*splitConn) SetReadDeadline(time.Time) error { return nil }

func (*splitConn) SetWriteDeadline(time.Time) error { return nil }

type splitDialer struct {
	data  []byte
	split int
}

func (d *splitDialer) Dial(context.Context, string, string) (net.Conn, error) {
	return &splitConn{data: d.data, split: d.split}, nil
}

// testServerHello returns a ServerHello record that ParseServerHello accepts.
func testServerHello() []byte {
	payload := 90
	hello := make([]byte, 5+payload)

	hello[0] = 22
	hello[1] = 3
	hello[2] = 3
	binary.BigEndian.PutUint16(hello[3:5], uint16(payload))
	hello[5] = 2
	hello[9] = 3
	hello[10] = 3
	hello[44] = 0x13
	hello[45] = 0x01
	binary.BigEndian.PutUint16(hello[47:49], 4)

	return hello
}

func TestSplitServerHelloHasTheSameHash(t *testing.T) {
	t.Parallel()

	reply := testServerHello()

	whole, err := jarm.HashWithDialer(&splitDialer{data: reply, split: len(reply)}, "example.com", 443, 1)
	require.NoError(t, err)
	require.Len(t, whole, 62)
	require.NotEqual(t, gojarm.ZeroHash, whole)

	for name, split := range map[string]int{
		"header":  3,
		"payload": 20,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			hash, err := jarm.HashWithDialer(&splitDialer{data: reply, split: split}, "example.com", 443, 1)
			require.NoError(t, err)
			require.Equal(t, whole, hash)
		})
	}
}
