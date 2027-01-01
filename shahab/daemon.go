package shahab

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Version names the engine's build; both ends of a link run the same one.
const Version = "1"

// Daemon is one end of one link, running.
type Daemon struct {
	ctx   context.Context
	s     *secret
	cfg   atomic.Pointer[Config]
	links map[string]*link
	dg    *datagrams

	mu    sync.Mutex
	ports map[int]context.CancelFunc

	flows  sync.Map // exit: uint32 -> *exitFlow
	udpIn  sync.Map // entry: uint32 -> *entryFlow
	nextID atomic.Uint32

	up, down atomic.Int64 // bytes from users, bytes to users
	conns    atomic.Int64
	started  time.Time

	// OnReload answers the "reload" command; it reads the configuration again.
	OnReload func() error
}

// Start brings a configuration up. Everything stops when ctx ends.
func Start(ctx context.Context, c *Config) (*Daemon, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	s, err := newSecret(c.Token)
	if err != nil {
		return nil, err
	}
	d := &Daemon{ctx: ctx, s: s, links: map[string]*link{}, ports: map[int]context.CancelFunc{}, started: time.Now()}
	d.nextID.Store(rand.Uint32())
	d.cfg.Store(c)
	var serve func(stream, *link, header)
	if c.Role == Exit {
		serve = d.serveLane
	}
	for _, p := range c.Paths {
		var l *link
		if p.Kind == KindQUIC {
			l, err = startQUIC(ctx, s, p, serve)
		} else {
			l, err = startTCP(ctx, s, p, c.MaxPool, serve)
		}
		if err != nil {
			return nil, fmt.Errorf("path %s: %w", p.Name, err)
		}
		d.links[p.Name] = l
	}
	onData := d.exitDatagram
	if c.Role == Entry {
		onData = d.entryDatagram
	}
	if d.dg, err = startDatagrams(ctx, s, c.Role, c.Datagram, onData); err != nil {
		return nil, fmt.Errorf("udp channel: %w", err)
	}
	if c.Role == Entry {
		for _, l := range d.links {
			go d.watch(l)
		}
		if err := d.applyPorts(c); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// Reload takes a changed configuration live: ports, the order of the paths and
// balancing. Anything else needs a restart and is refused, so open connections are
// never dropped for a change that did not need it.
func (d *Daemon) Reload(c *Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	own := *c // the caller may go on changing its copy
	c = &own
	old := d.cfg.Load()
	if old.Role != c.Role || old.Token != c.Token || old.Listen != c.Listen || !reflect.DeepEqual(old.Datagram, c.Datagram) ||
		old.MaxPool != c.MaxPool || !samePaths(old.Paths, c.Paths) {
		return errors.New("this change needs a restart")
	}
	for _, p := range c.Paths {
		d.links[p.Name].weight.Store(int64(max(p.Weight, 1)))
	}
	d.cfg.Store(c)
	if c.Role == Entry {
		return d.applyPorts(c)
	}
	return nil
}

func samePaths(a, b []Path) bool {
	byName := func(list []Path) []Path {
		out := slices.Clone(list)
		for i := range out {
			out[i].Weight = 0
		}
		slices.SortFunc(out, func(x, y Path) int {
			if x.Name < y.Name {
				return -1
			}
			return 1
		})
		return out
	}
	return reflect.DeepEqual(byName(a), byName(b))
}

func (d *Daemon) port(n int) (Port, bool) {
	for _, p := range d.cfg.Load().Ports {
		if p.Port == n {
			return p, true
		}
	}
	return Port{}, false
}

// applyPorts opens the ports that are new and closes the ones that are gone. A port
// that cannot be opened is reported and the others still work.
func (d *Daemon) applyPorts(c *Config) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	key := func(p Port) int { // TCP and UDP of one port come and go separately
		k := p.Port << 2
		if p.TCP {
			k |= 1
		}
		if p.UDP {
			k |= 2
		}
		return k
	}
	want := map[int]Port{}
	for _, p := range c.Ports {
		want[key(p)] = p
	}
	for k, stop := range d.ports {
		if _, keep := want[k]; !keep {
			stop()
			delete(d.ports, k)
		}
	}
	var errs []error
	for k, p := range want {
		if d.ports[k] != nil {
			continue
		}
		ctx, stop := context.WithCancel(d.ctx)
		if err := d.openPort(ctx, c.Listen, p); err != nil {
			stop()
			errs = append(errs, err)
			continue
		}
		d.ports[k] = stop
	}
	return errors.Join(errs...)
}

func (d *Daemon) openPort(ctx context.Context, host string, p Port) error {
	addr := net.JoinHostPort(host, fmt.Sprint(p.Port))
	// A port just released by a changed entry may need a moment.
	retry := func(f func() error) error {
		var err error
		for i := 0; i < 20; i++ {
			if err = f(); err == nil {
				return nil
			}
			time.Sleep(50 * time.Millisecond)
		}
		return err
	}
	if p.TCP {
		var lis net.Listener
		if err := retry(func() (err error) { lis, err = net.Listen("tcp", addr); return }); err != nil {
			return err
		}
		go func() { <-ctx.Done(); lis.Close() }()
		go acceptLoop(ctx, lis, func(c *net.TCPConn) { d.userTCP(c, p) })
	}
	if p.UDP {
		var sock *net.UDPConn
		if err := retry(func() error {
			a, err := net.ResolveUDPAddr("udp", addr)
			if err == nil {
				sock, err = net.ListenUDP("udp", a)
			}
			return err
		}); err != nil {
			return err
		}
		_ = sock.SetReadBuffer(8 << 20)
		_ = sock.SetWriteBuffer(8 << 20)
		go func() { <-ctx.Done(); sock.Close() }()
		go d.userUDP(ctx, sock, p)
	}
	return nil
}

// ---- choosing a path ------------------------------------------------------

// watch measures one path for as long as the link runs.
func (d *Daemon) watch(l *link) {
	check := func() {
		rtt, err := d.ping(l)
		if err != nil {
			l.setError(err)
			if l.fails.Add(1) >= 2 && l.up.Swap(false) {
				log.Printf("path %s is down", l.cfg.Name)
			}
			return
		}
		l.setError(nil)
		l.fails.Store(0)
		if old := l.rtt.Load(); old > 0 {
			rtt = (rtt + 3*old) / 4
		}
		l.rtt.Store(rtt)
		if !l.up.Swap(true) {
			log.Printf("path %s is up", l.cfg.Name)
		}
	}
	// The first verdict comes as soon as a lane exists.
	for i := 0; i < 20 && d.ctx.Err() == nil && !l.up.Load(); i++ {
		check()
		if !l.up.Load() {
			time.Sleep(500 * time.Millisecond)
		}
	}
	for {
		// One lost answer is looked into at once, so a dead path is left within
		// seconds while a hiccup does not move anybody.
		pause := 5 * time.Second
		if l.up.Load() && l.fails.Load() > 0 {
			pause = time.Second
		}
		select {
		case <-d.ctx.Done():
			return
		case <-time.After(pause):
			check()
		}
	}
}

func (d *Daemon) ping(l *link) (int64, error) { return pingThrough(d.ctx, l.open) }

// pingThrough times one question and answer over a lane that is already open.
func pingThrough(ctx context.Context, open opener) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	st, err := open(ctx)
	if err != nil {
		return 0, err
	}
	defer st.Close()
	start := time.Now()
	if _, err := st.Write(header{kind: askPing}.encode()); err != nil {
		return 0, err
	}
	_ = st.SetReadDeadline(time.Now().Add(pingTimeout))
	if err := readStatus(st); err != nil {
		return 0, err
	}
	return time.Since(start).Microseconds(), nil
}

