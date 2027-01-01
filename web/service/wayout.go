package service

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/links"
	"github.com/mhsanaei/3x-ui/v2/logger"
	"github.com/mhsanaei/3x-ui/v2/shahab"
	"github.com/mhsanaei/3x-ui/v2/util/secure"
	"github.com/mhsanaei/3x-ui/v2/xray"
)

// With the panel on the Iran server, what users open leaves from a foreign one. Each
// such tunnel is an outbound of the core, and a last rule says which one is in use. Only
// that rule changes when another tunnel takes over, which the running core takes live.

type wayOut struct {
	link model.Link
	tag  string
	addr string // where the core reaches it
	up   bool
}

// WayOutTag is the outbound of a tunnel, for rules that want a certain one.
func WayOutTag(id int) string { return "tunnel-" + strconv.Itoa(id) }

// waysOut lists the tunnels users of this panel leave through, in order.
func waysOut() []wayOut {
	db := database.GetDB()
	if db == nil {
		return nil
	}
	var here model.LinkServer
	if db.Where("local = ? AND role = ?", true, "iran").Limit(1).Find(&here).RowsAffected == 0 {
		return nil
	}
	var rows []model.Link
	if db.Where("enable = ? AND all_inbounds = ? AND entry_id = ?", true, true, here.Id).Order("id").Find(&rows).Error != nil {
		return nil
	}
	// The server's own address, not loopback: the kernel's forwarding cannot take
	// packets from there.
	host := "127.0.0.1"
	var facts links.Facts
	if json.Unmarshal([]byte(here.Facts), &facts) == nil && net.ParseIP(facts.Address) != nil {
		host = facts.Address
	}
	out := make([]wayOut, 0, len(rows))
	linkRun.Lock()
	defer linkRun.Unlock()
	for _, l := range rows {
		st := linkRun.states[l.Id]
		out = append(out, wayOut{l, WayOutTag(l.Id), net.JoinHostPort(host, strconv.Itoa(links.EgressPort(l.Base))), st != nil && st.Up})
	}
	return out
}

// currentWay is the first that works, or the first at all: with none working, users
// wait for it instead of leaving from Iran.
func currentWay(ways []wayOut) *wayOut {
	for i := range ways {
		if ways[i].up {
			return &ways[i]
		}
	}
	if len(ways) > 0 {
		return &ways[0]
	}
	return nil
}

var lastWay struct {
	sync.Mutex
	tag string
}

// wayOutChanged has the core follow when another tunnel is the one in use.
func wayOutChanged() {
	tag := ""
	if w := currentWay(waysOut()); w != nil {
		tag = w.tag
	}
	lastWay.Lock()
	changed := lastWay.tag != tag
	lastWay.tag = tag
	lastWay.Unlock()
	if changed {
		(&XrayService{}).SetToNeedRestart()
	}
}

// applyWaysOut puts them into the core's configuration.
func applyWaysOut(c *xray.Config) {
	ways := waysOut()
	now := currentWay(ways)
	if now == nil {
		return
	}
	var outbounds []json.RawMessage
	if err := json.Unmarshal(c.OutboundConfigs, &outbounds); err != nil {
		logger.Warning("the outbounds cannot be read, so the tunnel is not used: ", err)
		return
	}
	direct := ""
	for _, raw := range outbounds {
		var o struct{ Tag, Protocol string }
		if json.Unmarshal(raw, &o) == nil && o.Protocol == "freedom" && direct == "" {
			direct = o.Tag
		}
	}
	for _, w := range ways {
		host, port, _ := net.SplitHostPort(w.addr)
		raw, _ := json.Marshal(map[string]any{"tag": w.tag, "protocol": "shadowsocks", "settings": map[string]any{"servers": []any{map[string]any{
			"address": host, "port": json.Number(port), "method": shahab.EgressMethod, "password": links.EgressPassword(secure.Decrypt(w.link.Token))}}}})
		outbounds = append(outbounds, raw)
	}
	routing := map[string]any{}
	if len(c.RouterConfig) > 0 {
		if err := json.Unmarshal(c.RouterConfig, &routing); err != nil {
			logger.Warning("the routing rules cannot be read, so the tunnel is not used: ", err)
			return
		}
	}
	rules, _ := routing["rules"].([]any)
	if now.link.IranDirect && direct != "" {
		// The operator's own rules come first and win.
		rules = append(rules,
			map[string]any{"type": "field", "ruleTag": "iran-sites", "domain": []string{"geosite:category-ir", "domain:ir"}, "outboundTag": direct},
			map[string]any{"type": "field", "ruleTag": "iran-addresses", "ip": []string{"geoip:ir"}, "outboundTag": direct})
	}
	routing["rules"] = append(rules, map[string]any{"type": "field", "ruleTag": "way-out", "network": "tcp,udp", "outboundTag": now.tag})
	newRouting, err1 := json.Marshal(routing)
	newOutbounds, err2 := json.Marshal(outbounds)
	if err := errors.Join(err1, err2); err != nil {
		logger.Warning("the tunnel could not be put into the core's configuration: ", err)
		return
	}
	c.RouterConfig, c.OutboundConfigs = newRouting, newOutbounds
}

// DialAbroad connects through the tunnel in use, for what the panel itself needs from
// outside (Telegram). Without a tunnel it connects as anybody would.
func DialAbroad(ctx context.Context, target string) (net.Conn, error) {
	if w := currentWay(waysOut()); w != nil {
		if host, _, err := net.SplitHostPort(target); err == nil && !strings.HasSuffix(host, ".ir") {
			return shahab.DialEgress(ctx, w.addr, links.EgressPassword(secure.Decrypt(w.link.Token)), target)
		}
	}
	return (&net.Dialer{}).DialContext(ctx, "tcp", target)
}
