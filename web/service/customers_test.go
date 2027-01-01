package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
)

func TestNormalPhone(t *testing.T) {
	for in, want := range map[string]string{"09123456789": "09123456789", "۰۹۱۲۳۴۵۶۷۸۹": "09123456789", "+98 912 345 6789": "09123456789",
		"00989123456789": "09123456789", "9123456789": "09123456789", "989123456789": "09123456789", "0912345678": "", "02112345678": "", "0912345678a": "", "": ""} {
		if got := NormalPhone(in); got != want {
			t.Errorf("NormalPhone(%q) = %q", in, got)
		}
	}
}

// fakeSms answers in place of the provider and keeps what it was asked.
func fakeSms(t *testing.T, answer func(url string, body map[string]any) (string, error)) {
	t.Helper()
	old := smsPost
	smsPost = func(_ context.Context, url string, raw []byte) ([]byte, error) {
		body := map[string]any{}
		_ = json.Unmarshal(raw, &body)
		out, err := answer(url, body)
		return []byte(out), err
	}
	t.Cleanup(func() { smsPost = old })
	codes.Lock()
	codes.open, codes.by, codes.all = map[string]*sentCode{}, map[string]int{}, 0
	codes.Unlock()
}

func TestCustomerSignsUpAndBuys(t *testing.T) {
	newInboundDB(t)
	t.Setenv("SHAHAB_DB_FOLDER", t.TempDir())
	database.GetDB().Model(seedInbound(t, 44001, model.VLESS)).Update("enable", true)
	shop, sms := &StoreService{}, &SmsService{}
	if err := shop.Save(defaultStore(), true); err != nil {
		t.Fatal(err)
	}
	plan, err := (&ShopPlanService{}).Save(&model.ShopPlan{Name: "30", TotalGb: 30 << 30, Days: 30, PriceToman: 1000, Enable: true})
	if err != nil {
		t.Fatal(err)
	}
	var last string
	var asked map[string]any
	fakeSms(t, func(url string, body map[string]any) (string, error) {
		asked = body
		if strings.Contains(url, "/otp/") {
			return `{"code":"482913","status":"ok"}`, nil
		}
		if a, ok := body["args"].([]any); ok && len(a) == 1 {
			last, _ = a[0].(string)
		}
		return `{"recId":3741437414,"status":"ok"}`, nil
	})
	ctx := context.Background()
	if _, err := shop.Place(StoreRequest{Plan: plan.Id}, nil, ""); !errors.Is(err, ErrSignIn) {
		t.Errorf("somebody not signed in ordered: %v", err)
	}
	if err := shop.SendLogin(ctx, "09120000001", ""); err == nil {
		t.Error("a code was promised with no way to send it")
	}
	if err := sms.Save(SmsSettings{StoreSms: model.StoreSms{Mode: "shared", BodyId: 77}}); err == nil {
		t.Error("saved without a key")
	}
	if err := sms.Save(SmsSettings{StoreSms: model.StoreSms{Mode: "shared", BodyId: 77}, ApiKey: "https://console.melipayamak.com/api/send/shared/secret-key"}); err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(sms.Settings()); strings.Contains(string(raw), "secret-key") {
		t.Error("the form is given the key")
	}
	if err := shop.SendLogin(ctx, "۰۹۱۲۰۰۰۰۰۰۱", "198.51.100.1"); err != nil {
		t.Fatal(err)
	}
	if asked["to"] != "09120000001" || asked["bodyId"] != float64(77) || len(last) != 5 {
		t.Errorf("asked for %v", asked)
	}
	if err := shop.SendLogin(ctx, "09120000001", ""); err == nil {
		t.Error("a second message went out at once")
	}
	if _, _, err := shop.Verify("09120000001", "00000", ""); err == nil {
		t.Error("a wrong code was taken")
	}
	secret, who, err := shop.Verify("+989120000001", " "+last+" ", "Ali")
	if err != nil || who.Name != "Ali" {
		t.Fatalf("%+v %v", who, err)
	}
	if _, _, err := shop.Verify("09120000001", last, ""); err == nil {
		t.Error("a code worked twice")
	}
	if got := shop.Who(secret); got == nil || got.Id != who.Id {
		t.Fatal("the browser is not recognised")
	}
	var ses model.StoreSession
	database.GetDB().First(&ses)
	if ses.Hash == secret || shop.Who(ses.Hash) != nil {
		t.Error("what is stored is enough to sign in")
	}

	o, err := shop.Place(StoreRequest{Plan: plan.Id, Contact: "somebody else"}, who, "")
	if err != nil || o.Contact != "09120000001" || o.CustomerId != who.Id {
		t.Fatalf("%+v %v", o, err)
	}
	if o, err = shop.Approve(o.Id); err != nil {
		t.Fatal(err)
	}
	page := shop.Page(who)
	if len(page.Configs) != 1 || len(page.Orders) != 1 || page.Configs[0].Id != o.SubId {
		t.Fatalf("page: %+v", page)
	}
	if v, err := shop.Config(who, o.SubId, "x"); err != nil || v.Email != o.Email {
		t.Errorf("config: %+v %v", v, err)
	}
	r, err := shop.Place(StoreRequest{Plan: plan.Id, Renew: page.Configs[0].Id}, who, "")
	if err != nil || !r.Renew || r.Email != o.Email {
		t.Errorf("renewal: %+v %v", r, err)
	}

	// Somebody else sees none of it, unless they hold the link.
	other := &model.StoreCustomer{Phone: "09120000002"}
	database.GetDB().Create(other)
	if _, err := shop.Config(other, o.SubId, "x"); err == nil {
		t.Error("another customer opened the config")
	}
	if err := shop.Add(other, "https://x.example:2096/sub/nothing"); err == nil {
		t.Error("added a config that is not there")
	}
	if err := shop.Add(other, "https://x.example:2096/sub/"+o.SubId); err != nil {
		t.Error(err)
	}
	if p := shop.Page(other); len(p.Configs) != 1 || len(p.Orders) != 0 {
		t.Errorf("page of the other: %+v", p)
	}

	rows, total, err := shop.Customers("0001", 1, 50)
	if err != nil || total != 1 || rows[0].Orders != 1 || rows[0].Paid != 1000 {
		t.Errorf("list: %+v %d %v", rows, total, err)
	}
	if err := shop.Block(who.Id, true); err != nil || shop.Who(secret) != nil {
		t.Error("a blocked customer is still signed in")
	}
}