// order lists the paths to try for one connection: working ones first, by
// preference or, when balancing, by how loaded each is for its speed.
func (d *Daemon) order() []*link {
	c := d.cfg.Load()
	up, down := make([]*link, 0, len(c.Paths)), []*link(nil)
	for _, p := range c.Paths {
		if l := d.links[p.Name]; l.up.Load() {
			up = append(up, l)
		} else {
			down = append(down, l)
		}
	}
	if c.Balance {
		slices.SortStableFunc(up, func(a, b *link) int {
			x := (a.active.Load() + 1) * b.weight.Load()
			y := (b.active.Load() + 1) * a.weight.Load()
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			}
			return 0
		})
	}
	return append(up, down...)
}

// openAny opens a stream on the best path that gives one.
func (d *Daemon) openAny(h header) (stream, *link, error) {
	var last error
	for _, l := range d.order() {
		ctx, cancel := context.WithTimeout(d.ctx, openTimeout)
		st, err := l.open(ctx)
		cancel()
		if err == nil {
			if _, err = st.Write(h.encode()); err == nil {
				return st, l, nil
			}
			st.Close()
		}
		last = err
		if l.fails.Add(1) >= 2 {
			l.up.Store(false)
		}
	}
	return nil, nil, last
}

// ---- TCP ------------------------------------------------------------------

