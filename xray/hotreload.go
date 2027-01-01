package xray

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v2/config"
	"github.com/mhsanaei/3x-ui/v2/logger"
	"github.com/mhsanaei/3x-ui/v2/util/json_util"

	"github.com/xtls/xray-core/app/proxyman/command"
)

// Hot reload: moving the RUNNING core from one configuration to another without
// stopping it.
//
// Restarting the core drops every live connection on the box, so a change to one
// account must never be applied that way: switching one customer off used to
// disconnect all the others. Everything a client write can change is something
// the core can take live - the account list of an inbound, a whole inbound, the
// routing rules - and only what it cannot (outbounds, dns, policy, ...) still
// needs the restart.

// UserChange is the account difference of ONE inbound.
type UserChange struct {
	Tag      string
	Protocol string
	// Method is the inbound-level shadowsocks cipher, empty elsewhere.
	Method string
	// Want is every account the inbound must serve, by lower-cased email.
	Want map[string]map[string]any
	// Changed names the accounts whose entry differs from the running
	// configuration, so a rotated credential is replaced rather than skipped
	// for "already being there".
	Changed map[string]bool
}

// HotPlan is what has to happen to the running core. Restart is set when the
// difference includes something the core cannot take live.
type HotPlan struct {
	Restart bool
	Reason  string

	Users   []UserChange
	Remove  []string
	Add     []InboundConfig
	Routing json_util.RawMessage
}

// userProtocols are the inbounds whose account list the core can edit in place.
var userProtocols = map[string]bool{
	"vmess": true, "vless": true, "trojan": true, "shadowsocks": true,
	"hysteria": true, "hysteria2": true, "anytls": true, "tuic": true, "naive": true,
}

func restartPlan(reason string) *HotPlan { return &HotPlan{Restart: true, Reason: reason} }

