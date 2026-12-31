package jarm

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	gojarm "github.com/projectdiscovery/jarm-go"
	connpool "github.com/projectdiscovery/utils/conn/connpool"
)

// PoolCount scales the overall time budget of HashWithDialer, which is
// duration × PoolCount seconds.
var PoolCount = 3

// replyBufSize is the most bytes read from the reply to a probe.
const replyBufSize = 1484

// noAnswer is the fingerprint part of a probe that gets no usable reply, as
// in the reference implementation.
const noAnswer = "|||"

// HashWithDialer fingerprints host:port with one connection per JARM probe,
// dialed with dialer, or with a net.Dialer when dialer is nil. duration is
// the read and write timeout of a probe in seconds. Dialing a probe after
// duration × PoolCount seconds fails.
//
// A server's answer to a probe, including an alert, non-TLS data, a closed
// connection, or a reset, becomes part of the hash. A server that rejects
// every probe gets the zero hash and a nil error. HashWithDialer instead
// stops at the first probe that gets no answer, because a failed connect, a
// write that times out, or a read that times out leaves nothing to
// fingerprint. It then returns the zero hash and an error that names the
// probe. When the error is nil, the hash is always complete: it has 62
// characters built from all ten probes.
func HashWithDialer(dialer connpool.Dialer, host string, port int, duration int) (string, error) {
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))

	timeout := time.Duration(duration) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), (time.Duration(duration*PoolCount) * time.Second))
	defer cancel()

	probes := gojarm.GetProbes(host, port)
	results := make([]string, 0, len(probes))

	for i, probe := range probes {
		ans, err := runProbe(ctx, dialer, addr, probe, timeout)
		if err != nil {
			return gojarm.ZeroHash, fmt.Errorf("jarm: probe %d of %d: %w", i+1, len(probes), err)
		}

		results = append(results, ans)
	}

	return gojarm.RawHashToFuzzyHash(strings.Join(results, ",")), nil
}

// dial opens a new connection to addr, using dialer when it is not nil.
func dial(ctx context.Context, dialer connpool.Dialer, addr string) (net.Conn, error) {
	var (
		conn net.Conn
		err  error
	)

	if dialer != nil {
		conn, err = dialer.Dial(ctx, "tcp", addr)
	} else {
		var d net.Dialer

		conn, err = d.DialContext(ctx, "tcp", addr)
	}

	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}

	return conn, nil
}

// runProbe dials addr, sends probe, reads the reply, and closes the
// connection. It returns the raw fingerprint part, which is "|||" when the
// reply is not a TLS server hello. It returns an error when the probe gets
// no answer: the connect fails, or the write or the read times out. Any
// other write or read error is the server's answer.
func runProbe(
	ctx context.Context,
	dialer connpool.Dialer,
	addr string,
	probe gojarm.JarmProbeOptions,
	timeout time.Duration,
) (string, error) {
	conn, err := dial(ctx, dialer, addr)
	if err != nil {
		return "", err
	}

	defer func() { _ = conn.Close() }()

	_ = conn.SetWriteDeadline(time.Now().Add(timeout))

	_, err = conn.Write(gojarm.BuildProbe(probe))
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return "", fmt.Errorf("write: %w", err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(timeout))

	buff := make([]byte, replyBufSize)

	n, err := conn.Read(buff)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return "", fmt.Errorf("read: %w", err)
	}

	if n > 0 && buff[0] == 22 {
		_, err = readRecord(conn, buff, n)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return "", fmt.Errorf("read: %w", err)
		}
	}

	ans, err := gojarm.ParseServerHello(buff, probe)
	if err != nil {
		return noAnswer, nil
	}

	return ans, nil
}

// readRecord finishes a TLS handshake record that the first read only
// started. Other errors are left to the parser as part of the server's
// answer.
func readRecord(conn net.Conn, buff []byte, n int) (int, error) {
	for n < 5 {
		m, err := conn.Read(buff[n:5])
		n += m

		if err != nil {
			return n, err
		}
	}

	total := 5 + int(binary.BigEndian.Uint16(buff[3:5]))
	if total > n && total <= len(buff) {
		m, err := io.ReadFull(conn, buff[n:total])
		n += m

		if err != nil {
			return n, err
		}
	}

	return n, nil
}