func (d *Daemon) userTCP(user *net.TCPConn, p Port) {
	tuneUser(user)
	src, _ := user.RemoteAddr().(*net.TCPAddr)
	ap := src.AddrPort()
	st, l, err := d.openAny(header{kind: askTCP, port: uint16(p.Port), src: netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())})
	if err != nil {
		_ = user.SetLinger(0) // tell the user at once instead of looking connected
		user.Close()
		return
	}
	d.conns.Add(1)
	l.active.Add(1)
	defer func() { d.conns.Add(-1); l.active.Add(-1) }()
	relay(user, entryStream{unwrap(st), &sync.Once{}, new(error)}.optimised(), &d.up, &d.down)
}

// unwrap exposes the kernel socket of a plain lane, so its bytes can be moved
// without passing through this process.
func unwrap(st stream) stream {
	if l, ok := st.(*lane); ok {
		if tcp, ok := l.stream.(*net.TCPConn); ok {
			return tcp
		}
	}
	return st
}

// entryStream reads the exit's one-byte verdict before the first byte of an answer.
// The user's own bytes are already on their way by then, so it costs no round trip.
type entryStream struct {
	stream
	once *sync.Once
	err  *error
}

func (e entryStream) Read(b []byte) (int, error) {
	e.once.Do(func() { *e.err = readStatus(e.stream) })
	if *e.err != nil {
		return 0, *e.err
	}
	return e.stream.Read(b)
}

// optimised keeps the kernel path for plain lanes: a wrapper that hands the bare
// socket over once the verdict is in.
func (e entryStream) optimised() stream {
	if tcp, ok := e.stream.(*net.TCPConn); ok {
		return &plainEntry{TCPConn: tcp}
	}
	return e
}

type plainEntry struct{ *net.TCPConn }

// serveLane is the exit answering one lane.
func (d *Daemon) serveLane(st stream, l *link, h header) {
	l.active.Add(1)
	defer l.active.Add(-1)
	switch h.kind {
	case askPing:
		st.Write([]byte{statusOK})
		st.Close()
	case askTCP:
		d.exitTCP(unwrap(st), h)
	case askUDP:
		d.exitUDPLane(st, h)
	case askBenchDown, askBenchUp:
		serveBench(st, h)
	default:
		st.Close()
	}
}

func (d *Daemon) exitTCP(st stream, h header) {
	p, ok := d.port(int(h.port))
	if !ok || !p.TCP {
		st.Write([]byte{statusNoPort})
		st.Close()
		return
	}
	conn, err := net.DialTimeout("tcp", p.Target, targetTimeout)
	if err != nil {
		st.Write([]byte{statusNoService})
		st.Close()
		return
	}
	target := conn.(*net.TCPConn)
	tuneUser(target)
	if p.ProxyProtocol {
		if _, err := target.Write(proxyV2(h.src, target.RemoteAddr().(*net.TCPAddr).AddrPort())); err != nil {
			target.Close()
			st.Close()
			return
		}
	}
	if _, err := st.Write([]byte{statusOK}); err != nil {
		target.Close()
		st.Close()
		return
	}
	d.conns.Add(1)
	defer d.conns.Add(-1)
	relay(st, target, &d.up, &d.down)
}

// proxyV2 is the PROXY protocol v2 header carrying the user's own address.
func proxyV2(src, dst netip.AddrPort) []byte {
	b := append([]byte("\r\n\r\n\x00\r\nQUIT\n"), 0x21)
	if !src.IsValid() {
		return append(b[:12], 0x20, 0, 0, 0)
	}
	s, t := src.Addr().Unmap(), dst.Addr().Unmap()
	if s.Is4() && t.Is4() {
		b = append(b, 0x11, 0, 12)
		b = append(append(b, s.AsSlice()...), t.AsSlice()...)
	} else {
		s16, t16 := s.As16(), t.As16()
		b = append(b, 0x21, 0, 36)
		b = append(append(b, s16[:]...), t16[:]...)
	}
	b = binary.BigEndian.AppendUint16(b, src.Port())
	return binary.BigEndian.AppendUint16(b, dst.Port())
}

// ---- UDP ------------------------------------------------------------------

type entryFlow struct {
	sock *net.UDPConn
	user netip.AddrPort
	port uint16
	last atomic.Int64
	// lane carries the flow while the UDP channel is unusable.
	mu   sync.Mutex
	lane stream
}

