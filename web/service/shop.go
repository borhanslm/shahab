package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
)

// ---------------------------------------------------------------------------
// Telegram shop delivery (3.4.0, Zefira Telegram shop parity).
// ShopSettle is the single "paid => account exists" path: the Stars handler in
// the bot and the TetraPay callback both end here. Every payment is one row in
// shop_orders keyed by the provider's own payment id, and the row is claimed
// before anything is delivered, so a payment reported twice delivers once.
// ---------------------------------------------------------------------------

const (
	shopPending    = "pending"
	shopDelivering = "delivering"
	shopPaid       = "paid"
	shopFailed     = "failed"
)

// ErrShopInProgress answers a payment notice that arrived while the same payment
// is being delivered.
var ErrShopInProgress = errors.New("this payment is already being delivered")

// shopGrant works out what the account holds after buying a plan, from what it
// holds now. Nothing already paid for is lost: days are added to the days left,
// and the traffic is added to the traffic left. Usage counters are never reset,
// so the quota is expressed on top of what was used.
func shopGrant(plan *model.ShopPlan, now time.Time, total, used, expiry int64) (newTotal, newExpiry int64) {
	nowMs := now.UnixMilli()
	active := expiry == 0 || expiry > nowMs
	from := now
	if expiry > nowMs {
		from = time.UnixMilli(expiry)
	}
	newExpiry = from.AddDate(0, 0, plan.Days).UnixMilli()

	if plan.TotalGb <= 0 {
		return 0, newExpiry
	}
	base := used
	if active && total > used {
		base = total
	}
	return base + plan.TotalGb, newExpiry
}

// ShopDeliver creates the account a paid plan promises, or renews the one the
// buyer already has on it, and returns the account's email.
func ShopDeliver(planId int, tgUserId int64) (string, error) {
	plan, err := (&ShopPlanService{}).Get(planId)
	if err != nil {
		return "", err
	}
	if !plan.Enable {
		return "", errors.New("plan is disabled")
	}
	inbounds := &InboundService{}
	email := fmt.Sprintf("tg%d_p%d@shop", tgUserId, plan.Id)

	// A new account starts from nothing. Its subscription id is minted here
	// because the node api path it goes through leaves it empty, and the link the
	// buyer is sent is built from it.
	total, expiry := shopGrant(plan, time.Now(), 0, 0, time.Now().UnixMilli())
	subId := presetRandomID(16)
	if traffic, client, lookupErr := inbounds.GetClientByEmail(email); lookupErr == nil && client != nil {
		var used int64
		if traffic != nil {
			used = traffic.Up + traffic.Down
		}
		total, expiry = shopGrant(plan, time.Now(), client.TotalGB, used, client.ExpiryTime)
		if client.SubID != "" {
			subId = client.SubID // the link the customer already holds keeps working
		}
	}
	enable := true
	if _, err = inbounds.NodeAddClient(NodeClientCreate{
		InboundId:  plan.InboundId,
		Email:      email,
		TotalGb:    total,
		ExpiryTime: expiry,
		Enable:     &enable,
		Plan:       NodeClientPlan{SubId: subId, TgId: tgUserId},
	}); err != nil {
		return "", err
	}
	return email, nil
}

// shopClaim moves one order into delivery. Only one caller can win it, which is
// what makes a repeated or simultaneous payment notice harmless.
func shopClaim(orderId int) (bool, error) {
	res := database.GetDB().Model(&model.ShopOrder{}).
		Where("id = ? AND status IN ?", orderId, []string{shopPending, shopFailed}).
		Update("status", shopDelivering)
	return res.RowsAffected == 1, res.Error
}

