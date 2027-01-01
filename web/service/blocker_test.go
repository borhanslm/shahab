package service

import (
	"encoding/json"
	"testing"

	"github.com/mhsanaei/3x-ui/v2/xray"
)

func TestSiteBlockComesBeforeTheOperatorsRules(t *testing.T) {
	for name, outbounds := range map[string]string{
		"with a blackhole":    `[{"tag":"direct","protocol":"freedom"},{"tag":"drop","protocol":"blackhole"}]`,
		"without a blackhole": `[{"tag":"direct","protocol":"freedom"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			c := &xray.Config{}
			c.OutboundConfigs = []byte(outbounds)
			c.RouterConfig = []byte(`{"rules":[{"inboundTag":["api"],"outboundTag":"api"},{"user":["a"],"outboundTag":"direct"}]}`)
			if err := applySiteBlock(c, []string{"example.com"}); err != nil {
				t.Fatal(err)
			}
			var routing struct {
				Rules []struct {
					Domain      []string `json:"domain"`
					OutboundTag string   `json:"outboundTag"`
				} `json:"rules"`
			}
			if err := json.Unmarshal(c.RouterConfig, &routing); err != nil {
				t.Fatal(err)
			}
			if len(routing.Rules) != 3 || routing.Rules[0].OutboundTag != "api" || len(routing.Rules[1].Domain) != 1 ||
				routing.Rules[1].Domain[0] != "domain:example.com" {
				t.Fatalf("the rule is not where it has to be: %s", c.RouterConfig)
			}
			var out []map[string]any
			if err := json.Unmarshal(c.OutboundConfigs, &out); err != nil {
				t.Fatal(err)
			}
			for _, o := range out {
				if o["tag"] == routing.Rules[1].OutboundTag && o["protocol"] == "blackhole" {
					return
				}
			}
			t.Errorf("the rule points at %q, which is not a blackhole", routing.Rules[1].OutboundTag)
		})
	}
}
