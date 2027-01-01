package shahab

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"time"
)

// The way out to the internet on the foreign server, for a panel whose users end at the
// Iran server: the core there sends what they open through the tunnel to here. It speaks
// Shadowsocks (aes-128-gcm), which the core knows: one round trip less than a SOCKS
// proxy, UDP included, and nobody without the password gets through even when a tunnel
// that encrypts nothing is in use.

// EgressMethod is the cipher, by the name the core knows it under.
const EgressMethod = "aes-128-gcm"

const (
	ssSalt     = 16
	ssTag      = 16
	ssMaxChunk = 0x3fff
	udpIdle    = 2 * time.Minute
	tcpIdle    = 10 * time.Minute
)

// EgressConfig is the file the program reads.
type EgressConfig struct {
	Listen   string `json:"listen"`
	Password string `json:"password"`
}

// LoadEgress reads it.
func LoadEgress(path string) (*EgressConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &EgressConfig{}
	if err := json.Unmarshal(raw, c); err != nil {
		return nil, err
	}
	if _, _, err := net.SplitHostPort(c.Listen); err != nil || len(c.Password) < 16 {
		return nil, errors.New("the address or the password is missing")
	}
	return c, nil
}

// egressKey is how Shadowsocks turns a password into a key.
func egressKey(password string) []byte {
	sum := md5.Sum([]byte(password))
	return sum[:] // the first round is all that 16 bytes take
}

func egressAEAD(key, salt []byte) (cipher.AEAD, error) {
	sub, err := hkdf.Key(sha1.New, key, salt, "ss-subkey", 16)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(sub)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func bump(nonce []byte) {
	for i := range nonce {
		if nonce[i]++; nonce[i] != 0 {
			return
		}
	}
}

// ssConn is a TCP connection with the cipher on it.
type ssConn struct {
	net.Conn
	key    []byte
	open   cipher.AEAD
	openN  [12]byte
	rest   []byte
	rbuf   []byte
	seal   cipher.AEAD
	sealN  [12]byte
	wbuf   []byte
	wMutex sync.Mutex
}

func (c *ssConn) Read(p []byte) (int, error) {
	for len(c.rest) == 0 {
		if c.open == nil {
			salt := make([]byte, ssSalt)
			if _, err := io.ReadFull(c.Conn, salt); err != nil {
				return 0, err
			}
			var err error
			if c.open, err = egressAEAD(c.key, salt); err != nil {
				return 0, err
			}
			c.rbuf = make([]byte, ssMaxChunk+ssTag)
		}
		head := c.rbuf[:2+ssTag]
		if _, err := io.ReadFull(c.Conn, head); err != nil {
			return 0, err
		}
		plain, err := c.open.Open(head[:0], c.openN[:], head, nil)
		if err != nil {
			return 0, err
		}
		bump(c.openN[:])
		n := int(binary.BigEndian.Uint16(plain)) & ssMaxChunk
		if n == 0 {
			return 0, errors.New("empty chunk")
		}
		body := c.rbuf[:n+ssTag]
		if _, err := io.ReadFull(c.Conn, body); err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return 0, err
		}
		if c.rest, err = c.open.Open(body[:0], c.openN[:], body, nil); err != nil {
			return 0, err
		}
		bump(c.openN[:])
	}
	n := copy(p, c.rest)
	c.rest = c.rest[n:]
	return n, nil
}

func (c *ssConn) Write(p []byte) (int, error) {
	c.wMutex.Lock()
	defer c.wMutex.Unlock()
	total := len(p)
	for len(p) > 0 {
		out := c.wbuf[:0]
		if c.seal == nil {
			salt := make([]byte, ssSalt)
			if _, err := rand.Read(salt); err != nil {
				return 0, err
			}
			var err error
			if c.seal, err = egressAEAD(c.key, salt); err != nil {
				return 0, err
			}
			out = append(out, salt...)
		}
		n := min(len(p), ssMaxChunk)
		out = c.seal.Seal(out, c.sealN[:], []byte{byte(n >> 8), byte(n)}, nil)
		bump(c.sealN[:])
		out = c.seal.Seal(out, c.sealN[:], p[:n], nil)
		bump(c.sealN[:])
		c.wbuf = out
		if _, err := c.Conn.Write(out); err != nil {
			return 0, err
		}
		p = p[n:]
	}
	return total, nil
}