// ShopSettle delivers one paid order. fresh is false when it had been delivered
// before, so the caller does not tell the buyer a second time.
func ShopSettle(order *model.ShopOrder) (email string, fresh bool, err error) {
	db := database.GetDB()
	won, err := shopClaim(order.Id)
	if err != nil {
		return "", false, err
	}
	if !won {
		var current model.ShopOrder
		if err := db.First(&current, order.Id).Error; err != nil {
			return "", false, err
		}
		if current.Status == shopPaid {
			return current.Email, false, nil
		}
		return "", false, ErrShopInProgress
	}
	email, err = ShopDeliver(order.PlanId, order.TgUserId)
	if err != nil {
		db.Model(&model.ShopOrder{}).Where("id = ?", order.Id).Update("status", shopFailed)
		return "", false, err
	}
	err = db.Model(&model.ShopOrder{}).Where("id = ?", order.Id).Updates(map[string]any{
		"status": shopPaid, "email": email, "paid_at": time.Now().UnixMilli(),
	}).Error
	return email, true, err
}

// ShopStarsPaid records and delivers one Telegram Stars payment, keyed by
// Telegram's charge id.
func ShopStarsPaid(planId int, tgUserId int64, chargeId string) (string, bool, error) {
	if chargeId == "" {
		return "", false, errors.New("the payment carries no charge id")
	}
	order := model.ShopOrder{}
	err := database.GetDB().Where(model.ShopOrder{InvoiceId: "stars:" + chargeId}).
		Attrs(model.ShopOrder{PlanId: planId, TgUserId: tgUserId, Status: shopPending, CreatedAt: time.Now().UnixMilli()}).
		FirstOrCreate(&order).Error
	if err != nil {
		return "", false, err
	}
	return ShopSettle(&order)
}

// TetraPayCreateInvoice opens a checkout at the configured gateway and
// records the pending order. Gateway contract: POST {base}/invoices
// with the API key as Bearer, JSON {amount, description, orderId},
// answering {"id": "...", "url": "..."}.
func TetraPayCreateInvoice(plan *model.ShopPlan, tgUserId int64) (string, error) {
	s := &SettingService{}
	base, _ := s.getString("tetraPayBaseUrl")
	key, _ := s.getString("tetraPayApiKey")
	if base == "" || key == "" {
		return "", errors.New("TetraPay gateway is not configured (Settings)")
	}
	orderRef := fmt.Sprintf("uqui-%d-%d-%d", plan.Id, tgUserId, time.Now().Unix())
	payload, _ := json.Marshal(map[string]any{
		"amount": plan.PriceTetra, "description": plan.Name, "orderId": orderRef,
		"metadata": map[string]any{"planId": plan.Id, "tgUserId": tgUserId},
	})
	req, err := http.NewRequest("POST", strings.TrimSuffix(base, "/")+"/invoices", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("TetraPay returned status %d", resp.StatusCode)
	}
	var out struct {
		Id  string `json:"id"`
		Url string `json:"url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Id == "" || out.Url == "" {
		return "", errors.New("TetraPay returned an unreadable invoice")
	}
	row := &model.ShopOrder{
		PlanId: plan.Id, TgUserId: tgUserId, InvoiceId: out.Id,
		Status: shopPending, CreatedAt: time.Now().UnixMilli(),
	}
	if err := database.GetDB().Create(row).Error; err != nil {
		return "", err
	}
	return out.Url, nil
}

// TetraPayMarkPaid settles one invoice and tells the buyer in Telegram.
func TetraPayMarkPaid(invoiceId string) (string, error) {
	var order model.ShopOrder
	if invoiceId == "" || strings.HasPrefix(invoiceId, "stars:") ||
		database.GetDB().Where("invoice_id = ?", invoiceId).First(&order).Error != nil {
		return "", errors.New("order not found")
	}
	email, fresh, err := ShopSettle(&order)
	if err != nil {
		return "", err
	}
	if fresh {
		// Off the gateway's request: a slow Telegram must not make it time out and
		// report the payment again.
		go (&Tgbot{}).notifyShopDelivered(order.TgUserId, email)
	}
	return email, nil
}
