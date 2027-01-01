package links

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v2/shahab"
)

// Method is one way to carry a link.
type Method struct {
	ID        string `json:"id"`
	Engine    string `json:"engine"`  // shahab | frp | gre
	Carrier   string `json:"carrier"` // "" | gre | greudp: what the engine travels inside
	Kind      string `json:"kind"`    // the path kind, for the shahab engine
	Reverse   bool   `json:"reverse"` // the foreign server calls the Iran server
	Encrypted bool   `json:"encrypted"`
	// NeedsIran says the Iran server must be reachable from outside on the tunnel's
	// own ports.
	NeedsIran bool `json:"needsIran"`
}

// Methods lists every way there is, the ones most likely to win first. Inside a
// kernel carrier (GRE, IPIP, SIT) the filters on the way see no connection to cut;
// over the open internet many of them let a few kilobytes through and no more.
var Methods = []Method{
	{ID: "gre-shahab", Engine: "shahab", Carrier: "gre", Kind: shahab.KindTLS, Encrypted: true},
	{ID: "ipip-shahab", Engine: "shahab", Carrier: "ipip", Kind: shahab.KindTLS, Encrypted: true},
	{ID: "sit-shahab", Engine: "shahab", Carrier: "sit", Kind: shahab.KindTLS, Encrypted: true},
	{ID: "greudp-shahab", Engine: "shahab", Carrier: "greudp", Kind: shahab.KindTLS, Encrypted: true, NeedsIran: true},
	{ID: "shahab-tls", Engine: "shahab", Kind: shahab.KindTLS, Encrypted: true},
	{ID: "shahab-quic", Engine: "shahab", Kind: shahab.KindQUIC, Encrypted: true},
	{ID: "shahab-tls-reverse", Engine: "shahab", Kind: shahab.KindTLS, Reverse: true, Encrypted: true, NeedsIran: true},
	{ID: "shahab-quic-reverse", Engine: "shahab", Kind: shahab.KindQUIC, Reverse: true, Encrypted: true, NeedsIran: true},
	{ID: "gre-frp", Engine: "frp", Carrier: "gre", Reverse: true, Encrypted: true},
	{ID: "ipip-frp", Engine: "frp", Carrier: "ipip", Reverse: true, Encrypted: true},
	{ID: "frp", Engine: "frp", Reverse: true, Encrypted: true, NeedsIran: true},
	{ID: "gre-plain", Engine: "shahab", Carrier: "gre", Kind: shahab.KindPlain},
	{ID: "shahab-plain", Engine: "shahab", Kind: shahab.KindPlain},
	{ID: "shahab-plain-reverse", Engine: "shahab", Kind: shahab.KindPlain, Reverse: true, NeedsIran: true},
	{ID: "gre", Engine: "gre", Carrier: "gre"},
	{ID: "ipip", Engine: "gre", Carrier: "ipip"},
}

type carrierKind struct {
	name, device string
	port         int
}

// carriers are the kernel tunnels a method can travel in. The ports are where our
// engine listens inside each, counted from the link's base.
var carriers = []carrierKind{{"gre", "shg", 3}, {"greudp", "shu", 4}, {"ipip", "shi", 6}, {"sit", "shs", 7}}

func carrierIndex(name string) int {
	for i, c := range carriers {
		if c.name == name {
			return i
		}
	}
	return 0
}

// BasePorts is how many ports from the base on a link keeps for itself.
const BasePorts = 10

// EgressPort is where the way out is reached, on both servers.
func EgressPort(base int) int { return base + 9 }

// EgressPassword is made from the link's secret, which is not given to the core itself.
func EgressPassword(token string) string { return sumHex([]byte("way out " + token))[:32] }

// MethodByID finds a method.
func MethodByID(id string) (Method, bool) {
	for _, m := range Methods {
		if m.ID == id {
			return m, true
		}
	}
	return Method{}, false
}

// Side is one of the two servers, as the other one and it itself see it.
type Side struct {
	Public string // the address the other side reaches it at
	Local  string // the address on its own interface
}

