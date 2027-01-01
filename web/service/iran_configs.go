package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/logger"
	"github.com/mhsanaei/3x-ui/v2/shahab"
)

// The one button that makes every kind of config worth having for users in Iran. The
// order is the order of worth, since an Iran server behind a router may have only a
// few ports to give.

// ConfigKind is one kind the button can make.
type ConfigKind struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	UDP  bool   `json:"udp"`
}

// ConfigKinds lists them.
var ConfigKinds = []ConfigKind{
	{"reality", "VLESS REALITY", false},
	{"reality-xhttp", "VLESS REALITY XHTTP", false},
	{"hysteria2", "Hysteria2", true},
	{"ss2022", "Shadowsocks 2022", false},
	{"reality-grpc", "VLESS REALITY gRPC", false},
	{"trojan-reality", "Trojan REALITY", false},
	{"vmess-ws", "VMess WebSocket", false},
	{"vmess-http", "VMess TCP HTTP", false},
	{"tuic", "TUIC", true},
}

// MadeConfig is what became of one kind.
type MadeConfig struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Port      int    `json:"port"`
	InboundId int    `json:"inboundId"`
	Error     string `json:"error,omitempty"`
}

// BuildConfigs makes the chosen kinds (all of them when none is named), all for one
// account, on ports the link's Iran server can receive. The running link picks them
// up by itself.
func (s *LinkService) BuildConfigs(linkId int, kinds []string, prefix string) ([]MadeConfig, bool, error) {
	var open portSet
	taken := map[int]bool{}
	if linkId > 0 {
		l, err := s.link(linkId)
		if err != nil {
			return nil, false, err
		}
		entry, err := s.server(l.EntryId)
		if err != nil {
			return nil, false, err
		}
		if open, err = parsePortSet(entry.UserPorts); err != nil {
			return nil, false, err
		}
		for _, p := range list[shahab.Port](l.Ports) {
			taken[p.Port] = true
		}
		taken[entry.Port] = true
		if sub, err := s.settings.GetSubPort(); err == nil {
			taken[sub] = true
		}
	} else {
		// No tunnel carries them, so they are reached on this server itself, which may
		// be behind a router too.
		var here model.LinkServer
		if database.GetDB().Where("local = ?", true).Limit(1).Find(&here).RowsAffected == 1 {
			var err error
			if open, err = parsePortSet(here.UserPorts); err != nil {
				return nil, false, err
			}
		}
	}
	var out []MadeConfig
	restart := false
	for _, k := range ConfigKinds {
		if len(kinds) > 0 && !slices.Contains(kinds, k.ID) {
			continue
		}
		made := MadeConfig{ID: k.ID, Name: k.Name}
		in, again, err := s.buildConfig(k, strings.TrimSpace(prefix), open, taken)
		if err != nil {
			made.Error = err.Error()
		} else {
			made.Port, made.InboundId = in.Port, in.Id
			// The next kind is for the same account, which exists only once this one's
			// entry has been lifted into the accounts table.
			if serr := (&AccountService{}).SyncInboundAccounts(database.GetDB(), in.Id); serr != nil {
				logger.Warning("syncing the accounts of ", k.Name, ": ", serr)
			}
			taken[in.Port] = true
			restart = restart || again
		}
		out = append(out, made)
	}
	if len(out) == 0 {
		return nil, false, errors.New("choose at least one kind")
	}
	return out, restart, nil
}

func (s *LinkService) buildConfig(k ConfigKind, prefix string, open portSet, taken map[int]bool) (*model.Inbound, bool, error) {
	in := &model.Inbound{Listen: "0.0.0.0", Enable: true, Remark: strings.TrimSpace(prefix + " " + k.Name), Sniffing: presetSniffing}
	s.inbounds.fillConfigKind(in, k.ID)
	s.inbounds.BindSeededClientsToAccounts(in)
	if len(open) == 0 {
		for attempt := 0; ; attempt++ {
			port, err := s.inbounds.presetInboundPort(in)
			if err != nil {
				return nil, false, err
			}
			if taken[port] {
				if attempt > 20 {
					return nil, false, errors.New("no free port")
				}
				continue
			}
			in.Port, in.Tag = port, ""
			saved, again, err := s.inbounds.AddInbound(in)
			if err == nil || attempt > 3 || !isPresetPortError(err) {
				return saved, again, err
			}
		}
	}
	// Every number once, whatever the protocol: one port, one config, no confusion.
	used := map[int]bool{}
	var ports []int
	if err := database.GetDB().Model(&model.Inbound{}).Pluck("port", &ports).Error; err != nil {
		return nil, false, err
	}
	for _, p := range ports {
		used[p] = true
	}
	for _, r := range open {
		for port := r[0]; port <= r[1]; port++ {
			if used[port] || taken[port] {
				continue
			}
			if busy, _ := portInUse(presetPortNetwork(in), "", port); busy {
				continue
			}
			in.Port, in.Tag = port, ""
			saved, again, err := s.inbounds.AddInbound(in)
			if err != nil && isPresetPortError(err) {
				logger.Debug("port ", port, " refused for ", k.Name, ": ", err)
				continue
			}
			return saved, again, err
		}
	}
	return nil, false, fmt.Errorf("no port is left: open more ports on the Iran server and add them to its list")
}

