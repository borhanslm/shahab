package shahab

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func startEgress(t *testing.T) string {
	t.Helper()
	allowTarget = func(net.IP) bool { return true }
	t.Cleanup(func() { allowTarget = outside })
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = ServeEgress(ctx, &EgressConfig{Listen: addr, Password: "0123456789abcdef"}) }()
	for i := 0; i < 50; i++ {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close()
			return addr
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the way out did not start")
	return ""
}

func TestEgressTCP(t *testing.T) {
	addr := startEgress(t)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(w, r.Body) }))
	defer web.Close()
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, target string) (net.Conn, error) {
		return DialEgress(ctx, addr, "0123456789abcdef", target)
	}}}
	body := make([]byte, 3<<20)
	_, _ = rand.Read(body)
	res, err := client.Post(web.URL, "", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(res.Body)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("%d of %d bytes came back: %v", len(got), len(body), err)
	}
	c, err := DialEgress(context.Background(), addr, "another password", web.Listener.Addr().String())
	if err == nil {
		_, _ = io.WriteString(c, "GET / HTTP/1.0\r\n\r\n")
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		if n, err := c.Read(make([]byte, 1)); err == nil {
			t.Errorf("a wrong password was answered with %d bytes", n)
		}
	}
}

func TestEgressKeepsInsideClosed(t *testing.T) {
	for ip, want := range map[string]bool{"8.8.8.8": true, "127.0.0.1": false, "10.1.2.3": false, "169.254.169.254": false,
		"192.168.1.1": false, "100.64.1.1": false, "::1": false, "fd00::1": false, "2606:4700:4700::1111": true, "::ffff:127.0.0.1": false, "0.0.0.0": false} {
		if got := outside(netip.MustParseAddr(ip).AsSlice()); got != want {
			t.Errorf("outside(%s) = %v", ip, got)
		}
	}
	if _, err := dialOut(context.Background(), "localhost", 22); err == nil {
		t.Error("the foreign server's own services can be reached")
	}
}

// The real core is what talks to it.
func TestEgressWithTheCore(t *testing.T) {
	bin := os.Getenv("XRAY_TEST_BIN")
	if bin == "" {
		t.Skip("XRAY_TEST_BIN is not set")
	}
	addr := startEgress(t)
	host, port, _ := net.SplitHostPort(addr)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	socks := l.Addr().(*net.TCPAddr).Port
	l.Close()
	conf := filepath.Join(t.TempDir(), "c.json")
	_ = os.WriteFile(conf, []byte(fmt.Sprintf(`{"log":{"loglevel":"warning"},"inbounds":[{"listen":"127.0.0.1","port":%d,"protocol":"socks","settings":{"udp":true}}],
"outbounds":[{"protocol":"shadowsocks","settings":{"servers":[{"address":%q,"port":%s,"method":%q,"password":"0123456789abcdef"}]}}]}`, socks, host, port, EgressMethod)), 0o600)
	cmd := exec.Command(bin, "run", "-c", conf)
	out := &bytes.Buffer{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	proxy := fmt.Sprintf("127.0.0.1:%d", socks)
	for i := 0; i < 100; i++ {
		if c, err := net.Dial("tcp", proxy); err == nil {
			c.Close()
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(bytes.Repeat([]byte("x"), 1<<20)) }))
	defer web.Close()
	u, _ := url.Parse("socks5://" + proxy)
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(u)}}
	res, err := client.Get(web.URL)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if b, _ := io.ReadAll(res.Body); len(b) != 1<<20 {
		t.Errorf("got %d bytes", len(b))
	}

	// UDP, through the core's SOCKS inbound.
	echo, _ := net.ListenPacket("udp", "127.0.0.1:0")
	defer echo.Close()
	go func() {
		b := make([]byte, 2000)
		for {
			n, from, err := echo.ReadFrom(b)
			if err != nil {
				return
			}
			_, _ = echo.WriteTo(append([]byte("re:"), b[:n]...), from)
		}
	}()
	ctl, err := net.Dial("tcp", proxy)
	if err != nil {
		t.Fatal(err)
	}
	defer ctl.Close()
	_, _ = ctl.Write([]byte{5, 1, 0})
	_, _ = io.ReadFull(ctl, make([]byte, 2))
	_, _ = ctl.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0})
	rep := make([]byte, 10)
	_, _ = io.ReadFull(ctl, rep)
	relay, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", int(rep[8])<<8|int(rep[9])))
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Close()
	packet := append(appendAddr([]byte{0, 0, 0}, "127.0.0.1", echo.LocalAddr().(*net.UDPAddr).Port), "hello"...)
	b := make([]byte, 2000)
	for i := 0; i < 5; i++ {
		_, _ = relay.Write(packet)
		_ = relay.SetReadDeadline(time.Now().Add(time.Second))
		if n, err := relay.Read(b); err == nil {
			if !bytes.HasSuffix(b[:n], []byte("re:hello")) {
				t.Fatalf("answer %q", b[:n])
			}
			return
		}
	}
	t.Fatalf("no UDP answer\n%s", out)
}
