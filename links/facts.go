package links

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Facts is what a server is and what is taken on it.
type Facts struct {
	Arch    string `json:"arch"` // amd64 | arm64
	OS      string `json:"os"`
	Kernel  string `json:"kernel"`
	CPUs    int    `json:"cpus"`
	MemMB   int    `json:"memMB"`
	Address string `json:"address"` // its own address towards the internet
	BBR     bool   `json:"bbr"`
	Nft     bool   `json:"nft"`
	UFW     bool   `json:"ufw"`
	TCP     []int  `json:"tcp"` // ports in use
	UDP     []int  `json:"udp"`
}

const factsScript = `
echo "arch=$(uname -m)"; echo "kernel=$(uname -r)"; echo "cpus=$(nproc)"
. /etc/os-release 2>/dev/null; echo "os=${PRETTY_NAME:-unknown}"
echo "mem=$(awk '/MemTotal/{print int($2/1024)}' /proc/meminfo)"
echo "addr=$(ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -1)"
modprobe tcp_bbr 2>/dev/null; grep -qw bbr /proc/sys/net/ipv4/tcp_available_congestion_control && echo bbr=1
command -v nft >/dev/null && echo nft=1
command -v systemctl >/dev/null && echo systemd=1
command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q 'Status: active' && echo ufw=1
[ "$(id -u)" = 0 ] && echo root=1
echo "tcp=$(ss -ltnH 2>/dev/null | awk '{n=split($4,a,":"); print a[n]}' | sort -un | tr '\n' ',')"
echo "udp=$(ss -lunH 2>/dev/null | awk '{n=split($4,a,":"); print a[n]}' | sort -un | tr '\n' ',')"
`

// Inspect reads a server's facts and refuses one the tunnels cannot run on.
func Inspect(ctx context.Context, r Runner) (*Facts, error) {
	out, err := r.Run(ctx, factsScript)
	if err != nil {
		return nil, err
	}
	kv := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			kv[k] = v
		}
	}
	num := func(k string) int { n, _ := strconv.Atoi(kv[k]); return n }
	f := &Facts{OS: kv["os"], Kernel: kv["kernel"], CPUs: num("cpus"), MemMB: num("mem"), Address: kv["addr"],
		BBR: kv["bbr"] != "", Nft: kv["nft"] != "", UFW: kv["ufw"] != "", TCP: portList(kv["tcp"]), UDP: portList(kv["udp"])}
	switch kv["arch"] {
	case "x86_64":
		f.Arch = "amd64"
	case "aarch64":
		f.Arch = "arm64"
	default:
		return nil, fmt.Errorf("the tunnels do not run on a %q processor", kv["arch"])
	}
	if kv["root"] == "" {
		return nil, fmt.Errorf("this login is not root and cannot become root")
	}
	if kv["systemd"] == "" {
		return nil, fmt.Errorf("the server has no systemd")
	}
	return f, nil
}

func portList(s string) []int {
	out := []int{}
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(p); err == nil {
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out
}