func TestLoginLimitsAndProviderErrors(t *testing.T) {
	newInboundDB(t)
	shop, sms := &StoreService{}, &SmsService{}
	_ = shop.Save(defaultStore(), true)
	sent := 0
	reply := `{"Value":"5351343453453453","RetStatus":1,"StrRetStatus":"Ok"}`
	fakeSms(t, func(string, map[string]any) (string, error) { sent++; return reply, nil })
	if err := sms.Save(SmsSettings{StoreSms: model.StoreSms{Mode: "base", BodyId: 5, Username: "u"}, Password: "p"}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		_ = shop.SendLogin(ctx, "0912000"+strings.Repeat("0", 2)+string(rune('a'-'a'+'0'+i/10))+string(rune('0'+i%10)), "198.51.100.9")
	}
	if sent != 15 {
		t.Errorf("one address had %d messages sent", sent)
	}
	now := time.Now()
	codes.Lock()
	codes.by, codes.open = map[string]int{}, map[string]*sentCode{}
	codes.Unlock()
	for i := 0; i < 8; i++ {
		_ = reserveCode("09121111111", "", now.Add(time.Duration(i)*2*time.Minute))
	}
	codes.Lock()
	if n := codes.by["09121111111"]; n != 5 {
		t.Errorf("one number was sent %d messages in an hour", n)
	}
	codes.Unlock()
	// Five wrong guesses and the code is gone.
	codes.Lock()
	codes.open["09122222222"] = &sentCode{sum: codeSum("09122222222", "12345"), until: now.Add(time.Minute)}
	codes.Unlock()
	for i := 0; i < 5; i++ {
		_, _, _ = shop.Verify("09122222222", "99999", "")
	}
	if _, _, err := shop.Verify("09122222222", "12345", ""); err == nil {
		t.Error("a code can be guessed without end")
	}
	for answer, want := range map[string]string{
		`{"Value":"","RetStatus":0,"StrRetStatus":"UserNameAndPasswordFailed"}`: "رمز", `{"Value":"-4","RetStatus":1}`: "پترن", `{"Value":"2","RetStatus":1}`: "اعتبار", `<html>`: "نامفهوم",
	} {
		reply = answer
		if _, err := sms.SendCode(ctx, "09120000001", "1"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", answer, err)
		}
	}
	reply = `{"Value":"2","RetStatus":1}`
	codes.Lock()
	codes.by, codes.open = map[string]int{}, map[string]*sentCode{}
	codes.Unlock()
	if err := shop.SendLogin(ctx, "09123333333", ""); err == nil || strings.Contains(err.Error(), "اعتبار") {
		t.Errorf("a customer is told about the seller's account: %v", err)
	}
	if !strings.Contains(SmsTrouble(), "اعتبار") {
		t.Errorf("the seller is not told: %q", SmsTrouble())
	}
}
