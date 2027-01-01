package links

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v2/shahab"
)

const tuning = `# Written by the Shahab panel: buffers and congestion control for long, fast paths.
net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr
net.core.rmem_max = 16777216
net.core.wmem_max = 16777216
net.ipv4.tcp_rmem = 4096 131072 16777216
net.ipv4.tcp_wmem = 4096 65536 16777216
net.ipv4.tcp_slow_start_after_idle = 0
net.ipv4.tcp_mtu_probing = 1
net.ipv4.tcp_notsent_lowat = 131072
net.core.somaxconn = 65535
net.core.netdev_max_backlog = 30000
net.ipv4.tcp_max_syn_backlog = 65535
`

// Prepare puts the needed programs and the kernel settings on a server. Programs that
// are already there, byte for byte, are not sent again.
func Prepare(ctx context.Context, r Runner, f *Facts, needs []string) error {
	out, err := r.Run(ctx, "sha256sum "+programDir+"/* 2>/dev/null; cat /etc/sysctl.d/98-shahab.conf 2>/dev/null | sha256sum | sed 's/-/tuning/'")
	if err != nil {
		return err
	}
	have := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if sum, path, ok := strings.Cut(line, " "); ok {
			have[strings.TrimSpace(path)] = sum
		}
	}
	for _, name := range needs {
		prog, err := program(ctx, name, f.Arch)
		if err != nil {
			return err
		}
		if have[programDir+"/"+name] == prog.sum {
			continue
		}
		path := programDir + "/" + name
		if err := r.Put(ctx, path+".gz", prog.gz, 0o600); err != nil {
			return fmt.Errorf("sending %s: %w", name, err)
		}
		// Replaced by rename: the running copy keeps its own file.
		if _, err := r.Run(ctx, fmt.Sprintf(`set -e; gzip -dc %[1]s.gz > %[1]s.new; rm -f %[1]s.gz
echo "%[2]s  %[1]s.new" | sha256sum -c --quiet
chmod 755 %[1]s.new; mv -f %[1]s.new %[1]s`, path, prog.sum)); err != nil {
			return fmt.Errorf("installing %s: %w", name, err)
		}
	}
	if have["tuning"] != sumHex([]byte(tuning)) {
		if err := r.Put(ctx, "/etc/sysctl.d/98-shahab.conf", []byte(tuning), 0o644); err != nil {
			return err
		}
		if _, err := r.Run(ctx, "modprobe tcp_bbr 2>/dev/null; sysctl -q -p /etc/sysctl.d/98-shahab.conf 2>/dev/null; true"); err != nil {
			return err
		}
	}
	return nil
}

// Apply makes a server run exactly this plan for the link: what changed is written,
// what is no longer part of it is stopped and removed. A change the running engine
// can take live is given to it live, so nobody is disconnected by an added port.
func Apply(ctx context.Context, r Runner, id int, p *Plan) error {
	prefix := fmt.Sprintf("shahab-l%d-", id)
	out, err := r.Run(ctx, fmt.Sprintf("sha256sum %s/%s* %s/%s* 2>/dev/null; true", confDir, prefix, unitDir, prefix))
	if err != nil {
		return err
	}
	have := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if sum, path, ok := strings.Cut(line, "  "); ok {
			have[strings.TrimSpace(path)] = sum
		}
	}
	var script strings.Builder
	script.WriteString("set -u\nfail=0\n")
	// Old parts go first, since a new part may want their port.
	var stale []string
	for path := range have {
		if _, keep := p.Files[path]; !keep {
			stale = append(stale, path)
		}
	}
	sort.Strings(stale)
	for _, path := range stale {
		if unit, ok := strings.CutPrefix(path, unitDir+"/"); ok {
			fmt.Fprintf(&script, "systemctl disable --now %s >/dev/null 2>&1\n", quote(unit))
		}
	}
	for _, path := range stale {
		fmt.Fprintf(&script, "rm -f %s\n", quote(path))
	}
	changed := map[string]bool{}
	paths := make([]string, 0, len(p.Files))
	for path, f := range p.Files {
		paths = append(paths, path)
		changed[path] = have[path] != sumHex(f.Data)
	}
	sort.Strings(paths)
	for _, path := range paths {
		if changed[path] {
			if err := r.Put(ctx, path, p.Files[path].Data, p.Files[path].Mode); err != nil {
				return fmt.Errorf("writing %s: %w", path, err)
			}
		}
	}
	script.WriteString("systemctl daemon-reload\n")
	carrierChanged := false
	isCarrier := func(part string) bool {
		return slices.ContainsFunc(carriers, func(c carrierKind) bool { return c.name == part })
	}
	several := 0
	for _, unit := range p.Units {
		if isCarrier(strings.TrimSuffix(strings.TrimPrefix(unit, prefix), ".service")) {
			several++
		}
	}
	for _, unit := range p.Units {
		part := strings.TrimSuffix(strings.TrimPrefix(unit, prefix), ".service")
		unitChanged := changed[unitDir+"/"+unit]
		confChanged := false
		for _, path := range paths {
			if strings.HasPrefix(path, confDir+"/"+prefix+part+".") && changed[path] {
				confChanged = true
			}
		}
		q := quote(unit)
		// One of several carriers that this kernel or network does not have only costs
		// the paths inside it.
		failed := "fail=1"
		if several > 1 && isCarrier(strings.TrimSuffix(part, "hold")) {
			failed = "true"
		}
		switch {
		case unitChanged || carrierChanged:
			fmt.Fprintf(&script, "systemctl enable -q %[1]s; systemctl restart %[1]s || %[2]s\n", q, failed)
		case confChanged && part == "engine":
			fmt.Fprintf(&script, `if systemctl is-active -q %[1]s && %[2]s/shahab ctl %[3]s '{"cmd":"reload"}' 2>/dev/null | grep -q '"ok"'; then :; else systemctl restart %[1]s || fail=1; fi
`, q, programDir, SocketPath(id))
		case confChanged:
			fmt.Fprintf(&script, "systemctl restart %s || %s\n", q, failed)
		default:
			fmt.Fprintf(&script, "systemctl enable -q %[1]s; systemctl start %[1]s || %[2]s\n", q, failed)
		}
		if isCarrier(part) {
			carrierChanged = carrierChanged || unitChanged || confChanged
		}
	}
	for _, open := range p.Open {
		port, proto, _ := strings.Cut(open, "/")
		fmt.Fprintf(&script, `if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q 'Status: active'; then ufw allow %s/%s >/dev/null; fi
if command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; then firewall-cmd -q --add-port=%s/%s; firewall-cmd -q --permanent --add-port=%s/%s; fi
`, port, proto, port, proto, port, proto)
	}
	script.WriteString(`if [ $fail = 1 ]; then for u in ` + strings.Join(p.Units, " ") + `; do systemctl is-active -q $u || journalctl -u $u -n 3 --no-pager -o cat >&2; done; exit 1; fi
`)
	_, err = r.Run(ctx, script.String())
	return err
}

