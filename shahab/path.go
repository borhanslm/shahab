package shahab

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	minPool       = 4
	startPool     = 8
	openTimeout   = 6 * time.Second
	pingTimeout   = 3 * time.Second
	targetTimeout = 6 * time.Second
)

// link is a running path. On the entry it opens lanes; on the exit it serves them.
type link struct {
	cfg  Path
	open func(ctx context.Context) (stream, error)

	up     atomic.Bool
	rtt    atomic.Int64 // microseconds
	active atomic.Int64
	idle   atomic.Int64
	fails  atomic.Int32
	err    atomic.Value // string
	weight atomic.Int64
}

func (l *link) setError(err error) {
	if err == nil {
		l.err.Store("")
		return
	}
	if old, _ := l.err.Load().(string); old != err.Error() {
		log.Printf("path %s: %v", l.cfg.Name, err)
	}
	l.err.Store(err.Error())
}

// pool decides how many lanes to keep ready. It doubles when it runs dry, since a
// user who finds no lane waits for a handshake, and drifts back down when quiet.
type pool struct {
	max    int
	target atomic.Int64
	last   atomic.Int64 // unix seconds of the last time it ran dry
	kick   chan struct{}
}

func newPool(max int) *pool {
	p := &pool{max: max, kick: make(chan struct{}, 1)}
	p.target.Store(int64(min(startPool, max)))
	p.last.Store(time.Now().Unix())
	return p
}

func (p *pool) wake() {
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

func (p *pool) ranDry() {
	// A burst of users runs it dry many times at once; that is one reason to grow.
	if now := time.Now().Unix(); p.last.Swap(now) == now {
		p.wake()
		return
	}
	p.target.Store(min(p.target.Load()*2, int64(p.max)))
	p.wake()
}

func (p *pool) relax() {
	if time.Now().Unix()-p.last.Load() > 60 {
		p.last.Store(time.Now().Unix() - 30)
		p.target.Store(max(p.target.Load()*3/4, int64(min(minPool, p.max))))
	}
}

// fill keeps count() lanes at the target by calling dial, backing off while the
// other end does not answer. dial reports whether it produced a lane.
func (p *pool) fill(ctx context.Context, count func() int64, dial func() error, report func(error)) {
	var dialing atomic.Int64
	var failures atomic.Int32
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		burst := int64(64)
		if failures.Load() > 0 {
			burst = 1 // one probe at a time until something answers
		}
		for count()+dialing.Load() < p.target.Load() && dialing.Load() < burst && ctx.Err() == nil {
			dialing.Add(1)
			go func() {
				defer func() { dialing.Add(-1); p.wake() }()
				err := dial()
				report(err)
				if err == nil {
					failures.Store(0)
					return
				}
				n := min(failures.Add(1), 5)
				select {
				case <-time.After(time.Duration(n) * time.Second):
				case <-ctx.Done():
				}
			}()
		}
		select {
		case <-ctx.Done():
			return
		case <-p.kick:
		case <-tick.C:
			p.relax()
		}
	}
}

// waiting is the entry's store of ready lanes, newest used first: the most recently
// opened is the least likely to have been forgotten by something in between.
type waiting struct {
	mu    sync.Mutex
	lanes []*lane
	ready chan struct{}
	count *atomic.Int64
}

func newWaiting(count *atomic.Int64) *waiting {
	return &waiting{ready: make(chan struct{}, 1), count: count}
}

func (w *waiting) put(l *lane) {
	w.mu.Lock()
	w.lanes = append(w.lanes, l)
	w.count.Store(int64(len(w.lanes)))
	w.mu.Unlock()
	select {
	case w.ready <- struct{}{}:
	default:
	}
}

func (w *waiting) take() *lane {
	w.mu.Lock()
	defer w.mu.Unlock()
	defer func() { w.count.Store(int64(len(w.lanes))) }()
	for len(w.lanes) > 0 {
		l := w.lanes[len(w.lanes)-1]
		w.lanes = w.lanes[:len(w.lanes)-1]
		if l.usable() {
			return l
		}
		l.Close()
	}
	return nil
}

