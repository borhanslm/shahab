package links

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v2/shahab"
)

func testSpec() *Spec {
	return &Spec{ID: 3, Token: NewToken(), Base: 55500,
		Entry: Side{Public: "203.0.113.1", Local: "192.168.1.5"}, Exit: Side{Public: "198.51.100.2", Local: "198.51.100.2"},
		Ports: []shahab.Port{{Port: 2053, Target: "127.0.0.1:443", TCP: true, UDP: true}}}
}

func TestEveryMethodRenders(t *testing.T) {
	for _, m := range Methods {
		in, out, err := Render(testSpec(), []string{m.ID})
		if err != nil {
			t.Errorf("%s: %v", m.ID, err)
			continue
		}
		if len(in.Units) == 0 || m.Engine != "gre" && len(out.Units) == 0 {
			t.Errorf("%s starts nothing", m.ID)
		}
		// Only a method that says so may need the Iran server to be reachable.
		for _, open := range in.Open {
			if !strings.HasPrefix(open, "2053/") && !m.NeedsIran {
				t.Errorf("%s opens %s in Iran without saying so", m.ID, open)
			}
		}
		for path, f := range in.Files {
			if strings.Contains(string(f.Data), testSpec().Token) && f.Mode&0o077 != 0 {
				t.Errorf("%s: %s holds the secret and others can read it", m.ID, path)
			}
		}
	}
}

func TestShahabRunsSeveralMethodsAtOnce(t *testing.T) {
	in, out, err := Render(testSpec(), []string{"gre-shahab", "shahab-tls", "shahab-quic-reverse", "ipip-shahab", "shahab-plain"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []*Plan{in, out} {
		c := &shahab.Config{}
		if err := json.Unmarshal(p.Files["/etc/shahab/shahab-l3-engine.json"].Data, c); err != nil {
			t.Fatal(err)
		}
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
		if len(c.Paths) != 5 || c.Paths[0].Name != "gre-shahab" {
			t.Errorf("the paths are not in the order asked for: %+v", c.Paths)
		}
	}
	if in.Units[0] != "shahab-l3-gre.service" {
		t.Errorf("the carrier must start before the engine: %v", in.Units)
	}
	if _, _, err := Render(testSpec(), []string{"shahab-tls", "frp"}); err == nil {
		t.Error("two engines were put on the same ports")
	}
}

func TestLinksDoNotShareAddresses(t *testing.T) {
	seen := map[string]int{}
	for id := 1; id <= 4000; id++ {
		s := Spec{ID: id}
		for _, c := range carriers {
			a, b := s.inner(c.name)
			for _, ip := range []string{a, b} {
				if seen[ip] != 0 {
					t.Fatalf("link %d and %d both use %s", seen[ip], id, ip)
				}
				seen[ip] = id
				if strings.Contains(ip, ".256") {
					t.Fatal(ip)
				}
			}
		}
	}
}

func TestQuoteSurvivesTheShell(t *testing.T) {
	r := localRunner{}
	want := `it's "$HOME" ` + "`id`" + ` \n`
	out, err := r.Run(t.Context(), "printf %s "+quote(want))
	if err != nil || out != want {
		t.Errorf("%q came out as %q (%v)", want, out, err)
	}
}