// Spec is a link, ready to be turned into files.
type Spec struct {
	ID    int
	Token string
	// Base is the first of the three ports the tunnel uses between the servers.
	Base        int
	Entry, Exit Side
	Ports       []shahab.Port
	Balance     bool
	SNI         string
	// Egress puts a way out to the internet on the foreign server and carries it, for a
	// panel whose users end at the Iran server.
	Egress bool
	// Weights are the measured speeds, by method, for balancing.
	Weights map[string]int
}

// File is a file to write on a server.
type File struct {
	Data []byte
	Mode os.FileMode
}

// Plan is everything one server needs for a link.
type Plan struct {
	Files map[string]File
	Units []string // in start order
	Needs []string // programs: shahab, frps, frpc
	// Open are the ports other servers or users must be able to reach, "443/tcp".
	Open []string
}

const (
	programDir = "/usr/local/lib/shahab"
	confDir    = "/etc/shahab"
	unitDir    = "/etc/systemd/system"
)

func (s *Spec) name(part string) string { return fmt.Sprintf("shahab-l%d-%s", s.ID, part) }
func (s *Spec) device(carrier string) string {
	return fmt.Sprintf("%s%d", carriers[carrierIndex(carrier)].device, s.ID)
}

// inner gives the addresses inside a carrier: .1 in Iran, .2 abroad.
func (s *Spec) inner(carrier string) (entry, exit string) {
	n := s.ID*len(carriers) + carrierIndex(carrier)
	return fmt.Sprintf("10.254.%d.%d", n/64, n%64*4+1), fmt.Sprintf("10.254.%d.%d", n/64, n%64*4+2)
}

// SocketPath is where the running engine answers questions.
func SocketPath(id int) string { return fmt.Sprintf("/run/shahab-l%d.sock", id) }

// Render turns a link into the plans of its two servers. All methods must belong to
// one engine; the shahab engine runs several at once, in order of preference.
func Render(s *Spec, ids []string) (entry, exit *Plan, err error) {
	if len(ids) == 0 {
		return nil, nil, fmt.Errorf("no method")
	}
	if s.ID < 1 || s.ID > 4000 {
		return nil, nil, fmt.Errorf("link number %d is out of range", s.ID)
	}
	var methods []Method
	for _, id := range ids {
		m, ok := MethodByID(id)
		if !ok {
			return nil, nil, fmt.Errorf("unknown method %q", id)
		}
		if len(methods) > 0 && (m.Engine != methods[0].Engine || m.Engine != "shahab") {
			return nil, nil, fmt.Errorf("%s cannot run together with %s", m.ID, methods[0].ID)
		}
		methods = append(methods, m)
	}
	entry, exit = newPlan(), newPlan()
	if s.Egress {
		// A copy, since the list may be the caller's.
		with := *s
		addr := fmt.Sprintf("127.0.0.1:%d", EgressPort(s.Base))
		with.Ports = append(slices.Clone(s.Ports), shahab.Port{Port: EgressPort(s.Base), Target: addr, TCP: true, UDP: true})
		s = &with
		listen := addr
		if methods[0].Engine == "gre" {
			listen = fmt.Sprintf("0.0.0.0:%d", EgressPort(s.Base)) // see egress
		}
		if err := s.egress(exit, listen); err != nil {
			return nil, nil, err
		}
	}
	for _, c := range carriers {
		if slices.ContainsFunc(methods, func(m Method) bool { return m.Carrier == c.name }) {
			s.carrier(c.name, entry, exit)
		}
	}
	for _, p := range s.Ports {
		if p.Port == EgressPort(s.Base) {
			continue // for this server itself, not for anybody outside
		}
		if p.TCP {
			entry.Open = append(entry.Open, fmt.Sprintf("%d/tcp", p.Port))
		}
		if p.UDP {
			entry.Open = append(entry.Open, fmt.Sprintf("%d/udp", p.Port))
		}
	}
	switch methods[0].Engine {
	case "shahab":
		err = s.shahab(methods, entry, exit)
	case "frp":
		err = s.frp(methods[0], entry, exit)
	case "gre":
		err = s.nat(methods[0], entry)
	}
	return entry, exit, err
}

func newPlan() *Plan { return &Plan{Files: map[string]File{}} }

func (p *Plan) unit(name, body string) {
	p.Files[unitDir+"/"+name+".service"] = File{[]byte(body), 0o644}
	p.Units = append(p.Units, name+".service")
}