func (d *Daemon) userUDP(ctx context.Context, sock *net.UDPConn, p Port) {
	var mu sync.Mutex
	flows := map[netip.AddrPort]uint32{}
	go every(ctx, 30*time.Second, func() {
		mu.Lock()
		defer mu.Unlock()
		for user, id := range flows {
			if v, ok := d.udpIn.Load(id); ok {
				if f := v.(*entryFlow); time.Since(time.Unix(0, f.last.Load())) > dgFlowIdle {
					d.dropEntryFlow(id, f)
				} else {
					continue
				}
			}
			delete(flows, user)
		}
	})
	defer func() {
		mu.Lock()
		defer mu.Unlock()
		for _, id := range flows {
			if v, ok := d.udpIn.Load(id); ok {
				d.dropEntryFlow(id, v.(*entryFlow))
			}
		}
	}()
	b := make([]byte, dgMax)
	for {
		n, user, err := sock.ReadFromUDPAddrPort(b)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		mu.Lock()
		id, known := flows[user]
		if !known {
			if len(flows) >= 1<<16 {
				mu.Unlock()
				continue
			}
			id = d.nextID.Add(1)
			flows[user] = id
			d.udpIn.Store(id, &entryFlow{sock: sock, user: user, port: uint16(p.Port)})
		}
		mu.Unlock()
		v, ok := d.udpIn.Load(id)
		if !ok {
			mu.Lock()
			delete(flows, user)
			mu.Unlock()
			continue
		}
		f := v.(*entryFlow)
		f.last.Store(time.Now().UnixNano())
		d.up.Add(int64(n))
		if d.dg.alive() {
			_ = d.dg.send(dgData, id, f.port, b[:n])
			continue
		}
		d.overLane(f, b[:n])
	}
}

func (d *Daemon) dropEntryFlow(id uint32, f *entryFlow) {
	d.udpIn.Delete(id)
	f.mu.Lock()
	if f.lane != nil {
		f.lane.Close()
		f.lane = nil
	}
	f.mu.Unlock()
}

// overLane sends one packet of a flow through a lane, opening it on first use.
func (d *Daemon) overLane(f *entryFlow, payload []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lane == nil {
		st, _, err := d.openAny(header{kind: askUDP, port: f.port, src: f.user})
		if err != nil {
			return
		}
		f.lane = st
		go func() {
			defer st.Close()
			if readStatus(st) == nil {
				readFrames(st, func(b []byte) {
					f.last.Store(time.Now().UnixNano())
					d.down.Add(int64(len(b)))
					_, _ = f.sock.WriteToUDPAddrPort(b, f.user)
				})
			}
			f.mu.Lock()
			if f.lane == st {
				f.lane = nil
			}
			f.mu.Unlock()
		}()
	}
	if writeFrame(f.lane, payload) != nil {
		f.lane.Close()
		f.lane = nil
	}
}

func (d *Daemon) entryDatagram(id uint32, _ uint16, payload []byte) {
	if v, ok := d.udpIn.Load(id); ok {
		f := v.(*entryFlow)
		f.last.Store(time.Now().UnixNano())
		d.down.Add(int64(len(payload)))
		_, _ = f.sock.WriteToUDPAddrPort(payload, f.user)
	}
}

type exitFlow struct {
	sock *net.UDPConn
	last atomic.Int64
}

func dialUDP(target string) (*net.UDPConn, error) {
	conn, err := net.Dial("udp", target)
	if err != nil {
		return nil, err
	}
	sock := conn.(*net.UDPConn)
	_ = sock.SetReadBuffer(4 << 20)
	_ = sock.SetWriteBuffer(4 << 20)
	return sock, nil
}

// exitDatagram runs on the channel's one reading goroutine, so a flow is created
// exactly once.
func (d *Daemon) exitDatagram(id uint32, port uint16, payload []byte) {
	v, ok := d.flows.Load(id)
	if !ok {
		p, found := d.port(int(port))
		if !found || !p.UDP {
			return
		}
		sock, err := dialUDP(p.Target)
		if err != nil {
			return
		}
		f := &exitFlow{sock: sock}
		f.last.Store(time.Now().UnixNano())
		d.flows.Store(id, f)
		v = f
		go func() {
			defer func() { d.flows.Delete(id); sock.Close() }()
			b := make([]byte, 64<<10)
			for {
				_ = sock.SetReadDeadline(time.Now().Add(dgFlowIdle))
				n, err := sock.Read(b)
				if err != nil {
					idle := time.Since(time.Unix(0, f.last.Load())) >= dgFlowIdle
					if idle || d.ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
						return
					}
					// A timeout while the user still sends, or a service that is
					// restarting and refuses for now: the flow goes on.
					time.Sleep(20 * time.Millisecond)
					continue
				}
				f.last.Store(time.Now().UnixNano())
				d.down.Add(int64(n))
				_ = d.dg.send(dgData, id, port, b[:n])
			}
		}()
	}
	f := v.(*exitFlow)
	f.last.Store(time.Now().UnixNano())
	d.up.Add(int64(len(payload)))
	_, _ = f.sock.Write(payload)
}

