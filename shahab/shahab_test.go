package shahab

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func testToken(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func freePort(t *testing.T) int {
	t.Helper()
	for {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := l.Addr().(*net.TCPAddr).Port
		l.Close()
		if u, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			u.Close()
			return port
		}
	}
}

// echo answers TCP with the SHA-256 of everything received once the sender is done,
// which only works if a half-closed connection keeps its other half, and UDP with
// the packet itself.
func echo(t *testing.T) string {
	t.Helper()
	port := freePort(t)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	u, err := net.ListenPacket("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close(); u.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				h := sha256.New()
				io.Copy(h, c)
				c.Write(h.Sum(nil))
			}()
		}
	}()
	go func() {
		b := make([]byte, 65535)
		for {
			n, from, err := u.ReadFrom(b)
			if err != nil {
				return
			}
			u.WriteTo(b[:n], from)
		}
	}()
	return addr
}

type pair struct {
	entry, exit         *Daemon
	entryCfg, exitCfg   Config
	stopEntry, stopExit context.CancelFunc
	port                int
}

// pairOf connects an entry and an exit over the given path kinds.
func pairOf(t *testing.T, reverse, udp bool, kinds ...string) *pair {
	t.Helper()
	p := &pair{port: freePort(t)}
	token := testToken(t)
	p.entryCfg = Config{ID: "t", Role: Entry, Token: token, Listen: "127.0.0.1", Ports: []Port{{Port: p.port, TCP: true, UDP: true}}}
	p.exitCfg = Config{ID: "t", Role: Exit, Token: token, Ports: []Port{{Port: p.port, Target: echo(t), TCP: true, UDP: true}}}
	for i, kind := range kinds {
		addr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
		listen := Path{Name: fmt.Sprintf("%s%d", kind, i), Kind: kind, Listen: addr}
		dial := Path{Name: listen.Name, Kind: kind, Dial: addr}
		if reverse {
			p.entryCfg.Paths, p.exitCfg.Paths = append(p.entryCfg.Paths, listen), append(p.exitCfg.Paths, dial)
		} else {
			p.entryCfg.Paths, p.exitCfg.Paths = append(p.entryCfg.Paths, dial), append(p.exitCfg.Paths, listen)
		}
	}
	if udp {
		addr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
		if reverse {
			p.entryCfg.Datagram.Listen, p.exitCfg.Datagram.Dial = addr, addr
		} else {
			p.entryCfg.Datagram.Dial, p.exitCfg.Datagram.Listen = addr, addr
		}
	}
	p.startExit(t)
	p.startEntry(t)
	return p
}

func (p *pair) startEntry(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cfg := p.entryCfg
	d, err := Start(ctx, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	p.entry, p.stopEntry = d, cancel
}

func (p *pair) startExit(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cfg := p.exitCfg
	d, err := Start(ctx, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	p.exit, p.stopExit = d, cancel
}

func (p *pair) waitUp(t *testing.T, path string, want bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if p.entry.links[path].up.Load() == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("path %s never became up=%v: %+v", path, want, p.entry.Status())
}

func roundTrip(port, size int) error {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 5*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(30 * time.Second))
	data := make([]byte, size)
	rand.Read(data)
	if _, err := c.Write(data); err != nil {
		return err
	}
	c.(*net.TCPConn).CloseWrite()
	got, err := io.ReadAll(c)
	if err != nil {
		return err
	}
	want := sha256.Sum256(data)
	if !bytes.Equal(got, want[:]) {
		return fmt.Errorf("the service received something else (%d bytes back)", len(got))
	}
	return nil
}

func udpTrip(port, size int) error {
	c, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	defer c.Close()
	data := make([]byte, size)
	rand.Read(data)
	b := make([]byte, 65535)
	for i := 0; i < 10; i++ {
		c.Write(data)
		c.SetReadDeadline(time.Now().Add(time.Second))
		if n, err := c.Read(b); err == nil {
			if !bytes.Equal(b[:n], data) {
				return fmt.Errorf("the packet came back changed")
			}
			return nil
		}
	}
	return fmt.Errorf("no answer")
}

func TestEveryKindInBothDirections(t *testing.T) {
	for _, kind := range []string{KindTLS, KindPlain, KindQUIC} {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s reverse=%v", kind, reverse), func(t *testing.T) {
				t.Parallel()
				p := pairOf(t, reverse, true, kind)
				p.waitUp(t, kind+"0", true)
				if err := roundTrip(p.port, 3<<20); err != nil {
					t.Fatal(err)
				}
				// Far more users at once than lanes kept ready.
				var wg sync.WaitGroup
				errs := make(chan error, 150)
				for i := 0; i < 150; i++ {
					wg.Add(1)
					go func() { defer wg.Done(); errs <- roundTrip(p.port, 50_000) }()
				}
				wg.Wait()
				close(errs)
				failed := 0
				for err := range errs {
					if err != nil {
						failed++
						t.Log(err)
					}
				}
				if failed > 0 {
					t.Errorf("%d of 150 connections failed", failed)
				}
				if err := udpTrip(p.port, 1200); err != nil {
					t.Error("udp: ", err)
				}
				for i := 0; i < 60 && !p.entry.dg.alive(); i++ {
					time.Sleep(50 * time.Millisecond)
				}
				if !p.entry.dg.alive() {
					t.Error("the udp channel never came up")
				}
			})
		}
	}
}