func service(description, after, exec string) string {
	return fmt.Sprintf(`# Written by the Shahab panel; changes here are overwritten.
[Unit]
Description=%s
After=network-online.target%s
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
ExecStart=%s
Restart=always
RestartSec=2
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
`, description, after, exec)
}

func oneshot(description, script string) string {
	return fmt.Sprintf(`# Written by the Shahab panel; changes here are overwritten.
[Unit]
Description=%s
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/sh %s up
ExecStop=/bin/sh %s down

[Install]
WantedBy=multi-user.target
`, description, script, script)
}

// carrier is a kernel tunnel of our own between the two servers. GRE carries a key,
// so ours lives beside any other GRE tunnel between the same two. "greudp" wraps it
// in UDP; "ipip" and "sit" are other IP protocols, for when GRE itself is blocked.
func (s *Spec) carrier(kind string, entry, exit *Plan) {
	in, out := s.inner(kind)
	dev := s.device(kind)
	port := s.Base + 2
	side := func(p *Plan, self, peer Side, addr string) {
		what, up, down := "", "modprobe ip_gre 2>/dev/null\n", ""
		switch kind {
		case "ipip":
			what, up = "type ipip", "modprobe ipip 2>/dev/null\n"
		case "sit":
			what, up = "type sit mode ipip", "modprobe sit 2>/dev/null\n"
		case "greudp":
			what = fmt.Sprintf("type gre key %d encap fou encap-sport %d encap-dport %d", 7_400_000+s.ID, port, port) // a key of its own: the kernel tells the two apart by nothing else
			up += fmt.Sprintf("modprobe fou 2>/dev/null; ip fou add port %d ipproto 47\n", port)
			down = fmt.Sprintf("ip fou del port %d 2>/dev/null\n", port)
			p.Open = append(p.Open, fmt.Sprintf("%d/udp", port))
		default:
			what = fmt.Sprintf("type gre key %d", 7_300_000+s.ID)
		}
		script := fmt.Sprintf(`# Written by the Shahab panel; changes here are overwritten.
ip link del %[1]s 2>/dev/null
%[2]s[ "$1" = up ] || exit 0
%[3]sset -e
ip link add %[1]s %[4]s local %[5]s remote %[6]s ttl 255
ip link set %[1]s mtu 1400 txqueuelen 10000 up
ip addr add %[7]s/30 dev %[1]s
# A connection starts with a bigger first burst. Over a long way that is what small
# pages wait for; measured, they come a quarter sooner.
ip route change "$(ip -4 route show dev %[1]s proto kernel | awk 'NR==1{print $1}')" dev %[1]s proto kernel scope link src %[7]s initcwnd 40 initrwnd 40 || true
`, dev, down, up, what, self.Local, peer.Public, addr)
		path := confDir + "/" + s.name(kind) + ".sh"
		p.Files[path] = File{[]byte(script), 0o700}
		p.unit(s.name(kind), oneshot(fmt.Sprintf("Shahab link %d %s carrier", s.ID, kind), path))
	}
	side(entry, s.Entry, s.Exit, in)
	side(exit, s.Exit, s.Entry, out)
	// The Iran server may sit behind a router that knows of the carrier only while
	// packets leave through it, so it is the one that keeps talking.
	entry.unit(s.name(kind+"hold"), service(fmt.Sprintf("Shahab link %d %s keepalive", s.ID, kind),
		" "+s.name(kind)+".service", "/bin/sh -c 'exec ping -q -i 5 "+out+" >/dev/null'"))
}

