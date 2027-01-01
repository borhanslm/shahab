package service

import (
	"sync"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/xray"
)

func TestShopGrantNeverLosesWhatWasPaidFor(t *testing.T) {
	const gb = int64(1) << 30
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	plan := &model.ShopPlan{TotalGb: 50 * gb, Days: 30}
	in := func(days int) int64 { return now.AddDate(0, 0, days).UnixMilli() }

	for _, tc := range []struct {
		name                string
		total, used, expiry int64
		wantTotal, wantExp  int64
	}{
		{"first purchase", 0, 0, now.UnixMilli(), 50 * gb, in(30)},
		{"an account that never ends stays so", 5 * gb, gb, 0, 55 * gb, 0},
		{"bought again before the first connection", 50 * gb, 0, -30 * dayMs, 100 * gb, -60 * dayMs},
		{"early renewal keeps days and traffic left", 50 * gb, 20 * gb, in(10), 100 * gb, now.AddDate(0, 0, 10).AddDate(0, 0, 30).UnixMilli()},
		{"renewal after the quota ran out", 50 * gb, 51 * gb, in(5), 101 * gb, now.AddDate(0, 0, 5).AddDate(0, 0, 30).UnixMilli()},
		{"an expired plan's leftover is not carried", 50 * gb, 10 * gb, in(-3), 60 * gb, in(30)},
	} {
		total, expiry := shopGrant(plan.TotalGb, plan.Days, now, tc.total, tc.used, tc.expiry)
		if total != tc.wantTotal || expiry != tc.wantExp {
			t.Errorf("%s: total=%d expiry=%d, want %d and %d", tc.name, total/gb, expiry, tc.wantTotal/gb, tc.wantExp)
		}
	}
	if total, _ := shopGrant(0, 30, now, 50*gb, gb, in(1)); total != 0 {
		t.Errorf("an unlimited plan granted a quota of %d", total)
	}
}

func TestShopPaymentDeliversOnce(t *testing.T) {
	s := newInboundDB(t)
	inbound := seedInbound(t, 41001, model.VLESS)
	database.GetDB().Model(inbound).Update("enable", true)
	plan, err := (&ShopPlanService{}).Save(&model.ShopPlan{
		Name: "p", TotalGb: 10 << 30, Days: 30, PriceStars: 5, InboundId: inbound.Id, Enable: true})
	if err != nil {
		t.Fatal(err)
	}

	// Telegram and the gateway both report a payment more than once, sometimes at
	// the same moment.
	var wg sync.WaitGroup
	var mu sync.Mutex
	delivered := 0
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, fresh, err := ShopStarsPaid(plan.Id, 77, "charge-1"); err == nil && fresh {
				mu.Lock()
				delivered++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if delivered != 1 {
		t.Fatalf("one payment was delivered %d times", delivered)
	}
	email := "tg77_p1@shop"
	_, client, err := s.GetClientByEmail(email)
	if err != nil {
		t.Fatal(err)
	}
	if client.SubID == "" {
		t.Error("the buyer's account has no subscription id, so the link they are sent is empty")
	}
	if client.TotalGB != 10<<30 || !client.Enable {
		t.Errorf("total=%d enable=%v", client.TotalGB, client.Enable)
	}

	database.GetDB().Model(&xray.ClientTraffic{}).Where("email = ?", email).Updates(map[string]any{"down": 10 << 30, "enable": false})
	if _, fresh, err := ShopStarsPaid(plan.Id, 77, "charge-2"); err != nil || !fresh {
		t.Fatalf("renewal: fresh=%v err=%v", fresh, err)
	}
	traffic, renewed, err := s.GetClientByEmail(email)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.TotalGB-traffic.Up-traffic.Down != 10<<30 || !traffic.Enable {
		t.Errorf("after renewing, %d bytes are left and enable=%v", renewed.TotalGB-traffic.Up-traffic.Down, traffic.Enable)
	}
	if renewed.SubID != client.SubID || renewed.ID != client.ID {
		t.Error("the renewal changed the link the customer already has")
	}
}

func TestMcpKeepsNodeTokensIn(t *testing.T) {
	newInboundDB(t)
	if _, err := (&NodeService{}).Save(&model.Node{Name: "n", BaseUrl: "https://n.example", Token: "node-secret", ApiCaPem: "pem"}); err != nil {
		t.Fatal(err)
	}
	out, err := McpCall("list_nodes", nil)
	if err != nil {
		t.Fatal(err)
	}
	nodes := out.([]map[string]any)
	if len(nodes) != 1 || nodes[0]["name"] != "n" {
		t.Fatalf("nodes = %v", nodes)
	}
	for k, v := range nodes[0] {
		if v == "node-secret" || v == "pem" {
			t.Errorf("list_nodes answers the node's secret as %q", k)
		}
	}
	for _, tool := range McpToolList() {
		if McpToolScope(tool.Name)&model.ScopeHeartbeat != 0 {
			t.Errorf("a heartbeat-only token may call %s", tool.Name)
		}
	}
	if McpToolScope("create_template") != model.ScopeNodeWrite || McpToolScope("list_clients") != model.ScopeNodeRead {
		t.Error("tool scopes are wrong")
	}
}