func (c *ssConn) CloseWrite() error {
	if t, ok := c.Conn.(*net.TCPConn); ok {
		return t.CloseWrite()
	}
	return nil
}

// splitAddr reads the address at the front of b.
func splitAddr(b []byte) (host string, port int, rest []byte, err error) {
	short := errors.New("short address")
	if len(b) < 1 {
		return "", 0, nil, short
	}
	n := 0
	switch b[0] {
	case 1:
		n = 1 + 4
	case 4:
		n = 1 + 16
	case 3:
		if len(b) < 2 {
			return "", 0, nil, short
		}
		n = 2 + int(b[1])
	default:
		return "", 0, nil, fmt.Errorf("address type %d", b[0])
	}
	if len(b) < n+2 {
		return "", 0, nil, short
	}
	if b[0] == 3 {
		host = string(b[2:n])
	} else {
		ip, _ := netip.AddrFromSlice(b[1:n])
		host = ip.Unmap().String()
	}
	return host, int(binary.BigEndian.Uint16(b[n:])), b[n+2:], nil
}

func readAddr(r io.Reader) (string, int, error) {
	b := make([]byte, 2, 260)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", 0, err
	}
	n := map[byte]int{1: 4 + 2, 4: 16 + 2, 3: int(b[1]) + 3}[b[0]]
	if n == 0 {
		return "", 0, fmt.Errorf("address type %d", b[0])
	}
	b = b[:n+1]
	if _, err := io.ReadFull(r, b[2:]); err != nil {
		return "", 0, err
	}
	host, port, _, err := splitAddr(b)
	return host, port, err
}

func appendAddr(b []byte, host string, port int) []byte {
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip = ip.Unmap(); ip.Is4() {
			b = append(b, 1)
		} else {
			b = append(b, 4)
		}
		b = append(b, ip.AsSlice()...)
	} else {
		b = append(append(b, 3, byte(len(host))), host...)
	}
	return binary.BigEndian.AppendUint16(b, uint16(port))
}

// outside says whether an address is out on the internet. Users get no further into the
// foreign server, or the network it is in, than anybody else.
func outside(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	a = a.Unmap()
	return a.IsGlobalUnicast() && !a.IsPrivate() && !netip.MustParsePrefix("100.64.0.0/10").Contains(a)
}

// allowTarget is replaced in tests, which have only this machine to talk to.
var allowTarget = outside

var errInside = errors.New("that address is not on the internet")

func dialOut(ctx context.Context, host string, port int, allow func(net.IP) bool) (net.Conn, error) {
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	err = errInside
	// IPv4 first: many servers have an IPv6 address and no way out with it.
	for _, v4 := range []bool{true, false} {
		for _, ip := range ips {
			if (ip.IP.To4() != nil) != v4 || !allow(ip.IP) {
				continue
			}
			d := net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}
			var c net.Conn
			if c, err = d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port))); err == nil {
				return c, nil
			}
		}
	}
	return nil, err
}

// ServeEgress runs the way out until ctx ends.
func ServeEgress(ctx context.Context, c *EgressConfig) error {
	l, err := net.Listen("tcp", c.Listen)
	if err != nil {
		return err
	}
	defer l.Close()
	u, err := net.ListenPacket("udp", c.Listen)
	if err != nil {
		return err
	}
	defer u.Close()
	_ = u.(*net.UDPConn).SetReadBuffer(4 << 20)
	key := egressKey(c.Password)
	go func() { <-ctx.Done(); l.Close(); u.Close() }()
	go serveEgressUDP(ctx, u, key)
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		go serveEgressTCP(ctx, &ssConn{Conn: conn, key: key})
	}
}