func (s *Spec) shahab(methods []Method, entry, exit *Plan) error {
	in := shahab.Config{ID: fmt.Sprintf("l%d", s.ID), Role: shahab.Entry, Token: s.Token, Ports: s.Ports, Balance: s.Balance}
	out := in
	out.Role = shahab.Exit
	after := ""
	reverse := true // how the UDP channel goes: abroad if any method does
	for _, m := range methods {
		port := s.Base
		if m.Kind == shahab.KindPlain {
			port++
		}
		proto := "tcp"
		if m.Kind == shahab.KindQUIC {
			proto = "udp"
		}
		entryAddr, exitAddr := s.Entry.Public, s.Exit.Public
		if m.Carrier != "" {
			entryAddr, exitAddr = s.inner(m.Carrier)
			port = s.Base + carriers[carrierIndex(m.Carrier)].port
			if m.Kind == shahab.KindPlain {
				port = s.Base + 8 // beside the encrypted path in the same carrier
			}
			if unit := " " + s.name(m.Carrier) + ".service"; !strings.Contains(after, unit) {
				after += unit
			}
		}
		p := shahab.Path{Name: m.ID, Kind: m.Kind, SNI: s.SNI, Weight: s.Weights[m.ID]}
		listen, dial := p, p
		listen.Listen = fmt.Sprintf("0.0.0.0:%d", port)
		open := fmt.Sprintf("%d/%s", port, proto)
		if m.Reverse {
			dial.Dial = net.JoinHostPort(entryAddr, strconv.Itoa(port))
			in.Paths, out.Paths = append(in.Paths, listen), append(out.Paths, dial)
			entry.Open = append(entry.Open, open)
		} else {
			dial.Dial = net.JoinHostPort(exitAddr, strconv.Itoa(port))
			in.Paths, out.Paths = append(in.Paths, dial), append(out.Paths, listen)
			exit.Open = append(exit.Open, open)
			reverse = false
		}
	}
	port := strconv.Itoa(s.Base + 1)
	if reverse {
		in.Datagram.Listen, out.Datagram.Dial = "0.0.0.0:"+port, net.JoinHostPort(s.Entry.Public, port)
		entry.Open = append(entry.Open, port+"/udp")
	} else {
		// Inside the carriers first: over the open internet out of Iran most UDP is lost.
		for _, m := range methods {
			if m.Carrier == "" || m.Reverse {
				continue
			}
			_, there := s.inner(m.Carrier)
			if way := net.JoinHostPort(there, port); !slices.Contains(in.Datagram.Dials, way) {
				in.Datagram.Dials = append(in.Datagram.Dials, way)
			}
		}
		in.Datagram.Dial, out.Datagram.Listen = net.JoinHostPort(s.Exit.Public, port), "0.0.0.0:"+port
		exit.Open = append(exit.Open, port+"/udp")
	}
	for _, e := range []struct {
		p *Plan
		c shahab.Config
	}{{entry, in}, {exit, out}} {
		raw, err := json.MarshalIndent(e.c, "", "  ")
		if err != nil {
			return err
		}
		check := e.c
		if err := check.Validate(); err != nil {
			return err
		}
		path := confDir + "/" + s.name("engine") + ".json"
		e.p.Files[path] = File{raw, 0o600}
		e.p.Needs = append(e.p.Needs, "shahab")
		e.p.unit(s.name("engine"), service(fmt.Sprintf("Shahab link %d", s.ID), after,
			fmt.Sprintf("%s/shahab run %s %s", programDir, path, SocketPath(s.ID))))
	}
	return nil
}

// egress is the way out itself. In the kernel's own forwarding the packets arrive from
// the carrier, so there it listens on all addresses; the password is what guards it.
func (s *Spec) egress(exit *Plan, addr string) error {
	raw, err := json.Marshal(shahab.EgressConfig{Listen: addr, Password: EgressPassword(s.Token)})
	if err != nil {
		return err
	}
	path := confDir + "/" + s.name("out") + ".json"
	exit.Files[path] = File{raw, 0o600}
	exit.Needs = append(exit.Needs, "shahab")
	exit.unit(s.name("out"), service(fmt.Sprintf("Shahab link %d way out", s.ID), "", fmt.Sprintf("%s/shahab exit %s", programDir, path)))
	return nil
}

