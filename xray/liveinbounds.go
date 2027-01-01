package xray

import (
	"encoding/json"
	"sync"
)

// The panel puts a new or edited inbound straight into the running core. The
// configuration the process was started with knows nothing of that, and a plan made
// from it would add the inbound a second time, be refused, and end in the restart
// that disconnects everybody. So every such change is remembered here, per core,
// until a start or an applied plan makes the stored configuration true again.
var liveInbounds = struct {
	sync.Mutex
	byPort map[int]map[string]*InboundConfig // nil entry: taken out of the core
}{byPort: map[int]map[string]*InboundConfig{}}

func rememberInbound(port int, tag string, in *InboundConfig) {
	if port == 0 || tag == "" {
		return // a core on another server
	}
	liveInbounds.Lock()
	defer liveInbounds.Unlock()
	if liveInbounds.byPort[port] == nil {
		liveInbounds.byPort[port] = map[string]*InboundConfig{}
	}
	liveInbounds.byPort[port][tag] = in
}

func forgetInbounds(port int) {
	liveInbounds.Lock()
	defer liveInbounds.Unlock()
	delete(liveInbounds.byPort, port)
}

// RunningConfig is what the core runs right now: the configuration it was last
// given as a whole, with the inbounds changed in it since.
func (p *Process) RunningConfig() *Config {
	if p.config == nil {
		return nil
	}
	liveInbounds.Lock()
	defer liveInbounds.Unlock()
	return withLiveInbounds(p.config, liveInbounds.byPort[p.GetAPIPort()])
}

func withLiveInbounds(base *Config, changes map[string]*InboundConfig) *Config {
	if len(changes) == 0 {
		return base
	}
	out := *base
	out.InboundConfigs = nil
	seen := map[string]bool{}
	for _, in := range base.InboundConfigs {
		change, changed := changes[in.Tag]
		seen[in.Tag] = true
		switch {
		case !changed:
			out.InboundConfigs = append(out.InboundConfigs, in)
		case change != nil:
			out.InboundConfigs = append(out.InboundConfigs, *change)
		}
	}
	for tag, in := range changes {
		if in != nil && !seen[tag] {
			out.InboundConfigs = append(out.InboundConfigs, *in)
		}
	}
	return &out
}

func parseInbound(raw []byte) *InboundConfig {
	in := &InboundConfig{}
	if json.Unmarshal(raw, in) != nil {
		return nil
	}
	return in
}
