package service

import (
	"encoding/json"
	"strings"

	"github.com/mhsanaei/3x-ui/v2/xray"
)

// ---------------------------------------------------------------------------
// Site blocker (3.4.0, Zefira blocker parity): one toggle blocks the
// major adult sites for every user, plus an operator's own domain list.
// The core enforces it with a routing rule, so it holds for every client
// and every config type, and Clash configs also carry it as REJECT rules
// so those clients do not even try.
// ---------------------------------------------------------------------------

// PornBlockPreset is the built-in domain list (suffix-matched).
var PornBlockPreset = []string{
	"pornhub.com", "xvideos.com", "xnxx.com", "xhamster.com", "redtube.com",
	"youporn.com", "brazzers.com", "onlyfans.com", "chaturbate.com",
	"livejasmin.com", "stripchat.com", "bongacams.com", "myfreecams.com",
	"porn.com", "sex.com", "adultfriendfinder.com", "liveleak.com",
	"rule34.xxx", "e-hentai.org", "nhentai.net", "hentai.net",
	"spankbang.com", "eporner.com", "tube8.com", "drtuber.com",
	"pornhd.com", "hclips.com", "vporn.com", "4tube.com", "pornerbros.com",
}

// BlockedDomains returns the active block list: the preset when the
// porn blocker is on, plus the operator's custom domains (one per line
// or comma-separated), de-duplicated and tidied.
func BlockedDomains() []string {
	s := &SettingService{}
	seen := map[string]bool{}
	var out []string
	add := func(d string) {
		d = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(d), "*.")))
		if d == "" || seen[d] || !strings.Contains(d, ".") {
			return
		}
		seen[d] = true
		out = append(out, d)
	}
	if on, _ := s.getBool("pornBlockEnable"); on {
		for _, d := range PornBlockPreset {
			add(d)
		}
	}
	if custom, _ := s.getString("blockedSites"); custom != "" {
		for _, d := range strings.FieldsFunc(custom, func(r rune) bool {
			return r == '\n' || r == '\r' || r == ',' || r == ' '
		}) {
			add(d)
		}
	}
	return out
}

// ClashBlockRules renders the block list as Clash REJECT rules.
func ClashBlockRules() []string {
	domains := BlockedDomains()
	rules := make([]string, 0, len(domains))
	for _, d := range domains {
		rules = append(rules, "DOMAIN-SUFFIX,"+d+",REJECT")
	}
	return rules
}

// applySiteBlock adds the block list to the core's routing, ahead of every rule
// that could send the traffic out, but after the panel's own API rule.
func applySiteBlock(config *xray.Config, domains []string) error {
	if len(domains) == 0 || len(config.RouterConfig) == 0 {
		return nil
	}
	var outbounds []map[string]any
	if err := json.Unmarshal(config.OutboundConfigs, &outbounds); err != nil {
		return err
	}
	tag := ""
	for _, o := range outbounds {
		if p, _ := o["protocol"].(string); p == "blackhole" {
			if tag, _ = o["tag"].(string); tag != "" {
				break
			}
		}
	}
	if tag == "" {
		tag = "blocked-sites"
		outbounds = append(outbounds, map[string]any{"tag": tag, "protocol": "blackhole", "settings": map[string]any{}})
		data, err := json.Marshal(outbounds)
		if err != nil {
			return err
		}
		config.OutboundConfigs = data
	}
	var routing map[string]any
	if err := json.Unmarshal(config.RouterConfig, &routing); err != nil {
		return err
	}
	rules, _ := routing["rules"].([]any)
	list := make([]any, 0, len(domains))
	for _, d := range domains {
		list = append(list, "domain:"+d)
	}
	rule := map[string]any{"type": "field", "ruleTag": "blocked-sites", "domain": list, "outboundTag": tag}
	at := 0
	for i, r := range rules {
		if m, _ := r.(map[string]any); m != nil && m["outboundTag"] == "api" {
			at = i + 1
		}
	}
	routing["rules"] = append(rules[:at:at], append([]any{rule}, rules[at:]...)...)
	data, err := json.Marshal(routing)
	if err != nil {
		return err
	}
	config.RouterConfig = data
	return nil
}
