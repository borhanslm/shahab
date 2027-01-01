package shahab

import (
	"context"
	"crypto/hmac"
	"errors"
	"io"
	"net"
	"time"
)

// The speed test for tunnels that are not this engine's: a service behind the
// tunnel on one side, a caller at the tunnel's port on the other. Every engine is
// measured by the same bytes, so the numbers can be compared.

// ServeBenchPort answers speed tests on addr until ctx ends. Callers must know the
// secret, since the port is reachable from outside while the test runs.
func ServeBenchPort(ctx context.Context, addr, secret string) error {
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	go func() { <-ctx.Done(); lis.Close() }()
	acceptLoop(ctx, lis, func(c *net.TCPConn) {
		tuneUser(c)
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		got := make([]byte, len(secret))
		if _, err := io.ReadFull(c, got); err != nil || !hmac.Equal(got, []byte(secret)) {
			c.Close()
			return
		}
		h, err := readHeader(c)
		if err != nil {
			c.Close()
			return
		}
		_ = c.SetReadDeadline(time.Time{})
		switch h.kind {
		case askPing:
			_, _ = c.Write([]byte{statusOK})
			c.Close()
		case askBenchDown, askBenchUp:
			serveBench(c, h)
		default:
			c.Close()
		}
	})
	return nil
}

// BenchPort measures whatever carries addr to a ServeBenchPort.
func BenchPort(ctx context.Context, addr, secret string, seconds, streams int) (*BenchResult, error) {
	if secret == "" {
		return nil, errors.New("no secret")
	}
	return benchThrough(ctx, func(ctx context.Context) (stream, error) {
		var d net.Dialer
		c, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, err
		}
		tcp := c.(*net.TCPConn)
		tuneUser(tcp)
		if _, err := tcp.Write([]byte(secret)); err != nil {
			tcp.Close()
			return nil, err
		}
		return tcp, nil
	}, seconds, streams)
}