// sameJSON compares two sections by meaning: key order and whitespace are not a
// change, and a restart for them would be a disconnect for nothing.
func sameJSON(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	var x, y any
	if len(a) > 0 && json.Unmarshal(a, &x) != nil {
		return false
	}
	if len(b) > 0 && json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// PlanHotReload works out how to take a core running `old` to `next`.
func PlanHotReload(old, next *Config) *HotPlan {
	if old == nil || next == nil {
		return restartPlan("no running configuration")
	}
	for _, s := range []struct {
		name string
		a, b []byte
	}{
		{"log", old.LogConfig, next.LogConfig},
		{"dns", old.DNSConfig, next.DNSConfig},
		{"outbounds", old.OutboundConfigs, next.OutboundConfigs},
		{"transport", old.Transport, next.Transport},
		{"policy", old.Policy, next.Policy},
		{"api", old.API, next.API},
		{"stats", old.Stats, next.Stats},
		{"reverse", old.Reverse, next.Reverse},
		{"fakedns", old.FakeDNS, next.FakeDNS},
		{"observatory", old.Observatory, next.Observatory},
		{"burstObservatory", old.BurstObservatory, next.BurstObservatory},
		{"metrics", old.Metrics, next.Metrics},
	} {
		if !sameJSON(s.a, s.b) {
			return restartPlan(s.name + " changed")
		}
	}

	plan := &HotPlan{}
	if !sameJSON(old.RouterConfig, next.RouterConfig) {
		if !onlyRulesDiffer(old.RouterConfig, next.RouterConfig) {
			return restartPlan("routing options changed")
		}
		if !apiHasRoutingService(old.API) {
			return restartPlan("the running core has no routing api")
		}
		plan.Routing = next.RouterConfig
	}

	before, ok := inboundsByTag(old.InboundConfigs)
	if !ok {
		return restartPlan("an inbound has no usable tag")
	}
	after, ok := inboundsByTag(next.InboundConfigs)
	if !ok {
		return restartPlan("an inbound has no usable tag")
	}
	for tag := range before {
		if _, kept := after[tag]; !kept {
			if tag == "api" {
				return restartPlan("the api inbound was removed")
			}
			plan.Remove = append(plan.Remove, tag)
		}
	}
	sort.Strings(plan.Remove)

	for i := range next.InboundConfigs {
		in := next.InboundConfigs[i]
		prev, existed := before[in.Tag]
		if !existed {
			plan.Add = append(plan.Add, in)
			continue
		}
		oldUsers, oldRest, okOld := splitClients(prev)
		newUsers, newRest, okNew := splitClients(&in)
		if userProtocols[in.Protocol] && okOld && okNew &&
			sameInboundShell(prev, &in) && reflect.DeepEqual(oldRest, newRest) {
			// Listed even when nothing differs on paper: an account can be live in
			// the core without being in `old` (every add goes straight to the core),
			// so the real list is compared when the plan is applied.
			changed := map[string]bool{}
			for email, entry := range newUsers {
				if prevEntry, had := oldUsers[email]; had && !reflect.DeepEqual(prevEntry, entry) {
					changed[email] = true
				}
			}
			method, _ := newRest["method"].(string)
			plan.Users = append(plan.Users, UserChange{
				Tag: in.Tag, Protocol: in.Protocol, Method: method,
				Want: newUsers, Changed: changed,
			})
			continue
		}
		if sameInbound(prev, &in) {
			continue
		}
		if in.Tag == "api" {
			return restartPlan("the api inbound changed")
		}
		plan.Remove = append(plan.Remove, in.Tag)
		plan.Add = append(plan.Add, in)
	}
	return plan
}

func inboundsByTag(list []InboundConfig) (map[string]*InboundConfig, bool) {
	out := make(map[string]*InboundConfig, len(list))
	for i := range list {
		tag := list[i].Tag
		if tag == "" || out[tag] != nil {
			return nil, false
		}
		out[tag] = &list[i]
	}
	return out, true
}

func sameInboundShell(a, b *InboundConfig) bool {
	return a.Port == b.Port && a.Protocol == b.Protocol && a.Tag == b.Tag &&
		sameJSON(a.Listen, b.Listen) && sameJSON(a.StreamSettings, b.StreamSettings) &&
		sameJSON(a.Sniffing, b.Sniffing)
}

func sameInbound(a, b *InboundConfig) bool {
	return sameInboundShell(a, b) && sameJSON(a.Settings, b.Settings)
}

// splitClients separates an inbound's accounts from the rest of its settings. An
// account without an email cannot be addressed through the api, so it makes the
// inbound one that is replaced whole.
func splitClients(in *InboundConfig) (map[string]map[string]any, map[string]any, bool) {
	var settings map[string]any
	if json.Unmarshal(in.Settings, &settings) != nil || settings == nil {
		return nil, nil, false
	}
	raw, present := settings["clients"]
	if !present {
		return nil, nil, false
	}
	delete(settings, "clients")
	users := map[string]map[string]any{}
	list, _ := raw.([]any)
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, nil, false
		}
		email, _ := entry["email"].(string)
		key := strings.ToLower(strings.TrimSpace(email))
		if key == "" || users[key] != nil {
			return nil, nil, false
		}
		users[key] = entry
	}
	return users, settings, true
}

// onlyRulesDiffer reports whether the routing sections agree on everything the
// core cannot swap live, i.e. everything except the rules and the balancers.
func onlyRulesDiffer(a, b []byte) bool {
	strip := func(raw []byte) map[string]any {
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil || m == nil {
			return nil
		}
		delete(m, "rules")
		delete(m, "balancers")
		return m
	}
	x, y := strip(a), strip(b)
	return x != nil && y != nil && reflect.DeepEqual(x, y)
}

func apiHasRoutingService(api []byte) bool {
	var section struct {
		Services []string `json:"services"`
	}
	if json.Unmarshal(api, &section) != nil {
		return false
	}
	for _, s := range section.Services {
		if strings.EqualFold(s, "RoutingService") {
			return true
		}
	}
	return false
}

// EnsureRoutingService adds the routing api to the generated configuration, for
// the templates saved before the panel needed it.
func (c *Config) EnsureRoutingService() {
	var api map[string]any
	if len(c.API) == 0 || json.Unmarshal(c.API, &api) != nil || api == nil || apiHasRoutingService(c.API) {
		return
	}
	services, _ := api["services"].([]any)
	api["services"] = append(services, "RoutingService")
	if out, err := json.Marshal(api); err == nil {
		c.API = out
	}
}

