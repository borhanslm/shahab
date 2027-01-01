package shahab

import (
	"encoding/binary"
	"fmt"
	"math/rand"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// lossy forwards UDP to target and loses part of it, in percent, like the way out of
// Iran does.
func lossy(t *testing.T, target string, lose *atomic.Int32) string {
	t.Helper()
	in, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close() })
	out, err := net.Dial("udp", target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { out.Close() })
	var back atomic.Pointer[net.UDPAddr]
	keep := func() bool { return rand.Int31n(100) >= lose.Load() }
	go func() {
		b := make([]byte, 65536)
		for {
			n, from, err := in.ReadFromUDP(b)
			if err != nil {
				return
			}
			back.Store(from)
			if keep() {
				_, _ = out.Write(b[:n])
			}
		}
	}()
	go func() {
		b := make([]byte, 65536)
		for {
			n, err := out.Read(b)
			if err != nil {
				return
			}
			if to := back.Load(); to != nil && keep() {
				_, _ = in.WriteToUDP(b[:n], to)
			}
		}
	}()
	return in.LocalAddr().String()
}

// delivered sends packets to the entry's user port and counts what the echo returned.
func delivered(t *testing.T, port, n int) float64 {
	t.Helper()
	c, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	got := map[uint32]bool{}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		b := make([]byte, 4096)
		for {
			_ = c.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
			k, err := c.Read(b)
			if err != nil {
				return
			}
			if k >= 4 {
				got[binary.BigEndian.Uint32(b[k-1200:])] = true
			}
		}
	}()
	b := make([]byte, 1200)
	for i := 0; i < n; i++ {
		binary.BigEndian.PutUint32(b, uint32(i))
		_, _ = c.Write(b)
		time.Sleep(2 * time.Millisecond)
	}
	wg.Wait()
	return float64(len(got)) / float64(n)
}

func TestDatagramsTakeTheWayThatDelivers(t *testing.T) {
	p := pairOf(t, false, true, KindTLS)
	real := p.entryCfg.Datagram.Dial
	var first, second atomic.Int32
	first.Store(60)
	p.entryCfg.Datagram = Datagram{Dials: []string{lossy(t, real, &first), lossy(t, real, &second)}}
	p.stopEntry()
	time.Sleep(200 * time.Millisecond)
	p.startEntry(t)
	settle := func(what string, want bool) {
		t.Helper()
		for i := 0; i < 400; i++ {
			if p.entry.dg.alive() == want {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%s: alive stayed %v", what, !want)
	}
	settle("one good way", true)
	time.Sleep(3 * time.Second)
	if got := delivered(t, p.port, 400); got < 0.97 {
		t.Errorf("with one good way %.0f%% arrived", got*100)
	}
	// The good one goes bad and the bad one good: packets move over.
	first.Store(0)
	second.Store(70)
	time.Sleep(13 * time.Second)
	if got := delivered(t, p.port, 400); got < 0.97 {
		t.Errorf("after the ways changed places %.0f%% arrived", got*100)
	}
	// Both lose most: the lanes take over, which lose nothing.
	first.Store(60)
	settle("both bad", false)
	if got := delivered(t, p.port, 300); got < 0.97 {
		t.Errorf("with every way bad %.0f%% arrived", got*100)
	}
}
