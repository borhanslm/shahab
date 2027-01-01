package links

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// Out of Iran, many networks let the first few kilobytes of a connection through and no
// more: signing in to a server abroad works, installing anything on it does not. The
// tunnel would cure that, but it is what has to be installed. So a small kernel tunnel is
// made with what little does get through, and the SSH connection goes in it.

var sideDoors = []struct{ kind, device string }{{"gre", "shcg"}, {"ipip", "shci"}, {"sit", "shcs"}}

// Carries says whether a server can be sent more than a few kilobytes. A connection that
// fails this is of no more use.
func Carries(ctx context.Context, r Runner) bool {
	s, ok := r.(*sshRunner)
	if !ok {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	out, err := s.exec(ctx, "wc -c", bytes.NewReader(make([]byte, 96<<10)))
	return err == nil && strings.TrimSpace(out) == fmt.Sprint(96<<10)
}

func sideAddrs(id, kind int) (here, there string) {
	n := id*len(sideDoors) + kind
	return fmt.Sprintf("10.253.%d.%d", n/64%256, n%64*4+1), fmt.Sprintf("10.253.%d.%d", n/64%256, n%64*4+2)
}

func sideScript(kind, dev, local, remote, addr string, key int) string {
	what := map[string]string{"gre": fmt.Sprintf("type gre key %d", key), "ipip": "type ipip", "sit": "type sit mode ipip"}[kind]
	module := map[string]string{"gre": "ip_gre", "ipip": "ipip", "sit": "sit"}[kind]
	return fmt.Sprintf(`modprobe %[1]s 2>/dev/null; ip link del %[2]s 2>/dev/null
ip link add %[2]s %[3]s local %[4]s remote %[5]s ttl 255 && ip link set %[2]s mtu 1400 up && ip addr add %[6]s/30 dev %[2]s
`, module, dev, what, local, remote, addr)
}

// ViaSideDoor connects to a server through a side door made earlier, if there is one.
func ViaSideDoor(ctx context.Context, s Server, id int) Runner {
	for i := range sideDoors {
		_, there := sideAddrs(id, i)
		if !answers(ctx, there, s.Port, 4*time.Second) {
			continue
		}
		inside := s
		inside.Host = there
		if r, _, err := Dial(ctx, inside); err == nil {
			if Carries(ctx, r) {
				return r
			}
			r.Close()
		}
	}
	return nil
}

func answers(ctx context.Context, host string, port int, within time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, fmt.Sprint(port)))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// OpenSideDoor makes one over a fresh connection to the server, and connects through it.
// The server has to hold the key that is pinned, the same as on the front door.
func OpenSideDoor(ctx context.Context, s Server, id int) (Runner, error) {
	front, seen, err := Dial(ctx, s)
	if err != nil {
		return nil, err
	}
	defer front.Close()
	if s.HostKey == "" {
		s.HostKey = seen
	}
	// How each side sees the other, routers on the way included.
	out, err := front.Run(ctx, `echo "$SSH_CONNECTION"`)
	if err != nil {
		return nil, err
	}
	seenAs := strings.Fields(out)
	remote := net.ParseIP(s.Host)
	if remote == nil {
		if ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", s.Host); err == nil && len(ips) > 0 {
			remote = ips[0]
		}
	}
	if len(seenAs) < 3 || remote == nil || remote.To4() == nil {
		return nil, errors.New("the server's address could not be worked out")
	}
	probe, err := net.Dial("udp", net.JoinHostPort(remote.String(), "9")) // sends nothing
	if err != nil {
		return nil, err
	}
	own := probe.LocalAddr().(*net.UDPAddr).IP.String()
	probe.Close()
	for i, d := range sideDoors {
		here, there := sideAddrs(id, i)
		dev, key := fmt.Sprintf("%s%d", d.device, id), 7_200_000+id
		if _, err := (localRunner{}).Run(ctx, sideScript(d.kind, dev, own, remote.String(), here, key)); err != nil {
			continue
		}
		if _, err := front.Run(ctx, sideScript(d.kind, dev, seenAs[2], seenAs[0], there, key)); err == nil {
			for try := 0; try < 4; try++ { // the first packet may only teach a router
				if answers(ctx, there, s.Port, 2*time.Second) {
					if r := ViaSideDoor(ctx, s, id); r != nil {
						return r, nil
					}
					break
				}
			}
		}
		_, _ = (localRunner{}).Run(ctx, "ip link del "+dev+" 2>/dev/null; true")
		_, _ = front.Run(ctx, "ip link del "+dev+" 2>/dev/null; true")
	}
	return nil, errors.New("the way to this server lets only a few kilobytes through, and neither GRE, IPIP nor SIT gets past it")
}

// CloseSideDoor takes this server's end away.
func CloseSideDoor(ctx context.Context, id int) {
	for _, d := range sideDoors {
		_, _ = (localRunner{}).Run(ctx, fmt.Sprintf("ip link del %s%d 2>/dev/null; true", d.device, id))
	}
}
