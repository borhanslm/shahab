package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // receipts arrive as one of these
	_ "image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v2/config"
	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/logger"
)

// The shop website: customers order a plan and send their receipt, the seller approves,
// and the account is made and shown to them. It is served by the subscription server,
// which is the one customers reach anyway (through the tunnel, with its certificate).

// StoreText is a heading with a few words under it.
type StoreText struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// StorePay is one way to pay: a bank card, a wallet address, anything with a number.
type StorePay struct {
	Title  string `json:"title"`
	Number string `json:"number"`
	Holder string `json:"holder"`
}

// StoreConfig is everything the seller can change about the site.
type StoreConfig struct {
	Lang      string      `json:"lang"` // fa or en
	Name      string      `json:"name"`
	Title     string      `json:"title"`
	Intro     string      `json:"intro"`
	Button    string      `json:"button"`
	Accent    string      `json:"accent"`
	Tone      string      `json:"tone"` // day, night or auto
	Look      string      `json:"look"` // how plans are drawn: card or row
	Logo      string      `json:"logo"`
	Cover     string      `json:"cover"`
	Features  []StoreText `json:"features"`
	Faq       []StoreText `json:"faq"`
	Rules     string      `json:"rules"`
	Pay       []StorePay  `json:"pay"`
	PayNote   string      `json:"payNote"`
	Currency  string      `json:"currency"`
	Login     string      `json:"login"`   // phone: customers sign up by text message first; none: they do not
	Contact   string      `json:"contact"` // what is asked without signing up: phone, telegram, any or none
	Telegram  string      `json:"telegram"`
	Whatsapp  string      `json:"whatsapp"`
	Instagram string      `json:"instagram"`
	Phone     string      `json:"phone"`
	Footer    string      `json:"footer"`
	Prefix    string      `json:"prefix"` // the names of sold accounts start with it
	Sections  []string    `json:"sections"`
	Css       string      `json:"css"`
}

// StoreSections are the parts of the front page after the opening, in their usual order.
var StoreSections = []string{"plans", "how", "features", "apps", "faq", "contact"}

func defaultStore() *StoreConfig {
	return &StoreConfig{
		Lang: "fa", Name: "شهاب", Title: "اینترنت آزاد، بدون قطعی", Accent: "#ffb524", Tone: "auto", Look: "card",
		Intro:    "بسته‌ات را انتخاب کن، کارت‌به‌کارت کن و رسیدش را بفرست. کانفیگت همین‌جا آماده می‌شود.",
		Button:   "دیدن بسته‌ها",
		Currency: "تومان", Login: "phone", Contact: "any", Prefix: "shop",
		Sections: append([]string(nil), StoreSections...),
		Features: []StoreText{
			{"روی همهٔ دستگاه‌ها", "اندروید، آیفون، ویندوز و مک"},
			{"یک لینک برای همه‌چیز", "اگر سروری عوض شود، خودش در برنامه‌ات به‌روز می‌شود."},
			{"تمدید بدون دردسر", "همان کانفیگ می‌ماند؛ فقط حجم و زمانش اضافه می‌شود."},
		},
		Faq: []StoreText{
			{"بعد از پرداخت چقدر طول می‌کشد؟", "بعد از اینکه رسیدت تأیید شد، کانفیگ همان لحظه در صفحهٔ سفارشت می‌آید."},
			{"کانفیگ‌هایم را کجا ببینم؟", "در پنل کاربری‌ات. با شمارهٔ موبایل وارد شو؛ حجم و زمان باقی‌مانده هم همان‌جاست."},
			{"زمان بسته از کی شروع می‌شود؟", "از اولین باری که وصل می‌شوی."},
		},
	}
}

// StoreService runs the shop.
type StoreService struct{}