// ListUsers returns the emails an inbound of the running core serves right now.
func (x *XrayAPI) ListUsers(inboundTag string) ([]string, error) {
	if x.HandlerServiceClient == nil {
		return nil, fmt.Errorf("xray api is not connected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := (*x.HandlerServiceClient).GetInboundUsers(ctx, &command.GetInboundUserRequest{Tag: inboundTag})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(resp.GetUsers()))
	for _, u := range resp.GetUsers() {
		if u.GetEmail() != "" {
			out = append(out, u.GetEmail())
		}
	}
	return out, nil
}

// userDiff decides which accounts to take out of the core and which to put in.
func (u *UserChange) userDiff(live []string) (remove []string, add []string) {
	have := make(map[string]bool, len(live))
	for _, email := range live {
		key := strings.ToLower(email)
		have[key] = true
		if u.Want[key] == nil || u.Changed[key] {
			remove = append(remove, email)
		}
	}
	for key := range u.Want {
		if !have[key] || u.Changed[key] {
			add = append(add, key)
		}
	}
	sort.Strings(remove)
	sort.Strings(add)
	return remove, add
}

func (u *UserChange) apiUser(key string) map[string]any {
	entry := u.Want[key]
	user := map[string]any{"cipher": u.Method}
	for _, field := range []string{"email", "id", "auth", "security", "flow", "password", "username"} {
		user[field], _ = entry[field].(string)
	}
	return user
}

// liveAddable is false for the shadowsocks ciphers AddUser has no account type
// for; such an inbound is replaced whole instead of being given a wrong account.
func (u *UserChange) liveAddable() bool {
	if u.Protocol != "shadowsocks" {
		return true
	}
	m := strings.ToLower(u.Method)
	return strings.HasPrefix(m, "2022-") || strings.Contains(m, "chacha20")
}

// ApplyHotPlan carries a plan out on the core this process runs. Any error means
// the core may be half-way, and the caller must fall back to a restart.
func (p *Process) ApplyHotPlan(plan *HotPlan, next *Config) error {
	if plan.Restart {
		return fmt.Errorf("a restart is needed: %s", plan.Reason)
	}
	api := XrayAPI{}
	if err := api.Init(p.GetAPIPort()); err != nil {
		return err
	}
	defer api.Close()

	byTag, _ := inboundsByTag(next.InboundConfigs)
	remove, add := append([]string{}, plan.Remove...), append([]InboundConfig{}, plan.Add...)
	for i := range plan.Users {
		u := &plan.Users[i]
		live, err := api.ListUsers(u.Tag)
		if err != nil {
			return fmt.Errorf("reading the accounts of %s: %w", u.Tag, err)
		}
		gone, fresh := u.userDiff(live)
		if len(fresh) > 0 && !u.liveAddable() {
			remove = append(remove, u.Tag)
			add = append(add, *byTag[u.Tag])
			continue
		}
		for _, email := range gone {
			if err := api.RemoveUser(u.Tag, email); err != nil && !strings.Contains(err.Error(), "not found") {
				return err
			}
		}
		for _, key := range fresh {
			if err := api.AddUser(u.Protocol, u.Tag, u.apiUser(key)); err != nil {
				return fmt.Errorf("adding %s to %s: %w", key, u.Tag, err)
			}
		}
	}
	for _, tag := range remove {
		if err := api.DelInbound(tag); err != nil {
			return fmt.Errorf("removing inbound %s: %w", tag, err)
		}
	}
	// Inbounds and rules go through the core's own command line rather than the
	// linked library: the bundled core is a patched build of another version, and
	// only it encodes its own protocols and routing messages exactly.
	if len(add) > 0 {
		if err := coreAPI(p.GetAPIPort(), "adi", map[string]any{"inbounds": add}); err != nil {
			return err
		}
	}
	if len(plan.Routing) > 0 {
		if err := coreAPI(p.GetAPIPort(), "adrules", map[string]any{"routing": plan.Routing}); err != nil {
			return err
		}
	}

	p.config = next
	forgetInbounds(p.GetAPIPort())
	p.saveConfig()
	return nil
}

// coreAPI runs one of the core's own api commands against the core on this port.
func coreAPI(port int, verb string, document map[string]any) error {
	data, err := json.Marshal(document)
	if err != nil {
		return err
	}
	// The core's -timeout covers its own geo file loading too, so the 3 second
	// default is not enough on a small server.
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, GetBinaryPath(), "api", verb,
		fmt.Sprintf("--server=127.0.0.1:%d", port), "--timeout=30", "stdin:")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("xray api %s: %w: %s", verb, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// saveConfig keeps config.json on disk equal to what the core is running.
func (p *Process) saveConfig() {
	data, err := json.MarshalIndent(p.config, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(config.GetBinFolderPath(), 0o770); err != nil {
		return
	}
	if err := os.WriteFile(GetConfigPath(), data, 0o600); err != nil {
		logger.Warning("could not save the applied xray configuration:", err)
	}
}
