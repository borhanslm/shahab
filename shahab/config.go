// Package shahab is the panel's own tunnel between an Iran server and a foreign
// one. It runs as a small separate program (cmd/shahab) on both of them.
//
// Users connect to the ENTRY (the Iran server). Each of their connections travels
// alone over a connection of its own, a "lane", to the EXIT (the foreign server),
// which hands it to the service there. Lanes are opened and authenticated before
// they are needed, so a new user connection costs no extra round trip, and nothing
// is multiplexed, so one slow download never holds up another.
//
// Either side can be the one that dials: reverse (the exit dials the entry) or
// direct (the entry dials the exit, which needs no open port in Iran). A link can
// hold several paths of different kinds at once; when one dies, new connections
// move to the next.
package shahab

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
)

// Roles.
const (
	Entry = "entry"
	Exit  = "exit"
)

// Path kinds.
const (
	// KindTLS is TCP under TLS 1.3 with a browser's handshake. Encrypted.
	KindTLS = "tls"
	// KindQUIC is QUIC over UDP, for paths that lose packets. Encrypted.
	KindQUIC = "quic"
	// KindPlain authenticates and then relays inside the kernel, unencrypted. It is
	// for traffic that is already encrypted end to end, on servers short of CPU.
	KindPlain = "plain"
)

// Encrypted reports whether a path of this kind hides what it carries.
func Encrypted(kind string) bool { return kind == KindTLS || kind == KindQUIC }

// Path is one way between the two servers. Exactly one of Dial and Listen is set.
type Path struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Dial   string `json:"dial,omitempty"`
	Listen string `json:"listen,omitempty"`
	// Bind is the local address to dial from.
	Bind string `json:"bind,omitempty"`
	// SNI is the host name the TLS handshake shows.
	SNI string `json:"sni,omitempty"`
	// Weight is the path's measured speed, used only when balancing.
	Weight int `json:"weight,omitempty"`
}

// Port is one forwarded port.
type Port struct {
	// Port is what users connect to on the entry, and what names the service on the
	// wire. The exit looks the target up in its OWN list, so an entry can only
	// reach what the exit was configured to serve.
	Port   int    `json:"port"`
	Target string `json:"target"`
	TCP    bool   `json:"tcp"`
	UDP    bool   `json:"udp"`
	// ProxyProtocol sends the user's real address to the service (PROXY v2).
	ProxyProtocol bool `json:"proxyProtocol,omitempty"`
}

// Datagram is the encrypted UDP channel user UDP travels over.
type Datagram struct {
	Dial string `json:"dial,omitempty"`
	// Dials are more ways to the same other end, in order of preference: inside the
	// kernel tunnels, where nobody on the way sees UDP to drop.
	Dials  []string `json:"dials,omitempty"`
	Listen string   `json:"listen,omitempty"`
	Bind   string   `json:"bind,omitempty"`
}

// Config is one end of one link.
type Config struct {
	ID    string `json:"id"`
	Role  string `json:"role"`
	Token string `json:"token"` // 64 hex characters, the same on both ends
	// Paths in order of preference.
	Paths    []Path   `json:"paths"`
	Ports    []Port   `json:"ports"`
	Datagram Datagram `json:"datagram"`
	// Balance spreads connections over every healthy path instead of using the
	// first one.
	Balance bool `json:"balance,omitempty"`
	// MaxPool caps the lanes kept ready per path.
	MaxPool int `json:"maxPool,omitempty"`
	// Listen is the address the entry's user ports bind to.
	Listen string `json:"listen,omitempty"`
}

// LoadConfig reads and checks a configuration file.
func LoadConfig(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &Config{}
	if err := json.Unmarshal(raw, c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, c.Validate()
}

// Validate checks the configuration and fills its defaults.
func (c *Config) Validate() error {
	if c.Role != Entry && c.Role != Exit {
		return fmt.Errorf("role must be %s or %s", Entry, Exit)
	}
	if key, err := hex.DecodeString(c.Token); err != nil || len(key) != 32 {
		return errors.New("token must be 64 hex characters")
	}
	if len(c.Paths) == 0 {
		return errors.New("no path")
	}
	names := map[string]bool{}
	for _, p := range c.Paths {
		if p.Name == "" || names[p.Name] {
			return fmt.Errorf("path name %q is empty or used twice", p.Name)
		}
		names[p.Name] = true
		if p.Kind != KindTLS && p.Kind != KindQUIC && p.Kind != KindPlain {
			return fmt.Errorf("path %s: unknown kind %q", p.Name, p.Kind)
		}
		if (p.Dial == "") == (p.Listen == "") {
			return fmt.Errorf("path %s must either dial or listen", p.Name)
		}
		if _, _, err := net.SplitHostPort(p.Dial + p.Listen); err != nil {
			return fmt.Errorf("path %s: %w", p.Name, err)
		}
	}
	seen := map[int]bool{}
	for _, p := range c.Ports {
		if p.Port < 1 || p.Port > 65535 || seen[p.Port] {
			return fmt.Errorf("port %d is out of range or used twice", p.Port)
		}
		seen[p.Port] = true
		if c.Role == Exit {
			if _, _, err := net.SplitHostPort(p.Target); err != nil {
				return fmt.Errorf("port %d: target: %w", p.Port, err)
			}
		}
	}
	if c.MaxPool <= 0 {
		c.MaxPool = 64
	}
	if c.Listen == "" {
		c.Listen = "0.0.0.0"
	}
	return nil
}