// Site is the shop as it is now, and whether customers can see it.
func (s *StoreService) Site() (*StoreConfig, bool) {
	cfg := defaultStore()
	var row model.StoreSite
	if database.GetDB().Limit(1).Find(&row, 1).Error != nil || row.Data == "" {
		// Not touched yet, so it goes by the panel's own name and colour.
		if st, err := (&SettingService{}).GetAllSetting(); err == nil {
			if st.BrandName != "" {
				cfg.Name = st.BrandName
			}
			if hexColor.MatchString(st.AccentColor) {
				cfg.Accent = st.AccentColor
			}
		}
		return cfg, row.Enable
	}
	// A list that was saved empty is meant to be empty, so the defaults go first.
	cfg.Features, cfg.Faq, cfg.Sections = nil, nil, nil
	if err := json.Unmarshal([]byte(row.Data), cfg); err != nil {
		logger.Warning("the shop's settings cannot be read: ", err)
		return defaultStore(), row.Enable
	}
	return cfg, row.Enable
}

var (
	hexColor  = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	namePart  = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,24}$`)
	storePics = regexp.MustCompile(`^data:image/(png|jpeg|webp);base64,`)
)

// Save stores the seller's version of the site.
func (s *StoreService) Save(cfg *StoreConfig, enable bool) error {
	if !hexColor.MatchString(cfg.Accent) {
		return errors.New("the colour has to look like #ffb524")
	}
	if !namePart.MatchString(cfg.Prefix) {
		return errors.New("account names may start with letters, numbers, - and _ only")
	}
	for _, pic := range []string{cfg.Logo, cfg.Cover} {
		if _, _, err := decodePic(pic); pic != "" && err != nil {
			return err
		}
	}
	for _, link := range []string{cfg.Telegram, cfg.Whatsapp, cfg.Instagram} {
		if link != "" && !strings.HasPrefix(link, "https://") {
			return fmt.Errorf("%q has to start with https://", link)
		}
	}
	if len(cfg.Features) > 12 || len(cfg.Faq) > 30 || len(cfg.Pay) > 10 || len(cfg.Css) > 20000 {
		return errors.New("that is more than the site can hold")
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return database.GetDB().Save(&model.StoreSite{Id: 1, Enable: enable, Data: string(raw)}).Error
}

func decodePic(data string) (kind string, raw []byte, err error) {
	m := storePics.FindStringSubmatch(data)
	if m == nil {
		return "", nil, errors.New("pictures have to be PNG, JPEG or WebP")
	}
	if raw, err = base64.StdEncoding.DecodeString(data[len(m[0]):]); err != nil || len(raw) > 2<<20 {
		return "", nil, errors.New("the picture is too big or broken")
	}
	return "image/" + m[1], raw, nil
}

// Picture answers for the logo and the cover.
func (s *StoreService) Picture(name string) (string, []byte, error) {
	cfg, _ := s.Site()
	switch name {
	case "logo":
		return decodePic(cfg.Logo)
	case "cover":
		return decodePic(cfg.Cover)
	}
	return "", nil, errors.New("no such picture")
}

// StorePlanView is a plan as customers see it.
type StorePlanView struct {
	Id      int    `json:"id"`
	Name    string `json:"name"`
	TotalGb int64  `json:"totalGb"`
	Days    int    `json:"days"`
	LimitIp int    `json:"limitIp"`
	Price   int64  `json:"price"`
	Badge   string `json:"badge"`
	Text    string `json:"text"`
}

// View is what the site's pages are told: the texts with the pictures as addresses
// under base, and the plans on sale.
func (s *StoreService) View(cfg *StoreConfig, base string) map[string]any {
	shown := *cfg
	for _, p := range []struct {
		name string
		data *string
	}{{"logo", &shown.Logo}, {"cover", &shown.Cover}} {
		if *p.data != "" {
			sum := sha256.Sum256([]byte(*p.data))
			*p.data = base + "shop/pic/" + p.name + "?" + hex.EncodeToString(sum[:6])
		}
	}
	plans := []StorePlanView{}
	rows, _ := (&ShopPlanService{}).ListEnabled()
	for _, p := range rows {
		if p.PriceToman >= 0 {
			plans = append(plans, StorePlanView{p.Id, p.Name, p.TotalGb, p.Days, p.LimitIp, p.PriceToman, p.Badge, p.Description})
		}
	}
	return map[string]any{"site": shown, "plans": plans}
}

// ---- orders -----------------------------------------------------------------

// ErrSignIn answers somebody who has to sign in first.
var ErrSignIn = errors.New("اول با شمارهٔ موبایلت وارد شو")

// ErrStoreBusy answers when more orders arrive than any shop gets.
var ErrStoreBusy = errors.New("سفارش‌ها زیاد است؛ چند دقیقهٔ دیگر دوباره امتحان کن")

var storeRate struct {
	sync.Mutex
	since time.Time
	all   int
	byIP  map[string]int
}

// allow keeps somebody from filling the shop with orders. ip is "" when it says
// nothing about the customer (they all come in through the tunnel).
func (s *StoreService) allow(ip string) bool {
	storeRate.Lock()
	defer storeRate.Unlock()
	if time.Since(storeRate.since) > 10*time.Minute {
		storeRate.since, storeRate.all, storeRate.byIP = time.Now(), 0, map[string]int{}
	}
	if storeRate.all >= 100 || ip != "" && storeRate.byIP[ip] >= 10 {
		return false
	}
	storeRate.all++
	if ip != "" {
		storeRate.byIP[ip]++
	}
	return true
}

func cleanLine(text string, max int) string {
	text = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return ' '
		}
		return r
	}, text))
	if r := []rune(text); len(r) > max {
		text = string(r[:max])
	}
	return text
}

// StoreRequest is what a customer fills in.
type StoreRequest struct {
	Plan    int    `json:"plan"`
	Name    string `json:"name"`
	Contact string `json:"contact"`
	Note    string `json:"note"`
	Renew   string `json:"renew"` // what is renewed: the code of a delivered order, or a subscription id
}

// Place records an order and returns it with its code. who is the signed-in customer, or
// nil.
func (s *StoreService) Place(req StoreRequest, who *model.StoreCustomer, ip string) (*model.StoreOrder, error) {
	cfg, on := s.Site()
	if !on {
		return nil, errors.New("فروشگاه بسته است")
	}
	plan, err := (&ShopPlanService{}).Get(req.Plan)
	if err != nil || !plan.Enable || plan.PriceToman < 0 {
		return nil, errors.New("این بسته دیگر فروخته نمی‌شود")
	}
	o := &model.StoreOrder{
		Code: strings.ToUpper(presetRandomFrom("23456789abcdefghjkmnpqrstuvwxyz", 12)), SubId: presetRandomID(16),
		PlanId: plan.Id, PlanName: plan.Name, TotalGb: plan.TotalGb, Days: plan.Days, LimitIp: plan.LimitIp, Price: plan.PriceToman,
		Name: cleanLine(req.Name, 60), Contact: cleanLine(req.Contact, 80), Note: cleanLine(req.Note, 500), Status: model.OrderNew,
	}
	if who != nil {
		o.CustomerId, o.Contact = who.Id, who.Phone
		if o.Name == "" {
			o.Name = who.Name
		}
	} else if cfg.Login == "phone" {
		return nil, ErrSignIn
	}
	ids := make([]string, 0)
	for _, id := range planInbounds(plan) {
		ids = append(ids, fmt.Sprint(id))
	}
	o.InboundIds = strings.Join(ids, ",")
	if req.Renew != "" {
		if was, err := s.Order(req.Renew); err == nil && was.Status == model.OrderDone && was.Email != "" {
			o.Email, o.SubId = was.Email, was.SubId
			if o.Name == "" {
				o.Name = was.Name
			}
			if o.Contact == "" {
				o.Contact = was.Contact
			}
		} else if acc := accountBySub(req.Renew); acc != nil { // a customer the shop did not make
			o.Email, o.SubId = acc.Email, acc.SubID
			if o.Contact == "" {
				o.Contact = acc.Email
			}
		} else {
			return nil, errors.New("کانفیگ قبلی پیدا نشد")
		}
		o.Renew = true
	}
	if o.Contact == "" && cfg.Contact != "none" {
		return nil, errors.New("راه تماس را بنویس")
	}
	if !s.allow(ip) {
		return nil, ErrStoreBusy
	}
	db := database.GetDB()
	// Orders nobody paid for do not stay.
	db.Where("status = ? AND created_at < ?", model.OrderNew, time.Now().AddDate(0, 0, -3).UnixMilli()).Delete(&model.StoreOrder{})
	if o.Price == 0 { // free, so there is nothing to wait for but the seller
		o.Status, o.PaidAt = model.OrderPending, time.Now().UnixMilli()
	}
	if err := db.Create(o).Error; err != nil {
		return nil, err
	}
	if o.Status == model.OrderPending {
		go s.tellSeller(*o)
	}
	return o, nil
}

// Order finds an order by the customer's code.
func (s *StoreService) Order(code string) (*model.StoreOrder, error) {
	code = strings.ToUpper(strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, code))
	var o model.StoreOrder
	if len(code) != 12 || database.GetDB().Where("code = ?", code).First(&o).Error != nil {
		return nil, errors.New("سفارشی با این کد نیست")
	}
	return &o, nil
}

// MaxReceipt is the biggest receipt picture that is taken.
const MaxReceipt = 5 << 20

func receiptsDir() string { return filepath.Join(config.GetDBFolderPath(), "receipts") }

// Paid is the customer saying they have paid, with a picture of the receipt, its number,
// or both.
func (s *StoreService) Paid(code, ref string, picture []byte) (*model.StoreOrder, error) {
	o, err := s.Order(code)
	if err != nil {
		return nil, err
	}
	if o.Status != model.OrderNew && o.Status != model.OrderPending && o.Status != model.OrderRejected {
		return nil, errors.New("این سفارش قبلاً تأیید شده")
	}
	ref = cleanLine(ref, 100)
	if len(picture) == 0 && ref == "" {
		return nil, errors.New("عکس رسید یا شمارهٔ پیگیری لازم است")
	}
	change := map[string]any{"status": model.OrderPending, "pay_ref": ref, "paid_at": time.Now().UnixMilli(), "uploads": o.Uploads + 1, "reason": ""}
	if o.Uploads >= 8 {
		return nil, errors.New("رسید چند بار فرستاده شده؛ به پشتیبانی پیام بده")
	}
	if len(picture) > 0 {
		shape, kind, err := image.DecodeConfig(bytes.NewReader(picture))
		if err != nil || len(picture) > MaxReceipt || shape.Width*shape.Height > 60_000_000 {
			return nil, errors.New("عکس رسید باز نمی‌شود؛ یک عکس دیگر بفرست")
		}
		if err := os.MkdirAll(receiptsDir(), 0o700); err != nil {
			return nil, err
		}
		name := presetRandomID(20) + "." + kind
		if err := os.WriteFile(filepath.Join(receiptsDir(), name), picture, 0o600); err != nil {
			return nil, err
		}
		if o.Receipt != "" {
			_ = os.Remove(filepath.Join(receiptsDir(), filepath.Base(o.Receipt)))
		}
		change["receipt"] = name
	}
	res := database.GetDB().Model(&model.StoreOrder{}).
		Where("id = ? AND status IN ?", o.Id, []string{model.OrderNew, model.OrderPending, model.OrderRejected}).Updates(change)
	if res.Error != nil {
		return nil, res.Error
	}
	if o, err = s.Order(code); err == nil && o.Status == model.OrderPending {
		go s.tellSeller(*o)
	}
	return o, err
}

// StoreOrderView is an order as its customer sees it.
type StoreOrderView struct {
	Code     string        `json:"code"`
	PlanId   int           `json:"planId"`
	Plan     string        `json:"plan"`
	TotalGb  int64         `json:"totalGb"`
	Days     int           `json:"days"`
	Price    int64         `json:"price"`
	Status   string        `json:"status"`
	Reason   string        `json:"reason"`
	Renew    bool          `json:"renew"`
	Created  int64         `json:"created"`
	Account  *accountNow   `json:"account,omitempty"`
	Email    string        `json:"email,omitempty"`
	Sub      string        `json:"sub,omitempty"`
	Links    []string      `json:"links,omitempty"`
	Files    []SharedFile  `json:"files,omitempty"`
	Logins   []SharedLogin `json:"logins,omitempty"`
	HasProof bool          `json:"hasProof"`
}

// Show gives a customer their order, and the account once there is one. host is where
// they opened the site.
func (s *StoreService) Show(o *model.StoreOrder, host string) *StoreOrderView {
	v := &StoreOrderView{Code: o.Code, PlanId: o.PlanId, Plan: o.PlanName, TotalGb: o.TotalGb, Days: o.Days, Price: o.Price,
		Status: o.Status, Reason: o.Reason, Renew: o.Renew, Created: o.CreatedAt, HasProof: o.Receipt != "" || o.PayRef != ""}
	if o.Status != model.OrderDone {
		return v
	}
	if v.Account = readAccount(o.Email); v.Account == nil {
		return v
	}
	acc, _ := (&AccountService{}).GetAccountByEmail(o.Email)
	v.Email, v.Sub = o.Email, (&SettingService{}).SubURL(host, acc.SubID)
	if ShareLinks != nil {
		v.Links, v.Files = ShareLinks(acc.SubID, extractHostname(host))
	}
	if ShareLogins != nil {
		v.Logins = ShareLogins(acc.SubID, extractHostname(host))
	}
	return v
}

// Orders lists them for the seller, the ones waiting for an answer first.
func (s *StoreService) Orders(status, search string, page, size int) ([]model.StoreOrder, int64, error) {
	q := database.GetDB().Model(&model.StoreOrder{})
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if search = strings.TrimSpace(search); search != "" {
		like := "%" + search + "%"
		q = q.Where("code LIKE ? OR name LIKE ? OR contact LIKE ? OR email LIKE ? OR pay_ref LIKE ?",
			strings.ToUpper(like), like, like, like, like)
	}
	var total int64
	rows := []model.StoreOrder{}
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := q.Order("CASE WHEN status = 'pending' THEN 0 WHEN status = 'delivering' THEN 0 ELSE 1 END, id DESC").
		Offset((page - 1) * size).Limit(size).Find(&rows).Error
	return rows, total, err
}

// StoreTotals are the numbers above the list.
type StoreTotals struct {
	Pending int64 `json:"pending"`
	Today   int64 `json:"today"`
	Month   int64 `json:"month"`
	Sold    int64 `json:"sold"`
}

// Totals counts what is waiting and what came in.
func (s *StoreService) Totals() StoreTotals {
	var t StoreTotals
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()
	count := func(where string, args ...any) *gorm.DB {
		return database.GetDB().Model(&model.StoreOrder{}).Where(where, args...)
	}
	count("status = ?", model.OrderPending).Count(&t.Pending)
	count("status = ?", model.OrderDone).Count(&t.Sold)
	const sum = "COALESCE(SUM(price), 0)"
	count("status = ? AND decided_at >= ?", model.OrderDone, day).Select(sum).Scan(&t.Today)
	count("status = ? AND decided_at >= ?", model.OrderDone, now.AddDate(0, 0, -30).UnixMilli()).Select(sum).Scan(&t.Month)
	return t
}

func (s *StoreService) byID(id int) (*model.StoreOrder, error) {
	var o model.StoreOrder
	if err := database.GetDB().First(&o, id).Error; err != nil {
		return nil, errors.New("این سفارش پیدا نشد")
	}
	return &o, nil
}

// Approve makes the account an order is for. Approving twice, or from the panel and
// Telegram at once, delivers once.
func (s *StoreService) Approve(id int) (*model.StoreOrder, error) {
	db, now := database.GetDB(), time.Now()
	res := db.Model(&model.StoreOrder{}).
		Where("id = ? AND (status IN ? OR (status = ? AND decided_at < ?))", id,
			[]string{model.OrderNew, model.OrderPending, model.OrderRejected},
			model.OrderDelivering, now.Add(-3*time.Minute).UnixMilli()). // left behind by a panel that stopped half-way
		Updates(map[string]any{"status": model.OrderDelivering, "decided_at": now.UnixMilli(), "reason": ""})
	if res.Error != nil {
		return nil, res.Error
	}
	o, err := s.byID(id)
	if err != nil {
		return nil, err
	}
	if res.RowsAffected == 0 {
		if o.Status == model.OrderDone {
			return o, nil
		}
		return nil, errors.New("این سفارش همین الان در حال تحویل است")
	}
	email := o.Email
	if !o.Renew && email == "" {
		cfg, _ := s.Site()
		email = fmt.Sprintf("%s%d", cfg.Prefix, o.Id)
		if taken, _ := (&AccountService{}).GetAccountByEmail(email); taken != nil && taken.SubID != o.SubId {
			email += "-" + presetRandomID(4)
		}
		// Written down before the account exists, so a second try finds the first one.
		db.Model(o).Update("email", email)
	}
	made, err := (&AccountService{}).GetAccountByEmail(email)
	subId := o.SubId
	if err == nil && (o.Renew || made == nil) {
		subId, err = sell(sale{Email: email, SubId: o.SubId, TotalGb: o.TotalGb, Days: o.Days, LimitIp: o.LimitIp,
			Inbounds: parseIDs(o.InboundIds), Comment: strings.TrimSpace(o.Name + " " + o.Contact)})
	}
	if err != nil {
		db.Model(&model.StoreOrder{}).Where("id = ?", id).Update("status", model.OrderPending)
		return nil, err
	}
	err = db.Model(&model.StoreOrder{}).Where("id = ?", id).
		Updates(map[string]any{"status": model.OrderDone, "sub_id": subId, "decided_at": time.Now().UnixMilli()}).Error
	if err != nil {
		return nil, err
	}
	if o, err = s.byID(id); err == nil {
		go s.tellReady(*o)
	}
	return o, err
}

// Reject turns an order down; the customer sees why and may send another receipt.
func (s *StoreService) Reject(id int, reason string) error {
	res := database.GetDB().Model(&model.StoreOrder{}).
		Where("id = ? AND status IN ?", id, []string{model.OrderNew, model.OrderPending, model.OrderRejected}).
		Updates(map[string]any{"status": model.OrderRejected, "reason": cleanLine(reason, 300), "decided_at": time.Now().UnixMilli()})
	if res.Error == nil && res.RowsAffected == 0 {
		return errors.New("این سفارش قبلاً تحویل شده")
	}
	return res.Error
}

// Delete forgets an order and its receipt. The account, if one was made, stays.
func (s *StoreService) Delete(id int) error {
	o, err := s.byID(id)
	if err != nil {
		return err
	}
	if o.Status == model.OrderDelivering {
		return errors.New("این سفارش همین الان در حال تحویل است")
	}
	if o.Receipt != "" {
		_ = os.Remove(filepath.Join(receiptsDir(), filepath.Base(o.Receipt)))
	}
	return database.GetDB().Delete(o).Error
}

// ReceiptFile is where an order's receipt picture is.
func (s *StoreService) ReceiptFile(id int) (string, error) {
	o, err := s.byID(id)
	if err != nil || o.Receipt == "" {
		return "", errors.New("این سفارش رسید ندارد")
	}
	return filepath.Join(receiptsDir(), filepath.Base(o.Receipt)), nil
}

// tellSeller says that an order is waiting.
func (s *StoreService) tellSeller(o model.StoreOrder) {
	(&WebhookService{}).FireEvent("store.order", "shop", map[string]any{"order": o.Id, "plan": o.PlanName, "price": o.Price})
	(&Tgbot{}).storeOrderWaiting(&o)
}
