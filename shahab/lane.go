package shahab

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	utls "github.com/refraction-networking/utls"
)

const (
	handshakeTimeout = 10 * time.Second
	// A lane nobody used is replaced before a router in between forgets it. The
	// entry stops handing one out a minute before the exit would close it, so the
	// two never disagree about a lane that is about to go.
	laneUsable = 4 * time.Minute
	laneMaxAge = 5 * time.Minute
)

// stream is what a user connection travels over, whatever the path is made of.
type stream interface {
	io.ReadWriteCloser
	CloseWrite() error
	SetReadDeadline(time.Time) error
}

// What a lane is asked to do.
const (
	askTCP byte = iota + 1
	askUDP
	askPing
	askBenchDown // port carries the seconds
	askBenchUp
)

const headerSize = 24

// header is the first thing the entry writes on a lane.
type header struct {
	kind byte
	port uint16
	src  netip.AddrPort
}

func (h header) encode() []byte {
	b := make([]byte, headerSize)
	b[0] = h.kind
	binary.BigEndian.PutUint16(b[2:], h.port)
	if h.src.IsValid() {
		ip := h.src.Addr().As16()
		copy(b[4:20], ip[:])
		binary.BigEndian.PutUint16(b[20:], h.src.Port())
	}
	return b
}

func readHeader(r io.Reader) (header, error) {
	var b [headerSize]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return header{}, err
	}
	return header{
		kind: b[0],
		port: binary.BigEndian.Uint16(b[2:]),
		src:  netip.AddrPortFrom(netip.AddrFrom16([16]byte(b[4:20])).Unmap(), binary.BigEndian.Uint16(b[20:])),
	}, nil
}

// lane is one authenticated connection between the two servers.
type lane struct {
	stream
	tcp  *net.TCPConn
	born time.Time
}

// usable reports whether an idle lane can still be given to a user: young enough,
// and not closed by the other end meanwhile.
func (l *lane) usable() bool {
	return time.Since(l.born) < laneUsable && tcpAlive(l.tcp)
}

func dialTCP(ctx context.Context, p Path) (*net.TCPConn, error) {
	d := net.Dialer{Timeout: handshakeTimeout, KeepAlive: -1}
	if p.Bind != "" {
		d.LocalAddr = &net.TCPAddr{IP: net.ParseIP(p.Bind)}
	}
	conn, err := d.DialContext(ctx, "tcp", p.Dial)
	if err != nil {
		return nil, err
	}
	tcp := conn.(*net.TCPConn)
	tuneTunnel(tcp)
	return tcp, nil
}

// dialLane opens and authenticates one lane.
func (s *secret) dialLane(ctx context.Context, p Path) (*lane, error) {
	tcp, err := dialTCP(ctx, p)
	if err != nil {
		return nil, err
	}
	_ = tcp.SetDeadline(time.Now().Add(handshakeTimeout))
	var st stream = tcp
	if p.Kind == KindTLS {
		st, err = s.clientTLS(ctx, tcp, p)
	} else {
		err = s.clientPlain(tcp)
	}
	if err != nil {
		tcp.Close()
		return nil, err
	}
	_ = tcp.SetDeadline(time.Time{})
	return &lane{stream: st, tcp: tcp, born: time.Now()}, nil
}

// acceptLane is the listener's half. A caller that does not hold the token learns
// nothing: over TLS it gets what a web server would answer.
func (s *secret) acceptLane(tcp *net.TCPConn, p Path, conf *tls.Config) (*lane, error) {
	tuneTunnel(tcp)
	_ = tcp.SetDeadline(time.Now().Add(handshakeTimeout))
	var st stream = tcp
	var err error
	if p.Kind == KindTLS {
		st, err = s.serverTLS(tcp, conf)
	} else {
		err = s.serverPlain(tcp)
	}
	if err != nil {
		tcp.Close()
		return nil, err
	}
	_ = tcp.SetDeadline(time.Time{})
	return &lane{stream: st, tcp: tcp, born: time.Now()}, nil
}

func sniOf(p Path) string {
	if p.SNI != "" {
		return p.SNI
	}
	return "www.speedtest.net"
}

func (s *secret) clientTLS(ctx context.Context, tcp *net.TCPConn, p Path) (stream, error) {
	// A browser's ClientHello: Go's own is easy to single out.
	conn := utls.UClient(tcp, &utls.Config{
		ServerName:             sniOf(p),
		InsecureSkipVerify:     true, // replaced by the exact-key check below
		VerifyPeerCertificate:  s.verifyPeer,
		MinVersion:             utls.VersionTLS13,
		SessionTicketsDisabled: true,
	}, utls.HelloChrome_Auto)
	if err := conn.BuildHandshakeState(); err != nil {
		return nil, err
	}
	// The browser's hello offers renegotiation, which TLS 1.3 does not have; left on,
	// it makes the library refuse the keying material the token check is bound to. The
	// extension is still sent as the browser sends it, only its meaning here is off.
	for _, e := range conn.Extensions {
		if r, ok := e.(*utls.RenegotiationInfoExtension); ok {
			r.Renegotiation = utls.RenegotiateNever
		}
	}
	if err := conn.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	state := conn.ConnectionState()
	ekm, err := state.ExportKeyingMaterial("shahab lane", nil, 32)
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(s.mac("dialer", ekm)); err != nil {
		return nil, err
	}
	return conn, nil
}