// Remove takes everything of a link off a server.
func Remove(ctx context.Context, r Runner, id int) error { return Apply(ctx, r, id, newPlan()) }

// Control asks the running engine something.
func Control(ctx context.Context, r Runner, id int, req shahab.Request, answer any) error {
	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}
	out, err := r.Run(ctx, fmt.Sprintf("%s/shahab ctl %s %s", programDir, SocketPath(id), quote(string(raw))))
	if err != nil {
		return err
	}
	var failed struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(out), &failed) == nil && failed.Error != "" {
		return fmt.Errorf("%s", failed.Error)
	}
	return json.Unmarshal([]byte(out), answer)
}

// BenchPort measures what a link's own port carries, whichever engine runs it. The
// spec must forward the test port: see BenchSpec.
func BenchPort(ctx context.Context, entry, exit Runner, s *Spec, seconds, streams int) (*shahab.BenchResult, error) {
	secret, port := s.Token[:32], benchPort(s)
	unit := fmt.Sprintf("shahab-l%d-benchd", s.ID)
	life := seconds*4 + 60
	start := fmt.Sprintf("systemctl stop %[1]s 2>/dev/null; systemctl reset-failed %[1]s 2>/dev/null; systemd-run -q --unit=%[1]s %[2]s/shahab benchd 0.0.0.0:%[3]d %[4]s %[5]d",
		unit, programDir, port, secret, life)
	if _, err := exit.Run(ctx, start); err != nil {
		return nil, err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, _ = exit.Run(ctx, "systemctl stop "+unit+" 2>/dev/null; true")
	}()
	// The engine may need a moment to find its other end.
	out, err := entry.Run(ctx, fmt.Sprintf(`for i in 1 2 3 4 5 6; do o=$(%[1]s/shahab bench %[6]s:%[2]d %[3]s %[4]d %[5]d 2>/tmp/shahab-bench.$$) && { echo "$o"; rm -f /tmp/shahab-bench.$$; exit 0; }; sleep 2; done
cat /tmp/shahab-bench.$$ >&2; rm -f /tmp/shahab-bench.$$; exit 1`, programDir, port, secret, seconds, streams, s.Entry.Local))
	if err != nil {
		return nil, err
	}
	res := &shahab.BenchResult{}
	return res, json.NewDecoder(bytes.NewBufferString(out)).Decode(res)
}

func benchPort(s *Spec) int { return s.Base + 5 }

// BenchSpec is the link with the speed test's port in place of the users' ports.
func BenchSpec(s Spec) *Spec {
	s.Ports = []shahab.Port{{Port: benchPort(&s), Target: fmt.Sprintf("127.0.0.1:%d", benchPort(&s)), TCP: true}}
	s.Balance = false
	return &s
}

// Score puts one number on a result: mostly download, and a path that makes
// everything wait while it is busy loses for it.
func Score(r *shahab.BenchResult) float64 {
	if r == nil {
		return 0
	}
	s := r.DownMbps*0.7 + r.UpMbps*0.3
	if extra := r.LoadedMs - r.RttMs - 100; extra > 0 {
		s /= 1 + extra/300
	}
	return s
}

// Try installs one method for the speed test only and measures it.
func Try(ctx context.Context, entry, exit Runner, ef, xf *Facts, s *Spec, id string, seconds int) (*shahab.BenchResult, error) {
	in, out, err := Render(s, []string{id})
	if err != nil {
		return nil, err
	}
	// The speed test itself is part of the engine's program.
	if err := Prepare(ctx, entry, ef, append([]string{"shahab"}, in.Needs...)); err != nil {
		return nil, fmt.Errorf("Iran server: %w", err)
	}
	if err := Prepare(ctx, exit, xf, append([]string{"shahab"}, out.Needs...)); err != nil {
		return nil, fmt.Errorf("foreign server: %w", err)
	}
	if err := ApplyBoth(ctx, entry, exit, s.ID, in, out); err != nil {
		return nil, err
	}
	return BenchPort(ctx, entry, exit, s, seconds, 8)
}

// ApplyBoth applies a link to its two servers, Iran first: behind a router, the first
// packet of a carrier has to come from there.
func ApplyBoth(ctx context.Context, entry, exit Runner, id int, in, out *Plan) error {
	if err := Apply(ctx, entry, id, in); err != nil {
		return fmt.Errorf("Iran server: %w", err)
	}
	if err := Apply(ctx, exit, id, out); err != nil {
		return fmt.Errorf("foreign server: %w", err)
	}
	return nil
}