func serveEgressTCP(ctx context.Context, c *ssConn) {
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(15 * time.Second))
	host, port, err := readAddr(c)
	if err != nil {
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	out, err := dialOut(dctx, host, port, allowTarget)
	cancel()
	if err != nil {
		return
	}
	defer out.Close()
	// Either direction moving keeps both alive.
	done := make(chan struct{}, 2)
	pump := func(dst, src net.Conn) {
		buf := make([]byte, ssMaxChunk)
		for {
			_ = src.SetReadDeadline(time.Now().Add(tcpIdle))
			n, err := src.Read(buf)
			if n > 0 {
				_ = dst.SetReadDeadline(time.Now().Add(tcpIdle))
				if _, werr := dst.Write(buf[:n]); werr != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		if half, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = half.CloseWrite()
		}
		done <- struct{}{}
	}
	go pump(out, c)
	go pump(c, out)
	<-done
	select { // the other way may still be delivering
	case <-done:
	case <-time.After(time.Minute):
	case <-ctx.Done():
	}
}

func sealPacket(key, plain []byte) ([]byte, error) {
	out := make([]byte, ssSalt, ssSalt+len(plain)+ssTag)
	if _, err := rand.Read(out); err != nil {
		return nil, err
	}
	a, err := egressAEAD(key, out)
	if err != nil {
		return nil, err
	}
	return a.Seal(out, make([]byte, 12), plain, nil), nil
}

func openPacket(key, packet []byte) ([]byte, error) {
	if len(packet) < ssSalt+ssTag {
		return nil, errors.New("short packet")
	}
	a, err := egressAEAD(key, packet[:ssSalt])
	if err != nil {
		return nil, err
	}
	return a.Open(nil, make([]byte, 12), packet[ssSalt:], nil)
}

// serveEgressUDP gives each of the tunnel's flows a socket of its own, so answers, and
// whatever else peers send to it, find their way back.
func serveEgressUDP(ctx context.Context, in net.PacketConn, key []byte) {
	var mu sync.Mutex
	flows := map[string]*net.UDPConn{}
	names := map[string]netip.Addr{}
	buf := make([]byte, 65536)
	for {
		n, from, err := in.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		plain, err := openPacket(key, buf[:n])
		if err != nil {
			continue
		}
		host, port, data, err := splitAddr(plain)
		if err != nil {
			continue
		}
		id := from.String()
		mu.Lock()
		out := flows[id]
		if out == nil && len(flows) < 20000 {
			if out, err = net.ListenUDP("udp", nil); err == nil {
				flows[id] = out
				go func() {
					defer func() { mu.Lock(); delete(flows, id); mu.Unlock(); out.Close() }()
					back := make([]byte, 65536)
					for {
						_ = out.SetReadDeadline(time.Now().Add(udpIdle))
						n, peer, err := out.ReadFromUDPAddrPort(back)
						if err != nil {
							return
						}
						packet, err := sealPacket(key, append(appendAddr(nil, peer.Addr().String(), int(peer.Port())), back[:n]...))
						if err == nil {
							_, _ = in.WriteTo(packet, from)
						}
					}
				}()
			}
		}
		ip, known := names[host]
		mu.Unlock()
		if out == nil {
			continue
		}
		send := func(ip netip.Addr) {
			if allowTarget(ip.AsSlice()) {
				_, _ = out.WriteToUDPAddrPort(data, netip.AddrPortFrom(ip, uint16(port)))
			}
		}
		if literal, err := netip.ParseAddr(host); err == nil {
			ip, known = literal, true
		}
		if known {
			send(ip)
			continue
		}
		go func() { // a name to look up must not hold up everybody else's packets
			lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			ips, err := net.DefaultResolver.LookupNetIP(lookup, "ip4", host)
			if err != nil || len(ips) == 0 {
				return
			}
			mu.Lock()
			if len(names) > 5000 {
				clear(names)
			}
			names[host] = ips[0].Unmap()
			mu.Unlock()
			send(ips[0].Unmap())
		}()
	}
}

// DialEgress opens a connection to target through the way out at addr.
func DialEgress(ctx context.Context, addr, password, target string) (net.Conn, error) {
	host, p, err := net.SplitHostPort(target)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(p)
	if err != nil || len(host) > 255 {
		return nil, fmt.Errorf("%q is not an address", target)
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	raw, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	c := &ssConn{Conn: raw, key: egressKey(password)}
	if _, err := c.Write(appendAddr(nil, host, port)); err != nil {
		raw.Close()
		return nil, err
	}
	return c, nil
}