func (s *Spec) frp(m Method, entry, exit *Plan) error {
	server := s.Entry.Public
	after, bind := "", "0.0.0.0"
	if m.Carrier != "" {
		server, _ = s.inner(m.Carrier)
		after = " " + s.name(m.Carrier) + ".service"
	}
	port := s.Base + 2
	q := strconv.Quote
	var srv, cli bytes.Buffer
	fmt.Fprintf(&srv, `bindAddr = %s
bindPort = %d
auth.token = %s
transport.tcpMux = false
transport.maxPoolCount = 200
transport.tls.force = true
udpPacketSize = 1500
log.level = "warn"
`, q(bind), port, q(s.Token))
	fmt.Fprintf(&cli, `serverAddr = %s
serverPort = %d
loginFailExit = false
auth.token = %s
transport.tcpMux = false
transport.poolCount = 50
transport.tls.enable = true
udpPacketSize = 1500
log.level = "warn"
`, q(server), port, q(s.Token))
	for _, p := range s.Ports {
		host, target, err := net.SplitHostPort(p.Target)
		if err != nil {
			return err
		}
		for _, proto := range []string{"tcp", "udp"} {
			if proto == "tcp" && !p.TCP || proto == "udp" && !p.UDP {
				continue
			}
			fmt.Fprintf(&cli, "\n[[proxies]]\nname = \"%s-%d\"\ntype = \"%s\"\nlocalIP = %s\nlocalPort = %s\nremotePort = %d\n",
				proto, p.Port, proto, q(host), target, p.Port)
			if p.ProxyProtocol && proto == "tcp" {
				cli.WriteString("transport.proxyProtocolVersion = \"v2\"\n")
			}
		}
	}
	if m.Carrier == "" {
		entry.Open = append(entry.Open, fmt.Sprintf("%d/tcp", port))
	}
	for _, e := range []struct {
		p       *Plan
		program string
		conf    []byte
	}{{entry, "frps", srv.Bytes()}, {exit, "frpc", cli.Bytes()}} {
		path := confDir + "/" + s.name("frp") + ".toml"
		e.p.Files[path] = File{e.conf, 0o600}
		e.p.Needs = append(e.p.Needs, e.program)
		e.p.unit(s.name("frp"), service(fmt.Sprintf("Shahab link %d (FRP)", s.ID), after,
			fmt.Sprintf("%s/%s -c %s", programDir, e.program, path)))
	}
	return nil
}

// nat forwards inside the kernel: nothing is faster, and nothing is hidden.
func (s *Spec) nat(m Method, entry *Plan) error {
	_, exit := s.inner(m.Carrier)
	dev := s.device(m.Carrier)
	table := fmt.Sprintf("shahab_l%d", s.ID)
	var rules strings.Builder
	for _, p := range s.Ports {
		host, target, err := net.SplitHostPort(p.Target)
		if err != nil {
			return err
		}
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return fmt.Errorf("%s can only reach services on the foreign server itself, not %s", m.ID, host)
		}
		for _, proto := range []string{"tcp", "udp"} {
			if proto == "tcp" && p.TCP || proto == "udp" && p.UDP {
				fmt.Fprintf(&rules, "    fib daddr type local %s dport %d dnat to %s:%s\n", proto, p.Port, exit, target)
			}
		}
	}
	script := fmt.Sprintf(`# Written by the Shahab panel; changes here are overwritten.
nft delete table ip %[1]s 2>/dev/null
while iptables -D FORWARD -i %[2]s -j ACCEPT 2>/dev/null; do :; done
while iptables -D FORWARD -o %[2]s -j ACCEPT 2>/dev/null; do :; done
[ "$1" = up ] || exit 0
set -e
sysctl -qw net.ipv4.ip_forward=1
if command -v iptables >/dev/null; then
  iptables -I FORWARD -i %[2]s -j ACCEPT; iptables -I FORWARD -o %[2]s -j ACCEPT
fi
nft -f - <<'RULES'
table ip %[1]s {
  chain pre {
    type nat hook prerouting priority dstnat;
%[3]s  }
  chain out {
    type nat hook output priority -100;
%[3]s  }
  chain post {
    type nat hook postrouting priority srcnat;
    oifname "%[2]s" masquerade
  }
  chain mss {
    type filter hook forward priority mangle;
    oifname "%[2]s" tcp flags syn tcp option maxseg size set 1340
    iifname "%[2]s" tcp flags syn tcp option maxseg size set 1340
  }
}
RULES
`, table, dev, rules.String())
	path := confDir + "/" + s.name("nat") + ".sh"
	entry.Files[path] = File{[]byte(script), 0o700}
	entry.unit(s.name("nat"), oneshot(fmt.Sprintf("Shahab link %d forwarding", s.ID), path))
	return nil
}

// ExitInner is the foreign server's address inside a carrier.
func (s *Spec) ExitInner(carrier string) string {
	_, out := s.inner(carrier)
	return out
}
