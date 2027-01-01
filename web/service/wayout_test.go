package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/util/secure"
	"github.com/mhsanaei/3x-ui/v2/xray"
)

func TestPanelInIranLeavesThroughTheTunnel(t *testing.T) {
	newInboundDB(t)
	db := database.GetDB()
	iran := &model.LinkServer{Name: "ir", Role: "iran", Local: true, Public: "sub.example.ir", Facts: `{"address":"192.0.2.10"}`}
	far := &model.LinkServer{Name: "de", Role: "foreign", Host: "203.0.113.9"}
	for _, s := range []*model.LinkServer{iran, far} {
		if err := db.Create(s).Error; err != nil {
			t.Fatal(err)
		}
	}
	seedInbound(t, 43001, model.VLESS)
	links := &LinkService{}
	var ids []int
	for i, base := range []int{55500, 55520} {
		l, err := links.SaveLink(&model.Link{EntryId: iran.Id, ExitId: far.Id, Auto: true, Encrypted: true, AllInbounds: true, IranDirect: true, Base: base})
		if err != nil {
			t.Fatalf("link %d: %v", i, err)
		}
		db.Model(l).Update("enable", true)
		ids = append(ids, l.Id)
	}
	config := func() *xray.Config {
		c := &xray.Config{OutboundConfigs: []byte(`[{"tag":"direct","protocol":"freedom"},{"tag":"blocked","protocol":"blackhole"}]`),
			RouterConfig: []byte(`{"domainStrategy":"AsIs","rules":[{"type":"field","outboundTag":"blocked","protocol":["bittorrent"]}]}`)}
		applyWaysOut(c)
		return c
	}
	set := func(id int, up bool) {
		linkRun.Lock()
		linkRun.states[id] = &LinkState{Up: up}
		linkRun.Unlock()
	}
	t.Cleanup(func() {
		linkRun.Lock()
		delete(linkRun.states, ids[0])
		delete(linkRun.states, ids[1])
		linkRun.Unlock()
		forgetLinkHosts()
	})
	rulesOf := func(c *xray.Config) []map[string]any {
		var r struct{ Rules []map[string]any }
		if err := json.Unmarshal(c.RouterConfig, &r); err != nil {
			t.Fatal(err)
		}
		return r.Rules
	}
	set(ids[0], true)
	set(ids[1], true)
	first := config()
	rules := rulesOf(first)
	last := rules[len(rules)-1]
	if len(rules) != 4 || rules[0]["outboundTag"] != "blocked" || rules[1]["outboundTag"] != "direct" || last["outboundTag"] != WayOutTag(ids[0]) {
		t.Errorf("rules: %v", rules)
	}
	out := string(first.OutboundConfigs)
	if !strings.Contains(out, `"192.0.2.10"`) || !strings.Contains(out, `"port":55509`) || !strings.Contains(out, `"port":55529`) {
		t.Errorf("outbounds: %s", out)
	}
	row, _ := links.link(ids[0])
	if strings.Contains(out, secure.Decrypt(row.Token)) {
		t.Error("the tunnel's own secret is in the core's configuration")
	}

	// The first one goes down: only the rules change, which a running core takes.
	set(ids[0], false)
	second := config()
	rules = rulesOf(second)
	if rules[len(rules)-1]["outboundTag"] != WayOutTag(ids[1]) {
		t.Errorf("the second tunnel did not take over: %v", rules)
	}
	if string(second.OutboundConfigs) != out {
		t.Error("a tunnel going down changed the outbounds, which restarts the core")
	}
	set(ids[1], false)
	rules = rulesOf(config())
	if got := rules[len(rules)-1]["outboundTag"]; got != WayOutTag(ids[0]) {
		t.Errorf("with every tunnel down users leave through %v", got)
	}

	forgetLinkHosts()
	if got := LinkShareHost(43001); got != "sub.example.ir" {
		t.Errorf("configs carry the address %q", got)
	}
	db.Model(&model.Link{}).Where("1 = 1").Update("enable", false)
	if string(config().RouterConfig) == string(second.RouterConfig) || len(rulesOf(config())) != 1 {
		t.Error("a tunnel that is switched off is still used")
	}
}
