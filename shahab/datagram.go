package shahab

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// User UDP (Hysteria2, TUIC, WireGuard, voice) crosses in sealed datagrams of its
// own, not in lanes: a lost packet must stay lost instead of holding up the ones
// behind it. There may be several ways to the other end; each is tried twice a second,
// and packets take one that delivers. When every one of them drops UDP, flows use lanes.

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
	routes []*dgRoute
	route  *dgRoute // the one in use

	peer  atomic.Pointer[netip.AddrPort]
	heard atomic.Int64 // unix nanoseconds
	good  atomic.Bool  // for the end that dials: the way in use delivers

	onData func(flow uint32, port uint16, payload []byte)
}

// dgRoute is one way to the other end and how its last tries went.
type dgRoute struct {
	name     string
	addr     netip.AddrPort
	resolved time.Time
	sent     [24]int64
	back     [24]bool
	n        int
}

const (
	dgWait  = 1200 * time.Millisecond // an answer later than this counts as lost
	dgGood  = 0.85                    // below this lanes do better
	dgLead  = 0.08                    // how much better another way has to be to change
	dgEvery = 500 * time.Millisecond
)

// quality is the part of its tries that came back, or -1 before there were any.
func (r *dgRoute) quality(now int64) float64 {
	tried, back := 0, 0
	for i, at := range r.sent {
		if at == 0 || !r.back[i] && now-at < int64(dgWait) {
			continue
		}
		tried++
		if r.back[i] {
			back++
		}
	}
	if tried == 0 {
		return -1
	}
	return float64(back) / float64(tried)
}

// probe tries every way once, and moves to the best when the one in use is worse.
func (d *datagrams) probe() {
	now := time.Now()
	d.mu.Lock()
	best, bestQ := (*dgRoute)(nil), 0.0
	for _, r := range d.routes {
		if q := r.quality(now.UnixNano()); q > bestQ+0.001 {
			best, bestQ = r, q
		}
	}
	if best != nil && (d.route == nil || d.route.quality(now.UnixNano()) < bestQ-dgLead) {
		d.route = best
		addr := best.addr
		d.peer.Store(&addr)
	}
	d.good.Store(d.route != nil && d.route.quality(now.UnixNano()) >= dgGood)
	for _, r := range d.routes {
		if now.Sub(r.resolved) > 30*time.Second {
			if addr, err := net.ResolveUDPAddr("udp", r.name); err == nil {
				ap := addr.AddrPort()
				r.addr, r.resolved = netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port()), now
			}
		}
	}
	type try struct {
		to   netip.AddrPort
		body [9]byte
	}
	tries := make([]try, 0, len(d.routes))
	for i, r := range d.routes {
		if !r.addr.IsValid() {
			continue
		}
		at := now.UnixNano() + int64(i) // no two alike, so an answer names its try
		r.sent[r.n], r.back[r.n] = at, false
		r.n = (r.n + 1) % len(r.sent)
		t := try{to: r.addr}
		binary.BigEndian.PutUint64(t.body[:], uint64(at))
		if r == d.route {
			t.body[8] = 1
		}
		tries = append(tries, t)
	}
	d.mu.Unlock()
	for _, t := range tries {
		_ = d.sendTo(t.to, dgHello, 0, 0, t.body[:])
	}
}

// answered marks a try as delivered.
func (d *datagrams) answered(at int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, r := range d.routes {
		for i := range r.sent {
			if r.sent[i] == at && at != 0 {
				r.back[i] = true
				return
			}
		}
	}
}

func startDatagrams(ctx context.Context, s *secret, role string, d Datagram, onData func(uint32, uint16, []byte)) (*datagrams, error) {
	ways := d.Dials
	if d.Dial != "" {
		ways = append(slices.Clone(ways), d.Dial)
	}
	if len(ways) == 0 && d.Listen == "" {
		return nil, nil
	}
	dg := &datagrams{s: s, role: role, peerR: Entry, dials: len(ways) > 0, opens: map[[8]byte]cipher.AEAD{}, onData: onData}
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
		for _, w := range ways {
			dg.routes = append(dg.routes, &dgRoute{name: w})
		}
		go func() {
			for i := 0; i < 15 && ctx.Err() == nil; i++ { // quickly at first
				dg.probe()
				time.Sleep(150 * time.Millisecond)
			}
			every(ctx, dgEvery, dg.probe)
		}()
	}
	return dg, nil
}

// alive reports whether packets get to the other end over UDP.
func (d *datagrams) alive() bool {
	if d != nil && d.dials && !d.good.Load() {
		return false
	}
	return d != nil && time.Now().UnixNano()-d.heard.Load() < int64(dgPeerFresh)
}

var dgBuffers = sync.Pool{New: func() any { b := make([]byte, dgMax); return &b }}

func (d *datagrams) send(kind byte, flow uint32, port uint16, payload []byte) error {
	peer := d.peer.Load()
	if peer == nil {
		return errors.New("the other end is not known yet")
	}
	return d.sendTo(*peer, kind, flow, port, payload)
}

func (d *datagrams) sendTo(peer netip.AddrPort, kind byte, flow uint32, port uint16, payload []byte) error {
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
	_, err := d.sock.WriteToUDPAddrPort(b[:dgPrefix+len(out)], peer)
	return err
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
			if d.dials || len(payload) != 9 {
				continue
			}
			from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
			_ = d.sendTo(from, dgHelloAck, 0, 0, payload[:8])
			if sent := int64(binary.BigEndian.Uint64(payload)); payload[8] == 1 && sent > d.latest {
				d.latest = sent
				d.peer.Store(&from)
				d.heard.Store(time.Now().UnixNano())
			}
		case dgHelloAck:
			if d.dials && len(payload) == 8 {
				d.answered(int64(binary.BigEndian.Uint64(payload)))
				d.heard.Store(time.Now().UnixNano())
			}
		case dgData:
			d.onData(binary.BigEndian.Uint32(inner[1:]), binary.BigEndian.Uint16(inner[5:]), payload)
		}
	}
}
