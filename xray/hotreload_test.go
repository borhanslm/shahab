package xray

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v2/logger"

	"github.com/op/go-logging"
)

const (
	hotUserA = "11111111-1111-4111-8111-111111111111"
	hotUserB = "22222222-2222-4222-8222-222222222222"
	hotUserC = "33333333-3333-4333-8333-333333333333"
)

func hotClient(email, id string) string {
	return fmt.Sprintf(`{"email":%q,"id":%q}`, email, id)
}

func hotConfig(t *testing.T, apiPort, port int, rules string, extraInbounds string, clients ...string) *Config {
	t.Helper()
	raw := fmt.Sprintf(`{
	  "log":{"loglevel":"warning"},
	  "api":{"tag":"api","services":["HandlerService","StatsService","RoutingService"]},
	  "stats":{},
	  "inbounds":[
	    {"tag":"api","listen":"127.0.0.1","port":%d,"protocol":"dokodemo-door","settings":{"address":"127.0.0.1"}},
	    {"tag":"in-vless","listen":"127.0.0.1","port":%d,"protocol":"vless",
	     "settings":{"decryption":"none","clients":[%s]}}%s],
	  "outbounds":[{"tag":"direct","protocol":"freedom","settings":{"ipsBlocked":[]}},{"tag":"blocked","protocol":"blackhole","settings":{}}],
	  "routing":{"domainStrategy":"AsIs","rules":[{"type":"field","inboundTag":["api"],"outboundTag":"api"}%s]}
	}`, apiPort, port, strings.Join(clients, ","), extraInbounds, rules)
	c := &Config{}
	if err := json.Unmarshal([]byte(raw), c); err != nil {
		t.Fatalf("test config: %v", err)
	}
	return c
}