func (s *secret) serverConfig(p Path) (*tls.Config, error) {
	cert, err := s.certificate(sniOf(p))
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates:           []tls.Certificate{cert},
		MinVersion:             tls.VersionTLS13,
		NextProtos:             []string{"http/1.1"},
		SessionTicketsDisabled: true,
	}, nil
}

func (s *secret) serverTLS(tcp *net.TCPConn, conf *tls.Config) (stream, error) {
	conn := tls.Server(tcp, conf)
	if err := conn.Handshake(); err != nil {
		return nil, err
	}
	state := conn.ConnectionState()
	ekm, err := state.ExportKeyingMaterial("shahab lane", nil, 32)
	if err != nil {
		return nil, err
	}
	var got [32]byte
	if _, err := io.ReadFull(conn, got[:]); err != nil {
		return nil, err
	}
	if !hmac.Equal(got[:], s.mac("dialer", ekm)) {
		io.WriteString(conn, "HTTP/1.1 400 Bad Request\r\nServer: nginx\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		conn.Close()
		return nil, errors.New("a caller without this link's token was refused")
	}
	return conn, nil
}

// The plain handshake: each side proves the token over the other's fresh nonce, so
// a recorded exchange is worth nothing.
func (s *secret) clientPlain(c net.Conn) error {
	var mine [32]byte
	if _, err := rand.Read(mine[:]); err != nil {
		return err
	}
	if _, err := c.Write(mine[:]); err != nil {
		return err
	}
	var reply [64]byte
	if _, err := io.ReadFull(c, reply[:]); err != nil {
		return err
	}
	theirs := reply[:32]
	if !hmac.Equal(reply[32:], s.mac("plain listener", mine[:], theirs)) {
		return errors.New("the other end does not hold this link's token")
	}
	_, err := c.Write(s.mac("plain dialer", mine[:], theirs))
	return err
}

func (s *secret) serverPlain(c net.Conn) error {
	var theirs, mine [32]byte
	if _, err := io.ReadFull(c, theirs[:]); err != nil {
		return err
	}
	if _, err := rand.Read(mine[:]); err != nil {
		return err
	}
	if _, err := c.Write(append(append([]byte{}, mine[:]...), s.mac("plain listener", theirs[:], mine[:])...)); err != nil {
		return err
	}
	var proof [32]byte
	if _, err := io.ReadFull(c, proof[:]); err != nil {
		return err
	}
	if !hmac.Equal(proof[:], s.mac("plain dialer", theirs[:], mine[:])) {
		return errors.New("a caller without this link's token was refused")
	}
	return nil
}

var buffers = sync.Pool{New: func() any { b := make([]byte, 32<<10); return &b }}

// pump copies one direction and counts it as it goes. Between two kernel sockets
// the bytes never enter this process.
func pump(dst io.Writer, src io.Reader, count *atomic.Int64) error {
	if pe, ok := src.(*plainEntry); ok {
		if err := readStatus(pe.TCPConn); err != nil {
			return err
		}
		src = pe.TCPConn
	}
	if pe, ok := dst.(*plainEntry); ok {
		dst = pe.TCPConn
	}
	out, dstTCP := dst.(*net.TCPConn)
	in, srcTCP := src.(*net.TCPConn)
	if dstTCP && srcTCP {
		const chunk = 512 << 10
		for {
			n, err := io.Copy(out, io.LimitReader(in, chunk))
			count.Add(n)
			if err != nil || n < chunk {
				return err
			}
		}
	}
	buf := buffers.Get().(*[]byte)
	defer buffers.Put(buf)
	for {
		n, err := src.Read(*buf)
		if n > 0 {
			count.Add(int64(n))
			if _, werr := dst.Write((*buf)[:n]); werr != nil {
				return werr
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// relay joins two connections until both directions are done. One side closing its
// half leaves the other half running, which protocols rely on; an error ends both.
func relay(a, b stream, aToB, bToA *atomic.Int64) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		if pump(b, a, aToB) != nil || b.CloseWrite() != nil {
			a.Close()
			b.Close()
		}
	}()
	if pump(a, b, bToA) != nil || a.CloseWrite() != nil {
		a.Close()
		b.Close()
	}
	<-done
	a.Close()
	b.Close()
}

// statusError is the exit saying it could not serve a lane.
type statusError byte

func (e statusError) Error() string { return fmt.Sprintf("the exit refused (code %d)", byte(e)) }

const (
	statusOK byte = iota
	statusNoPort
	statusNoService
)

func readStatus(r io.Reader) error {
	var b [1]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return err
	}
	if b[0] != statusOK {
		return statusError(b[0])
	}
	return nil
}
