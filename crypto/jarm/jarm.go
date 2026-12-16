package jarm

import (
	"context"
	"fmt"
	"net"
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

// fingerprint probes a single host/port
func HashWithDialer(dialer connpool.Dialer, host string, port int, duration int) (string, error) {
	var results []string
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))

	timeout := time.Duration(duration) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), (time.Duration(duration*PoolCount) * time.Second))
	defer cancel()

	for _, probe := range gojarm.GetProbes(host, port) {
		conn, err := dial(ctx, dialer, addr)
		if err != nil {
			results = append(results, noAnswer)

			continue
		}

		results = append(results, sendProbe(conn, probe, timeout))
	}

	hash := gojarm.RawHashToFuzzyHash(strings.Join(results, ","))
	return hash, nil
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

// sendProbe sends probe over conn, reads the reply, and closes conn. It
// returns the raw fingerprint part, or "" when the probe could not be sent
// or the reply could not be parsed.
func sendProbe(conn net.Conn, probe gojarm.JarmProbeOptions, timeout time.Duration) string {
	defer func() { _ = conn.Close() }()

	_ = conn.SetWriteDeadline(time.Now().Add(timeout))

	_, err := conn.Write(gojarm.BuildProbe(probe))
	if err != nil {
		return ""
	}

	_ = conn.SetReadDeadline(time.Now().Add(timeout))

	buff := make([]byte, replyBufSize)
	_, _ = conn.Read(buff)

	ans, err := gojarm.ParseServerHello(buff, probe)
	if err != nil {
		return ""
	}

	return ans
}
