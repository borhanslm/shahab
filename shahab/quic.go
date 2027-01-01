package shahab

import (
	"context"
	"crypto/hmac"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

// A QUIC path holds a few sessions side by side: one session is one congestion
// window and one core's worth of crypto, several share the load and the luck.
const quicSessions = 4

func quicConfig() *quic.Config {
	return &quic.Config{
		HandshakeIdleTimeout:           handshakeTimeout,
		MaxIdleTimeout:                 30 * time.Second,
		KeepAlivePeriod:                8 * time.Second,
		InitialStreamReceiveWindow:     2 << 20,
		MaxStreamReceiveWindow:         16 << 20,
		InitialConnectionReceiveWindow: 4 << 20,
		MaxConnectionReceiveWindow:     48 << 20,
		MaxIncomingStreams:             1 << 16,
	}
}

type quicStream struct{ *quic.Stream }

func (s quicStream) CloseWrite() error { return s.Stream.Close() }
func (s quicStream) Close() error {
	s.CancelRead(0)
	return s.Stream.Close()
}

// prove and check authenticate the dialer on a session's first stream. The listener
// was already authenticated by its key.
func (s *secret) proveQUIC(ctx context.Context, c *quic.Conn) error {
	state := c.ConnectionState().TLS
	ekm, err := state.ExportKeyingMaterial("shahab lane", nil, 32)
	if err != nil {
		return err
	}
	st, err := c.OpenStreamSync(ctx)
	if err != nil {
		return err
	}
	_ = st.SetDeadline(time.Now().Add(handshakeTimeout))
	if _, err := st.Write(s.mac("dialer", ekm)); err != nil {
		return err
	}
	if err := readStatus(st); err != nil {
		return err
	}
	return st.Close()
}

func (s *secret) checkQUIC(ctx context.Context, c *quic.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	state := c.ConnectionState().TLS
	ekm, err := state.ExportKeyingMaterial("shahab lane", nil, 32)
	if err != nil {
		return err
	}
	st, err := c.AcceptStream(ctx)
	if err != nil {
		return err
	}
	_ = st.SetDeadline(time.Now().Add(handshakeTimeout))
	var got [32]byte
	if _, err := io.ReadFull(st, got[:]); err != nil {
		return err
	}
	if !hmac.Equal(got[:], s.mac("dialer", ekm)) {
		return errors.New("a caller without this link's token was refused")
	}
	if _, err := st.Write([]byte{statusOK}); err != nil {
		return err
	}
	return st.Close()
}

type quicSet struct {
	mu    sync.Mutex
	conns []*quic.Conn
	next  int
}

func (q *quicSet) add(c *quic.Conn) {
	q.mu.Lock()
	q.conns = append(q.conns, c)
	q.mu.Unlock()
}

func (q *quicSet) drop(c *quic.Conn) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, x := range q.conns {
		if x == c {
			q.conns = append(q.conns[:i], q.conns[i+1:]...)
			return
		}
	}
}

func (q *quicSet) pick() *quic.Conn {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.conns) == 0 {
		return nil
	}
	q.next++
	return q.conns[q.next%len(q.conns)]
}

func startQUIC(ctx context.Context, s *secret, p Path, serve func(stream, *link, header)) (*link, error) {
	l := &link{cfg: p}
	l.weight.Store(int64(max(p.Weight, 1)))
	set := &quicSet{}
	if serve == nil {
		l.open = func(ctx context.Context) (stream, error) {
			c := set.pick()
			if c == nil {
				return nil, errors.New("no session with the other end")
			}
			st, err := c.OpenStreamSync(ctx)
			if err != nil {
				return nil, err
			}
			return quicStream{st}, nil
		}
	}
	// hold runs an authenticated session until it ends.
	hold := func(c *quic.Conn) {
		set.add(c)
		l.idle.Add(1)
		defer func() { set.drop(c); l.idle.Add(-1) }()
		if serve == nil {
			<-c.Context().Done()
			return
		}
		for {
			st, err := c.AcceptStream(ctx)
			if err != nil {
				return
			}
			go func() {
				qs := quicStream{st}
				_ = st.SetReadDeadline(time.Now().Add(handshakeTimeout))
				h, err := readHeader(st)
				if err != nil {
					qs.Close()
					return
				}
				_ = st.SetReadDeadline(time.Time{})
				serve(qs, l, h)
			}()
		}
	}

	if p.Dial != "" {
		conf := &tls.Config{
			ServerName:            sniOf(p),
			InsecureSkipVerify:    true, // replaced by the exact-key check
			VerifyPeerCertificate: s.verifyPeer,
			MinVersion:            tls.VersionTLS13,
			NextProtos:            []string{"h3"},
		}
		for i := 0; i < quicSessions; i++ {
			go func() {
				for ctx.Err() == nil {
					err := dialQUIC(ctx, s, p, conf, hold)
					l.setError(err)
					select {
					case <-ctx.Done():
					case <-time.After(2 * time.Second):
					}
				}
			}()
		}
		return l, nil
	}

	conf, err := s.serverConfig(p)
	if err != nil {
		return nil, err
	}
	conf.NextProtos = []string{"h3"}
	lis, err := quic.ListenAddr(p.Listen, conf, quicConfig())
	if err != nil {
		return nil, err
	}
	go func() { <-ctx.Done(); lis.Close() }()
	go func() {
		for {
			c, err := lis.Accept(ctx)
			if err != nil {
				return
			}
			go func() {
				if err := s.checkQUIC(ctx, c); err != nil {
					c.CloseWithError(0x100, "")
					return
				}
				hold(c)
			}()
		}
	}()
	return l, nil
}

func dialQUIC(ctx context.Context, s *secret, p Path, conf *tls.Config, hold func(*quic.Conn)) error {
	addr, err := net.ResolveUDPAddr("udp", p.Dial)
	if err != nil {
		return err
	}
	local := &net.UDPAddr{}
	if p.Bind != "" {
		local.IP = net.ParseIP(p.Bind)
	}
	sock, err := net.ListenUDP("udp", local)
	if err != nil {
		return err
	}
	defer sock.Close()
	dctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	c, err := quic.Dial(dctx, sock, addr, conf, quicConfig())
	if err != nil {
		return err
	}
	defer c.CloseWithError(0, "")
	if err := s.proveQUIC(dctx, c); err != nil {
		return err
	}
	hold(c)
	if ctx.Err() != nil {
		return nil
	}
	return context.Cause(c.Context())
}