func TestPlanHotReload(t *testing.T) {
	a, b, c := hotClient("a@x", hotUserA), hotClient("b@x", hotUserB), hotClient("c@x", hotUserC)
	base := hotConfig(t, 1, 2, "", "", a, b)

	t.Run("an account change touches only that inbound's accounts", func(t *testing.T) {
		plan := PlanHotReload(base, hotConfig(t, 1, 2, "", "", a, c))
		if plan.Restart || len(plan.Add) > 0 || len(plan.Remove) > 0 || len(plan.Users) != 1 {
			t.Fatalf("plan = %+v, want one account change and nothing else", plan)
		}
		gone, fresh := plan.Users[0].userDiff([]string{"a@x", "b@x"})
		if !reflect.DeepEqual(gone, []string{"b@x"}) || !reflect.DeepEqual(fresh, []string{"c@x"}) {
			t.Fatalf("gone=%v fresh=%v: an untouched account must not be re-added", gone, fresh)
		}
	})
	t.Run("an account the core already has live is not added twice", func(t *testing.T) {
		plan := PlanHotReload(base, hotConfig(t, 1, 2, "", "", a, b, c))
		if gone, fresh := plan.Users[0].userDiff([]string{"a@x", "b@x", "C@x"}); len(gone)+len(fresh) != 0 {
			t.Fatalf("gone=%v fresh=%v, want nothing to do", gone, fresh)
		}
	})
	t.Run("a rotated credential is replaced", func(t *testing.T) {
		plan := PlanHotReload(base, hotConfig(t, 1, 2, "", "", a, hotClient("b@x", hotUserC)))
		gone, fresh := plan.Users[0].userDiff([]string{"a@x", "b@x"})
		if !reflect.DeepEqual(gone, []string{"b@x"}) || !reflect.DeepEqual(fresh, []string{"b@x"}) {
			t.Fatalf("gone=%v fresh=%v", gone, fresh)
		}
	})
	t.Run("rules are swapped live", func(t *testing.T) {
		plan := PlanHotReload(base, hotConfig(t, 1, 2, `,{"type":"field","user":["b@x"],"outboundTag":"blocked"}`, "", a, b))
		if plan.Restart || len(plan.Routing) == 0 {
			t.Fatalf("plan = %+v", plan)
		}
	})
	t.Run("a moved port replaces that inbound", func(t *testing.T) {
		plan := PlanHotReload(base, hotConfig(t, 1, 3, "", "", a, b))
		if plan.Restart || !reflect.DeepEqual(plan.Remove, []string{"in-vless"}) || len(plan.Add) != 1 {
			t.Fatalf("plan = %+v", plan)
		}
	})
	t.Run("an outbound change still restarts", func(t *testing.T) {
		next := hotConfig(t, 1, 2, "", "", a, b)
		next.OutboundConfigs = []byte(`[{"tag":"direct","protocol":"freedom"}]`)
		if !PlanHotReload(base, next).Restart {
			t.Fatal("the core cannot take this live, a restart is required")
		}
	})
	t.Run("a core started without the routing api restarts for rules", func(t *testing.T) {
		old := hotConfig(t, 1, 2, "", "", a, b)
		next := hotConfig(t, 1, 2, `,{"type":"field","user":["b@x"],"outboundTag":"blocked"}`, "", a, b)
		old.API = []byte(`{"tag":"api","services":["HandlerService"]}`)
		next.API = old.API
		if !PlanHotReload(old, next).Restart {
			t.Fatal("rules cannot be pushed without the routing api")
		}
		next.EnsureRoutingService()
		if !apiHasRoutingService(next.API) {
			t.Fatal("EnsureRoutingService did not add it")
		}
	})
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// The reported bug, against the real core: one customer is mid-download while
// others are switched off, added and re-routed. Their connection must survive.
// Needs the bundled core: XRAY_TEST_BIN=/path/to/xray go test ./xray/
func TestHotReloadKeepsConnectionsAlive(t *testing.T) {
	bin := os.Getenv("XRAY_TEST_BIN")
	if bin == "" {
		t.Skip("XRAY_TEST_BIN is not set")
	}
	logger.InitLogger(logging.INFO)
	dir := t.TempDir()
	t.Setenv("SHAHAB_BIN_FOLDER", dir)
	t.Setenv("SHAHAB_LOG_FOLDER", dir)
	if err := os.Symlink(bin, filepath.Join(dir, GetBinaryName())); err != nil {
		t.Fatal(err)
	}

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stream" {
			io.WriteString(w, "ok")
			return
		}
		for i := 0; i < 400; i++ {
			if _, err := io.WriteString(w, "tick\n"); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(25 * time.Millisecond)
		}
	}))
	defer origin.Close()

	apiPort, port := freePort(t), freePort(t)
	a, b, c := hotClient("a@x", hotUserA), hotClient("b@x", hotUserB), hotClient("c@x", hotUserC)
	server := NewProcess(hotConfig(t, apiPort, port, "", "", a, b))
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer server.Stop()

	clientFor := func(id string) *http.Client {
		socks := freePort(t)
		conf := fmt.Sprintf(`{"log":{"loglevel":"warning"},
		 "inbounds":[{"listen":"127.0.0.1","port":%d,"protocol":"socks","settings":{"udp":false}}],
		 "outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"127.0.0.1","port":%d,"users":[{"id":%q,"encryption":"none"}]}]}}]}`, socks, port, id)
		path := filepath.Join(dir, fmt.Sprintf("client-%d.json", socks))
		if err := os.WriteFile(path, []byte(conf), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "-c", path)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
		waitPort(t, socks)
		proxy, _ := url.Parse(fmt.Sprintf("socks5://127.0.0.1:%d", socks))
		return &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}}
	}
	waitPort(t, port)
	waitPort(t, apiPort)
	clientA, clientB, clientC := clientFor(hotUserA), clientFor(hotUserB), clientFor(hotUserC)

	works := func(c *http.Client) bool {
		resp, err := c.Get(origin.URL)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return string(body) == "ok"
	}
	if !works(clientA) || !works(clientB) || works(clientC) {
		t.Fatal("precondition: a and b must connect, c must not")
	}

	type result struct {
		n   int
		err error
	}
	done := make(chan result, 1)
	started := make(chan struct{})
	go func() {
		resp, err := clientA.Get(origin.URL + "/stream")
		close(started)
		if err != nil {
			done <- result{0, err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		done <- result{len(body), err}
	}()
	<-started

	pid := server.cmd.Process.Pid
	apply := func(name string, next *Config) {
		t.Helper()
		if err := ValidateConfig(next); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := server.ApplyHotPlan(PlanHotReload(server.GetConfig(), next), next); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}

	apply("disable b", hotConfig(t, apiPort, port, "", "", a))
	if works(clientB) {
		t.Error("b was disabled and can still connect")
	}
	apply("add c", hotConfig(t, apiPort, port, "", "", a, c))
	if !works(clientC) {
		t.Error("c was added and cannot connect")
	}
	apply("enable b", hotConfig(t, apiPort, port, "", "", a, b, c))
	if !works(clientB) {
		t.Error("b was enabled again and cannot connect")
	}
	rule := `,{"type":"field","user":["c@x"],"outboundTag":"blocked"}`
	apply("block c by rule", hotConfig(t, apiPort, port, rule, "", a, b, c))
	if works(clientC) || !works(clientB) {
		t.Error("the new routing rule was not applied to the running core")
	}
	extra := freePort(t)
	inbound := fmt.Sprintf(`,{"tag":"in-socks","listen":"127.0.0.1","port":%d,"protocol":"socks","settings":{"auth":"password","accounts":[{"user":"u","pass":"p"}]}}`, extra)
	apply("add an inbound", hotConfig(t, apiPort, port, rule, inbound, a, b, c))
	waitPort(t, extra)
	apply("change its accounts", hotConfig(t, apiPort, port, rule, strings.Replace(inbound, `"u"`, `"u2"`, 1), a, b, c))
	waitPort(t, extra)
	apply("remove it", hotConfig(t, apiPort, port, rule, "", a, b, c))

	res := <-done
	if res.err != nil || res.n != 400*len("tick\n") {
		t.Errorf("a's download was cut by changes to other accounts: %d bytes, %v", res.n, res.err)
	}
	if !server.IsRunning() || server.cmd.Process.Pid != pid {
		t.Error("the core was restarted")
	}
}

func waitPort(t *testing.T, port int) {
	t.Helper()
	for i := 0; i < 100; i++ {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
		if err == nil {
			conn.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("nothing listens on %d", port)
}

// An inbound the panel put into the core by itself must not be planned for again.
func TestLiveInboundsAreNotAddedTwice(t *testing.T) {
	parse := func(s string) InboundConfig { return *parseInbound([]byte(s)) }
	base := &Config{InboundConfigs: []InboundConfig{
		parse(`{"tag":"api","port":1,"protocol":"tunnel","settings":{}}`),
		parse(`{"tag":"gone","port":2,"protocol":"vless","settings":{"clients":[]}}`),
	}}
	added := parse(`{"tag":"new","port":3,"protocol":"vless","settings":{"clients":[{"email":"a","id":"x"}]}}`)
	running := withLiveInbounds(base, map[string]*InboundConfig{"gone": nil, "new": &added})
	next := &Config{InboundConfigs: []InboundConfig{base.InboundConfigs[0], added}}
	plan := PlanHotReload(running, next)
	if plan.Restart || len(plan.Add) != 0 || len(plan.Remove) != 0 {
		t.Fatalf("the plan repeats what the core already has: %+v", plan)
	}
	if plan := PlanHotReload(base, next); len(plan.Add) != 1 || len(plan.Remove) != 1 {
		t.Fatalf("without the memory the plan should have had work: %+v", plan)
	}
}
