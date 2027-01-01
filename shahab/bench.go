package shahab

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"
)

// BenchResult is what one path managed, measured at the entry.
type BenchResult struct {
	Path     string  `json:"path"`
	DownMbps float64 `json:"downMbps"`
	UpMbps   float64 `json:"upMbps"`
	RttMs    float64 `json:"rttMs"`
	// LoadedMs is the round trip while the path was busy: a path that fills a deep
	// queue is fast in a test and awful to browse through.
	LoadedMs float64 `json:"loadedMs"`
}

var benchBlock = func() []byte {
	b := make([]byte, 64<<10)
	r := rand.NewChaCha8([32]byte{1})
	r.Read(b)
	return b
}()

// The first part of a transfer is the connection finding its speed, not the path's
// speed, so it is not counted.
const benchWarmup = time.Second

// Bench measures one path in both directions through real lanes.
func (d *Daemon) Bench(path string, seconds, streams int) (*BenchResult, error) {
	l := d.links[path]
	if l == nil || l.open == nil {
		return nil, fmt.Errorf("no path %q to measure from here", path)
	}
	seconds, streams = min(max(seconds, 2), 15), min(max(streams, 1), 32)
	res := &BenchResult{Path: path}
	best := int64(0)
	for i := 0; i < 5; i++ {
		rtt, err := d.ping(l)
		if err != nil {
			return nil, err
		}
		if best == 0 || rtt < best {
			best = rtt
		}
	}
	res.RttMs = float64(best/100) / 10

	loaded := make(chan float64, 1)
	go func() {
		time.Sleep(benchWarmup + time.Duration(seconds)*time.Second/2)
		rtt, _ := d.ping(l)
		loaded <- float64(rtt/100) / 10
	}()
	var err error
	if res.DownMbps, err = d.transfer(l, askBenchDown, seconds, streams); err != nil {
		return nil, err
	}
	res.LoadedMs = <-loaded
	if res.UpMbps, err = d.transfer(l, askBenchUp, seconds, streams); err != nil {
		return nil, err
	}
	return res, nil
}

func (d *Daemon) transfer(l *link, kind byte, seconds, streams int) (float64, error) {
	length := time.Duration(seconds) * time.Second
	var total atomic.Int64
	var wg sync.WaitGroup
	errs := make(chan error, streams)
	for i := 0; i < streams; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(d.ctx, openTimeout)
			defer cancel()
			st, err := l.open(ctx)
			if err != nil {
				errs <- err
				return
			}
			defer st.Close()
			if _, err := st.Write(header{kind: kind, port: uint16(seconds)}.encode()); err != nil {
				errs <- err
				return
			}
			_ = st.SetReadDeadline(time.Now().Add(benchWarmup + length + 20*time.Second))
			if err := readStatus(st); err != nil {
				errs <- err
				return
			}
			if kind == askBenchDown {
				total.Add(measure(st, length))
				return
			}
			until := time.Now().Add(benchWarmup + length + 500*time.Millisecond)
			for time.Now().Before(until) {
				if _, err := st.Write(benchBlock); err != nil {
					break // the exit has measured enough
				}
			}
			_ = st.CloseWrite()
			var got [8]byte
			if _, err := io.ReadFull(st, got[:]); err != nil {
				errs <- err
				return
			}
			total.Add(int64(binary.BigEndian.Uint64(got[:])))
		}()
	}
	wg.Wait()
	if total.Load() == 0 {
		select {
		case err := <-errs:
			return 0, err
		default:
			return 0, errors.New("nothing got through")
		}
	}
	return float64(int64(float64(total.Load()*8)/length.Seconds()/1e5)) / 10, nil
}

// measure counts what arrives in the window after the warm-up.
func measure(r io.Reader, length time.Duration) int64 {
	buf := make([]byte, 64<<10)
	from := time.Now().Add(benchWarmup)
	to := from.Add(length)
	var n int64
	for {
		got, err := r.Read(buf)
		now := time.Now()
		if now.After(from) && now.Before(to) {
			n += int64(got)
		}
		if err != nil || now.After(to) {
			return n
		}
	}
}

func serveBench(st stream, h header) {
	defer st.Close()
	length := time.Duration(min(max(int(h.port), 1), 15)) * time.Second
	if _, err := st.Write([]byte{statusOK}); err != nil {
		return
	}
	if h.kind == askBenchDown {
		until := time.Now().Add(benchWarmup + length + 500*time.Millisecond)
		for time.Now().Before(until) {
			if _, err := st.Write(benchBlock); err != nil {
				return
			}
		}
		_ = st.CloseWrite()
		return
	}
	_ = st.SetReadDeadline(time.Now().Add(benchWarmup + length + 15*time.Second))
	n := measure(st, length)
	io.Copy(io.Discard, st) // let the sender finish before answering
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(n))
	_, _ = st.Write(b[:])
}