func (d *Daemon) exitUDPLane(st stream, h header) {
	defer st.Close()
	p, ok := d.port(int(h.port))
	if !ok || !p.UDP {
		st.Write([]byte{statusNoPort})
		return
	}
	sock, err := dialUDP(p.Target)
	if err != nil {
		st.Write([]byte{statusNoService})
		return
	}
	defer sock.Close()
	if _, err := st.Write([]byte{statusOK}); err != nil {
		return
	}
	go func() {
		defer st.Close()
		b := make([]byte, 64<<10)
		for {
			_ = sock.SetReadDeadline(time.Now().Add(dgFlowIdle))
			n, err := sock.Read(b)
			if err != nil {
				return
			}
			d.down.Add(int64(n))
			if writeFrame(st, b[:n]) != nil {
				return
			}
		}
	}()
	readFrames(st, func(b []byte) {
		d.up.Add(int64(len(b)))
		_, _ = sock.Write(b)
	})
}

func writeFrame(w io.Writer, payload []byte) error {
	b := make([]byte, 2+len(payload))
	binary.BigEndian.PutUint16(b, uint16(len(payload)))
	copy(b[2:], payload)
	_, err := w.Write(b)
	return err
}

func readFrames(r io.Reader, f func([]byte)) {
	b := make([]byte, 64<<10)
	for {
		if _, err := io.ReadFull(r, b[:2]); err != nil {
			return
		}
		n := binary.BigEndian.Uint16(b)
		if _, err := io.ReadFull(r, b[:n]); err != nil {
			return
		}
		f(b[:n])
	}
}

// ---- state and control ----------------------------------------------------

// PathStatus is one path as the panel shows it.
type PathStatus struct {
	Name   string  `json:"name"`
	Kind   string  `json:"kind"`
	Up     bool    `json:"up"`
	RttMs  float64 `json:"rttMs"`
	Active int64   `json:"active"`
	Ready  int64   `json:"ready"`
	Error  string  `json:"error,omitempty"`
}

// Status is the whole link.
type Status struct {
	Version string       `json:"version"`
	Role    string       `json:"role"`
	Uptime  int64        `json:"uptime"`
	Conns   int64        `json:"conns"`
	Up      int64        `json:"up"`
	Down    int64        `json:"down"`
	UDP     bool         `json:"udp"`
	Paths   []PathStatus `json:"paths"`
}

// Status reports the link's state.
func (d *Daemon) Status() Status {
	c := d.cfg.Load()
	s := Status{Version: Version, Role: c.Role, Uptime: int64(time.Since(d.started).Seconds()), Conns: d.conns.Load(),
		Up: d.up.Load(), Down: d.down.Load(), UDP: d.dg.alive()}
	for _, p := range c.Paths {
		l := d.links[p.Name]
		msg, _ := l.err.Load().(string)
		ps := PathStatus{Name: p.Name, Kind: p.Kind, Up: l.up.Load(), RttMs: float64(l.rtt.Load()/100) / 10,
			Active: l.active.Load(), Ready: l.idle.Load(), Error: msg}
		if c.Role == Exit {
			ps.Up = ps.Ready > 0 || ps.Active > 0
		}
		s.Paths = append(s.Paths, ps)
	}
	return s
}

// Request is one command on the control socket.
type Request struct {
	Cmd     string `json:"cmd"` // status | bench | reload
	Path    string `json:"path,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
	Streams int    `json:"streams,omitempty"`
}

// ServeControl answers requests on a unix socket until ctx ends.
func (d *Daemon) ServeControl(path string) error {
	_ = os.Remove(path)
	lis, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	_ = os.Chmod(path, 0o600)
	go func() { <-d.ctx.Done(); lis.Close(); os.Remove(path) }()
	go func() {
		for {
			c, err := lis.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(2 * time.Minute))
				var req Request
				var out any
				err := json.NewDecoder(io.LimitReader(c, 4<<10)).Decode(&req)
				if err == nil {
					switch req.Cmd {
					case "status":
						out = d.Status()
					case "reload":
						if err = errors.New("not supported"); d.OnReload != nil {
							err = d.OnReload()
						}
						out = map[string]bool{"ok": true}
					case "bench":
						out, err = d.Bench(req.Path, req.Seconds, req.Streams)
					default:
						err = fmt.Errorf("unknown command %q", req.Cmd)
					}
				}
				if err != nil {
					out = map[string]string{"error": err.Error()}
				}
				_ = json.NewEncoder(c).Encode(out)
			}()
		}
	}()
	return nil
}
