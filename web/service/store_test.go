package service

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"sync"
	"testing"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/xray"
)

func receiptPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 20, 20))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestStoreFromOrderToRenewal(t *testing.T) {
	s := newInboundDB(t)
	t.Setenv("SHAHAB_DB_FOLDER", t.TempDir())
	for port, kind := range map[int]model.Protocol{42001: model.VLESS, 42002: model.VMESS} {
		database.GetDB().Model(seedInbound(t, port, kind)).Update("enable", true)
	}
	changed := 0
	AccountsChanged = func(ids []int) { changed = len(ids) }
	t.Cleanup(func() { AccountsChanged = nil })

	plans, shop := &ShopPlanService{}, &StoreService{}
	plan, err := plans.Save(&model.ShopPlan{Name: "30", TotalGb: 30 << 30, Days: 30, PriceToman: 150000, LimitIp: 2, Enable: true})
	if err != nil {
		t.Fatal(err)
	}
	hidden, err := plans.Save(&model.ShopPlan{Name: "bot only", Days: 30, PriceToman: -1, Enable: true})
	if err != nil {
		t.Fatal(err)
	}
	off, _ := plans.Save(&model.ShopPlan{Name: "off", Days: 30, PriceToman: 1, Enable: false})
	if got, _ := plans.Get(off.Id); got.Enable {
		t.Error("a plan made switched off was stored switched on")
	}

	ask := StoreRequest{Plan: plan.Id, Name: "Ali", Contact: "0912"}
	if _, err := shop.Place(ask, nil, ""); err == nil {
		t.Error("a closed shop took an order")
	}
	cfg := defaultStore()
	cfg.Login = "none"
	if err := shop.Save(cfg, true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{hidden.Id, off.Id, 999} {
		if _, err := shop.Place(StoreRequest{Plan: id, Contact: "x"}, nil, ""); err == nil {
			t.Errorf("plan %d is not for sale here but was ordered", id)
		}
	}
	if _, err := shop.Place(StoreRequest{Plan: plan.Id}, nil, ""); err == nil {
		t.Error("an order nobody can be reached about was taken")
	}
	o, err := shop.Place(ask, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	// The price goes up after the order: what was ordered stays as it was.
	plan.PriceToman, plan.TotalGb = 999, 1<<30
	if _, err := plans.Save(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := shop.Paid(o.Code, "", nil); err == nil {
		t.Error("paid with no proof at all")
	}
	if _, err := shop.Paid(o.Code, "", []byte("<svg onload=alert(1)>")); err == nil {
		t.Error("a receipt that is no picture was kept")
	}
	if o, err = shop.Paid(o.Code, "123", receiptPNG(t)); err != nil || o.Status != model.OrderPending {
		t.Fatalf("receipt: %v %v", o, err)
	}
	if path, err := shop.ReceiptFile(o.Id); err != nil {
		t.Error(err)
	} else if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
	if v := shop.Show(o, "x"); v.Sub != "" || v.Email != "" {
		t.Error("an order that is not approved shows an account")
	}

	// Rejected, sent again, then approved from two places at once.
	if err := shop.Reject(o.Id, "blurred"); err != nil {
		t.Fatal(err)
	}
	if o, err = shop.Paid(o.Code, "", receiptPNG(t)); err != nil || o.Status != model.OrderPending || o.Reason != "" {
		t.Fatalf("second receipt: %+v %v", o, err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := shop.Approve(o.Id); err != nil {
				t.Logf("approve: %v", err)
			}
		}()
	}
	wg.Wait()
	o, _ = shop.Order(o.Code)
	if o.Status != model.OrderDone || o.Email != fmt.Sprint("shop", o.Id) {
		t.Fatalf("after approval: %+v", o)
	}
	acc, _ := (&AccountService{}).GetAccountByEmail(o.Email)
	if acc == nil || acc.TotalGB != 30<<30 || acc.ExpiryTime != -30*dayMs || acc.LimitIP != 2 || !acc.Enable || acc.SubID != o.SubId {
		t.Fatalf("account: %+v", acc)
	}
	if ids, _ := (&AccountService{}).InboundIdsForEmail(o.Email); len(ids) != 2 || changed != 2 {
		t.Errorf("on inbounds %v, %d of them told", ids, changed)
	}
	if _, client, err := s.GetClientByEmail(o.Email); err != nil || client.SubID != o.SubId {
		t.Errorf("the bot cannot find the account: %v", err)
	}
	if err := shop.Reject(o.Id, ""); err == nil {
		t.Error("a delivered order was turned down")
	}
	if _, err := shop.Paid(o.Code, "9", nil); err == nil {
		t.Error("a delivered order took another receipt")
	}

	// The customer runs out and renews: the same account goes on.
	database.GetDB().Model(&xray.ClientTraffic{}).Where("email = ?", o.Email).Updates(map[string]any{"down": 31 << 30, "enable": false})
	r, err := shop.Place(StoreRequest{Plan: plan.Id, Renew: o.Code}, nil, "")
	if err != nil || r.Contact != "0912" {
		t.Fatalf("renewal: %+v %v", r, err)
	}
	if r, err = shop.Approve(r.Id); err != nil {
		t.Fatal(err)
	}
	now := readAccount(o.Email)
	if r.Email != o.Email || r.SubId != o.SubId || now.Total-now.Used != 1<<30 || !now.Enable {
		t.Errorf("after renewal: %+v %+v", r, now)
	}
	if got := shop.Totals(); got.Sold != 2 || got.Month != 150999 || got.Pending != 0 {
		t.Errorf("totals: %+v", got)
	}
}

func TestStoreLimits(t *testing.T) {
	newInboundDB(t)
	shop := &StoreService{}
	cfg := defaultStore()
	cfg.Login = "none"
	_ = shop.Save(cfg, true)
	plan, err := (&ShopPlanService{}).Save(&model.ShopPlan{Name: "p", Days: 1, PriceToman: 5, Enable: true})
	if err != nil {
		t.Fatal(err)
	}
	storeRate.since = storeRate.since.Add(-1e12)
	taken := 0
	for i := 0; i < 30; i++ {
		if _, err := shop.Place(StoreRequest{Plan: plan.Id, Contact: "x"}, nil, "198.51.100.7"); err == nil {
			taken++
		}
	}
	if taken != 10 {
		t.Errorf("one address placed %d orders", taken)
	}
	for _, change := range []func(*StoreConfig){
		func(c *StoreConfig) { c.Accent = "red;}" }, func(c *StoreConfig) { c.Telegram = "javascript:alert(1)" },
		func(c *StoreConfig) { c.Logo = "data:image/svg+xml;base64,PHN2Zz4=" }, func(c *StoreConfig) { c.Prefix = "a b" },
	} {
		bad := *defaultStore()
		change(&bad)
		if shop.Save(&bad, true) == nil {
			t.Errorf("saved %+v", bad)
		}
	}
}