func TestUDPFallsBackToLanes(t *testing.T) {
	p := pairOf(t, true, false, KindTLS)
	p.waitUp(t, "tls0", true)
	if err := udpTrip(p.port, 1300); err != nil {
		t.Fatal(err)
	}
}

func TestMovesToAnotherPathAndBack(t *testing.T) {
	p := pairOf(t, false, false, KindTLS, KindPlain)
	p.waitUp(t, "tls0", true)
	p.waitUp(t, "plain1", true)
	if first := p.entry.order()[0].cfg.Name; first != "tls0" {
		t.Fatalf("the preferred path is not first: %s", first)
	}
	// Take the preferred path's listener away by restarting the exit without it.
	full := p.exitCfg
	p.stopExit()
	p.exitCfg.Paths = full.Paths[1:]
	time.Sleep(200 * time.Millisecond)
	p.startExit(t)
	p.waitUp(t, "tls0", false)
	p.waitUp(t, "plain1", true)
	if err := roundTrip(p.port, 100_000); err != nil {
		t.Fatal("after the first path died: ", err)
	}
	p.stopExit()
	p.exitCfg = full
	time.Sleep(200 * time.Millisecond)
	p.startExit(t)
	p.waitUp(t, "tls0", true)
	if first := p.entry.order()[0].cfg.Name; first != "tls0" {
		t.Errorf("did not return to the preferred path: %s", first)
	}
	if err := roundTrip(p.port, 100_000); err != nil {
		t.Error(err)
	}
}

func TestStrangersGetNothing(t *testing.T) {
	for _, kind := range []string{KindTLS, KindPlain, KindQUIC} {
		t.Run(kind, func(t *testing.T) {
			p := pairOf(t, false, false, kind)
			p.waitUp(t, kind+"0", true)
			s, err := newSecret(testToken(t))
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if kind == KindQUIC {
				l, err := startQUIC(ctx, s, p.entryCfg.Paths[0], nil)
				if err != nil {
					t.Fatal(err)
				}
				time.Sleep(time.Second)
				if _, err := l.open(ctx); err == nil {
					t.Fatal("a session was made with another link's token")
				}
				return
			}
			ln, err := s.dialLane(ctx, p.entryCfg.Paths[0])
			if err == nil {
				ln.Write(header{kind: askPing}.encode())
				ln.SetReadDeadline(time.Now().Add(2 * time.Second))
				if readStatus(ln) == nil {
					t.Fatal("another link's token was accepted")
				}
			}
		})
	}
}

func TestReloadKeepsOpenConnections(t *testing.T) {
	p := pairOf(t, false, false, KindTLS)
	p.waitUp(t, "tls0", true)
	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", p.port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte("before "))
	time.Sleep(200 * time.Millisecond)

	second := freePort(t)
	entry, exit := p.entryCfg, p.exitCfg
	entry.Ports = append([]Port{{Port: second, TCP: true}}, entry.Ports...)
	exit.Ports = append([]Port{{Port: second, Target: echo(t), TCP: true}}, exit.Ports...)
	if err := p.exit.Reload(&exit); err != nil {
		t.Fatal(err)
	}
	if err := p.entry.Reload(&entry); err != nil {
		t.Fatal(err)
	}
	if err := roundTrip(second, 1000); err != nil {
		t.Error("the added port: ", err)
	}
	c.Write([]byte("after"))
	c.(*net.TCPConn).CloseWrite()
	got, _ := io.ReadAll(c)
	if want := sha256.Sum256([]byte("before after")); !bytes.Equal(got, want[:]) {
		t.Error("the connection that was open did not survive the reload")
	}
	entry.Ports = entry.Ports[:1]
	if err := p.entry.Reload(&entry); err != nil {
		t.Fatal(err)
	}
	closed := false
	for i := 0; i < 40 && !closed; i++ { // the port is closed right after, not before
		if closed = roundTrip(p.port, 10) != nil; !closed {
			time.Sleep(25 * time.Millisecond)
		}
	}
	if !closed {
		t.Error("a removed port still answers")
	}
	entry.Token = testToken(t)
	if p.entry.Reload(&entry) == nil {
		t.Error("a new token was taken live")
	}
}

func TestBench(t *testing.T) {
	p := pairOf(t, true, false, KindTLS)
	p.waitUp(t, "tls0", true)
	r, err := p.entry.Bench("tls0", 2, 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", *r)
	if r.DownMbps < 100 || r.UpMbps < 100 {
		t.Errorf("implausible for the loopback: %+v", *r)
	}
}

func TestConfigRefusesNonsense(t *testing.T) {
	good := Config{Role: Exit, Token: strings.Repeat("ab", 32), Paths: []Path{{Name: "a", Kind: KindTLS, Dial: "h:1"}},
		Ports: []Port{{Port: 1, Target: "127.0.0.1:1", TCP: true}}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Config){
		"role": func(c *Config) { c.Role = "x" }, "token": func(c *Config) { c.Token = "ab" },
		"both ways": func(c *Config) { c.Paths = []Path{{Name: "a", Kind: KindTLS, Dial: "h:1", Listen: ":1"}} },
		"kind":      func(c *Config) { c.Paths = []Path{{Name: "a", Kind: "z", Dial: "h:1"}} },
		"port":      func(c *Config) { c.Ports = []Port{{Port: 70000, Target: "h:1"}} },
		"target":    func(c *Config) { c.Ports = []Port{{Port: 1}} },
	} {
		c := good
		change(&c)
		if c.Validate() == nil {
			t.Errorf("a bad %s was accepted", name)
		}
	}
}