// sweep drops lanes that died or grew old while nobody needed them.
func (w *waiting) sweep() {
	w.mu.Lock()
	defer w.mu.Unlock()
	kept := w.lanes[:0]
	for _, l := range w.lanes {
		if l.usable() {
			kept = append(kept, l)
		} else {
			l.Close()
		}
	}
	w.lanes = kept
	w.count.Store(int64(len(kept)))
}

// wait takes a lane, waiting for one to arrive.
func (w *waiting) wait(ctx context.Context) (*lane, error) {
	for {
		if l := w.take(); l != nil {
			// Another caller may be waiting on the same signal.
			if w.count.Load() > 0 {
				select {
				case w.ready <- struct{}{}:
				default:
				}
			}
			return l, nil
		}
		select {
		case <-w.ready:
		case <-ctx.Done():
			return nil, errors.New("no lane from the other end")
		}
	}
}

// startTCP runs a TLS or plain path. serve is the exit's handler, nil on the entry.
func startTCP(ctx context.Context, s *secret, p Path, maxPool int, serve func(stream, *link, header)) (*link, error) {
	l := &link{cfg: p}
	l.weight.Store(int64(max(p.Weight, 1)))

	// The exit sits on an idle lane until the entry asks something of it.
	host := func(ln *lane, onUsed func()) {
		defer context.AfterFunc(ctx, func() { ln.Close() })()
		l.idle.Add(1)
		_ = ln.SetReadDeadline(ln.born.Add(laneMaxAge))
		h, err := readHeader(ln)
		l.idle.Add(-1)
		onUsed()
		if err != nil {
			ln.Close()
			return
		}
		_ = ln.SetReadDeadline(time.Time{})
		serve(ln, l, h)
	}

	if p.Dial != "" {
		pl := newPool(maxPool)
		if serve != nil { // reverse: the exit dials and keeps lanes at the entry
			go pl.fill(ctx, l.idle.Load, func() error {
				ln, err := s.dialLane(ctx, p)
				if err == nil {
					go host(ln, func() {
						if l.idle.Load() == 0 {
							pl.ranDry()
						} else {
							pl.wake()
						}
					})
					// Give the lane time to be counted before the next look.
					time.Sleep(time.Millisecond)
				}
				return err
			}, l.setError)
			return l, nil
		}
		store := newWaiting(&l.idle) // direct: the entry dials
		go pl.fill(ctx, l.idle.Load, func() error {
			ln, err := s.dialLane(ctx, p)
			if err == nil {
				store.put(ln)
			}
			return err
		}, l.setError)
		go every(ctx, 15*time.Second, store.sweep)
		l.open = func(ctx context.Context) (stream, error) {
			if ln := store.take(); ln != nil {
				pl.wake()
				return ln, nil
			}
			pl.ranDry()
			return s.dialLane(ctx, p)
		}
		return l, nil
	}

	var conf *tls.Config
	if p.Kind == KindTLS {
		var err error
		if conf, err = s.serverConfig(p); err != nil {
			return nil, err
		}
	}
	lis, err := net.Listen("tcp", p.Listen)
	if err != nil {
		return nil, err
	}
	go func() { <-ctx.Done(); lis.Close() }()
	store := newWaiting(&l.idle)
	if serve == nil {
		go every(ctx, 15*time.Second, store.sweep)
		l.open = func(ctx context.Context) (stream, error) {
			ln, err := store.wait(ctx)
			if err != nil {
				return nil, err
			}
			return ln, nil
		}
	}
	// A flood of callers without the token must not pile up half-open handshakes.
	shaking := make(chan struct{}, 512)
	go acceptLoop(ctx, lis, func(c *net.TCPConn) {
		select {
		case shaking <- struct{}{}:
		default:
			c.Close()
			return
		}
		ln, err := s.acceptLane(c, p, conf)
		<-shaking
		if err != nil {
			return
		}
		if serve != nil {
			host(ln, func() {})
			return
		}
		store.put(ln)
	})
	return l, nil
}

func acceptLoop(ctx context.Context, lis net.Listener, handle func(*net.TCPConn)) {
	for {
		c, err := lis.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(50 * time.Millisecond) // out of descriptors, most likely
			continue
		}
		go handle(c.(*net.TCPConn))
	}
}

func every(ctx context.Context, d time.Duration, f func()) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			f()
		}
	}
}
