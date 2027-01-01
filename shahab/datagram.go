package shahab

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// User UDP (Hysteria2, TUIC, WireGuard, voice) crosses in sealed datagrams of its
// own, not in lanes: a lost packet must stay lost instead of holding up the ones
// behind it. When the network between the servers drops UDP, flows use lanes.

const (
	dgData byte = iota + 1
	dgHello
	dgHelloAck

	dgPrefix    = 16 // session 8, counter 8
	dgInner     = 7  // type 1, flow 4, port 2
	dgOverhead  = dgPrefix + dgInner + 16
	dgFlowIdle  = 2 * time.Minute
	dgPeerFresh = 20 * time.Second
	dgMax       = 65535
)

type datagrams struct {
	s     *secret
	role  string
	peerR string
	sock  *net.UDPConn
	dials bool

	session [8]byte
	counter atomic.Uint64
	seal    cipher.AEAD

	mu     sync.Mutex
	opens  map[[8]byte]cipher.AEAD
	latest int64 // newest hello accepted, so an old one replayed moves nothing

	peer  atomic.Pointer[netip.AddrPort]
	heard atomic.Int64 // unix nanoseconds

	onData func(flow uint32, port uint16, payload []byte)
}

func startDatagrams(ctx context.Context, s *secret, role string, d Datagram, onData func(uint32, uint16, []byte)) (*datagrams, error) {
	if d.Dial == "" && d.Listen == "" {
		return nil, nil
	}
	dg := &datagrams{s: s, role: role, peerR: Entry, dials: d.Dial != "", opens: map[[8]byte]cipher.AEAD{}, onData: onData}
	if role == Entry {
		dg.peerR = Exit
	}
	local := &net.UDPAddr{}
	if d.Listen != "" {
		addr, err := net.ResolveUDPAddr("udp", d.Listen)
		if err != nil {
			return nil, err
		}
		local = addr
	} else if d.Bind != "" {
		local.IP = net.ParseIP(d.Bind)
	}
	sock, err := net.ListenUDP("udp", local)
	if err != nil {
		return nil, err
	}
	_ = sock.SetReadBuffer(8 << 20)
	_ = sock.SetWriteBuffer(8 << 20)
	dg.sock = sock
	if _, err := rand.Read(dg.session[:]); err != nil {
		return nil, err
	}
	if dg.seal, err = s.datagramAEAD(role, dg.session[:]); err != nil {
		return nil, err
	}
	go func() { <-ctx.Done(); sock.Close() }()
	go dg.read()
	if dg.dials {
		go func() {
			hello := func() {
				if addr, err := net.ResolveUDPAddr("udp", d.Dial); err == nil {
					ap := addr.AddrPort()
					ap = netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
					dg.peer.Store(&ap)
					dg.sendTime(dgHello, time.Now().UnixNano())
				}
			}
			hello()
			// Eager until the other end answers: it may still be starting.
			for i := 0; i < 40 && !dg.alive() && ctx.Err() == nil; i++ {
				time.Sleep(500 * time.Millisecond)
				hello()
			}
			every(ctx, 5*time.Second, hello)
		}()
	}
	return dg, nil
}

// alive reports whether the other end was heard from lately over UDP.
func (d *datagrams) alive() bool {
	return d != nil && time.Now().UnixNano()-d.heard.Load() < int64(dgPeerFresh)
}

var dgBuffers = sync.Pool{New: func() any { b := make([]byte, dgMax); return &b }}

func (d *datagrams) send(kind byte, flow uint32, port uint16, payload []byte) error {
	peer := d.peer.Load()
	if peer == nil {
		return errors.New("the other end is not known yet")
	}
	if len(payload)+dgOverhead > dgMax {
		return errors.New("datagram too large")
	}
	bp := dgBuffers.Get().(*[]byte)
	defer dgBuffers.Put(bp)
	b := *bp
	copy(b, d.session[:])
	n := d.counter.Add(1)
	binary.BigEndian.PutUint64(b[8:], n)
	inner := b[dgPrefix : dgPrefix+dgInner+len(payload)]
	inner[0] = kind
	binary.BigEndian.PutUint32(inner[1:], flow)
	binary.BigEndian.PutUint16(inner[5:], port)
	copy(inner[dgInner:], payload)
	var nonce [12]byte
	binary.BigEndian.PutUint64(nonce[4:], n)
	out := d.seal.Seal(inner[:0], nonce[:], inner, b[:dgPrefix])
	_, err := d.sock.WriteToUDPAddrPort(b[:dgPrefix+len(out)], *peer)
	return err
}

func (d *datagrams) sendTime(kind byte, t int64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(t))
	_ = d.send(kind, 0, 0, b[:])
}

func (d *datagrams) open(b []byte) ([]byte, bool) {
	sid := [8]byte(b[:8])
	d.mu.Lock()
	aead := d.opens[sid]
	d.mu.Unlock()
	known := aead != nil
	if !known {
		var err error
		if aead, err = d.s.datagramAEAD(d.peerR, sid[:]); err != nil {
			return nil, false
		}
	}
	var nonce [12]byte
	copy(nonce[4:], b[8:16])
	inner, err := aead.Open(b[dgPrefix:dgPrefix], nonce[:], b[dgPrefix:], b[:dgPrefix])
	if err != nil || len(inner) < dgInner {
		return nil, false
	}
	if !known {
		d.mu.Lock()
		if len(d.opens) > 8 { // the other end restarted many times; start over
			d.opens = map[[8]byte]cipher.AEAD{}
		}
		d.opens[sid] = aead
		d.mu.Unlock()
	}
	return inner, true
}

func (d *datagrams) read() {
	b := make([]byte, dgMax)
	for {
		n, from, err := d.sock.ReadFromUDPAddrPort(b)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue // a refused packet reported late, nothing to do with this one
		}
		if n < dgOverhead {
			continue
		}
		inner, ok := d.open(b[:n])
		if !ok {
			continue
		}
		payload := inner[dgInner:]
		switch inner[0] {
		case dgHello:
			if d.dials || len(payload) != 8 {
				continue
			}
			sent := int64(binary.BigEndian.Uint64(payload))
			if sent <= d.latest {
				continue
			}
			d.latest = sent
			from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
			d.peer.Store(&from)
			d.heard.Store(time.Now().UnixNano())
			d.sendTime(dgHelloAck, sent)
		case dgHelloAck:
			d.heard.Store(time.Now().UnixNano())
		case dgData:
			d.onData(binary.BigEndian.Uint32(inner[1:]), binary.BigEndian.Uint16(inner[5:]), payload)
		}
	}
}