// fillConfigKind writes the settings of one kind.
func (s *InboundService) fillConfigKind(in *model.Inbound, kind string) {
	stream := func(raw string, change func(map[string]any)) string {
		m := map[string]any{}
		if json.Unmarshal([]byte(raw), &m) != nil {
			return raw
		}
		change(m)
		return presetJSON(m)
	}
	path := "/" + presetRandomID(10)
	switch kind {
	case "reality":
		in.Protocol, in.Settings, in.StreamSettings = model.VLESS, s.presetVlessSettings(true), s.presetRealityStream()
	case "reality-xhttp":
		in.Protocol, in.Settings = model.VLESS, s.presetVlessSettings(false)
		in.StreamSettings = stream(s.presetRealityStream(), func(m map[string]any) {
			m["network"] = "xhttp"
			m["xhttpSettings"] = map[string]any{"path": path, "host": "", "mode": "auto", "headers": map[string]any{}}
		})
	case "reality-grpc":
		in.Protocol, in.Settings = model.VLESS, s.presetVlessSettings(false)
		in.StreamSettings = stream(s.presetRealityStream(), func(m map[string]any) {
			m["network"] = "grpc"
			m["grpcSettings"] = map[string]any{"serviceName": presetRandomID(8), "authority": "", "multiMode": false}
		})
	case "trojan-reality":
		in.Protocol, in.Settings, in.StreamSettings = model.Trojan, s.presetTrojanSettings(), s.presetRealityStream()
	case "ss2022":
		in.Protocol, in.Settings = model.Shadowsocks, s.presetShadowsocksSettings()
		in.StreamSettings = `{"network":"tcp","security":"none"}`
	case "hysteria2":
		in.Protocol, in.Settings = model.Hysteria, s.presetHysteriaSettings()
		in.StreamSettings = trustSelfSigned(s.presetHysteriaStream())
	case "tuic":
		in.Protocol, in.Settings = model.TUIC, s.presetTuicSettings()
		in.StreamSettings = trustSelfSigned(s.presetTuicStream())
	case "vmess-ws":
		in.Protocol, in.Settings = model.VMESS, s.presetVmessSettings()
		in.StreamSettings = presetJSON(map[string]any{"network": "ws", "security": "none",
			"wsSettings": map[string]any{"path": path, "host": "", "headers": map[string]any{}}})
	case "vmess-http":
		in.Protocol, in.Settings = model.VMESS, s.presetVmessSettings()
		in.StreamSettings = presetJSON(map[string]any{"network": "tcp", "security": "none",
			"tcpSettings": map[string]any{"header": map[string]any{"type": "http",
				"request": map[string]any{"version": "1.1", "method": "GET", "path": []string{"/"},
					"headers": map[string]any{"Host": []string{"www.speedtest.net"}}},
				"response": map[string]any{"version": "1.1", "status": "200", "reason": "OK", "headers": map[string]any{}}}}})
	}
}

// trustSelfSigned tells the users' programs to accept the certificate the panel made
// itself. With a real certificate nothing is added.
func trustSelfSigned(raw string) string {
	m := map[string]any{}
	if json.Unmarshal([]byte(raw), &m) != nil {
		return raw
	}
	tls, _ := m["tlsSettings"].(map[string]any)
	if tls == nil || tls["serverName"] != "localhost" {
		return raw
	}
	settings, _ := tls["settings"].(map[string]any)
	if settings == nil {
		settings = map[string]any{}
		tls["settings"] = settings
	}
	settings["allowInsecure"] = true
	return presetJSON(m)
}
