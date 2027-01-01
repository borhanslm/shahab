package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
)

// SmsTrouble is why the last code could not be sent, or "".
func SmsTrouble() string { s, _ := smsTrouble.Load().(string); return s }

// Customers of the shop: they sign up and in with a code sent to their mobile, and have a
// page with their configs and orders.

// smsTrouble is why the last code could not be sent, for the seller.
var smsTrouble = func() *atomic.Value { v := &atomic.Value{}; v.Store(""); return v }()

const (
	codeLife    = 3 * time.Minute
	codeAgain   = time.Minute
	codeTries   = 5
	sessionLife = 90 * 24 * time.Hour
)

// NormalPhone gives an Iranian mobile number as 09xxxxxxxxx, or "".
func NormalPhone(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= '۰' && r <= '۹':
			b.WriteRune('0' + r - '۰')
		case r >= '٠' && r <= '٩':
			b.WriteRune('0' + r - '٠')
		case strings.ContainsRune(" +-()", r):
		default:
			return ""
		}
	}
	d := b.String()
	for _, prefix := range []string{"0098", "98", "0"} {
		if rest, ok := strings.CutPrefix(d, prefix); ok && len(rest) == 10 {
			d = rest
			break
		}
	}
	if len(d) != 10 || d[0] != '9' {
		return ""
	}
	return "0" + d
}

type sentCode struct {
	sum   [32]byte
	until time.Time
	sent  time.Time
	tries int
}

// codes are kept in memory: a restart only means asking for another one.
var codes = struct {
	sync.Mutex
	open  map[string]*sentCode
	since time.Time // of the counters below
	all   int
	by    map[string]int // messages, by number and by address
}{open: map[string]*sentCode{}, by: map[string]int{}}

func codeSum(phone, code string) [32]byte { return sha256.Sum256([]byte(phone + ":" + code)) }

// reserve counts a message before it is sent, since each one costs the seller money and
// annoys whoever it goes to.
func reserveCode(phone, ip string, now time.Time) error {
	codes.Lock()
	defer codes.Unlock()
	if now.Sub(codes.since) > time.Hour {
		codes.since, codes.all, codes.by = now, 0, map[string]int{}
		for k, c := range codes.open {
			if now.After(c.until) {
				delete(codes.open, k)
			}
		}
	}
	if c := codes.open[phone]; c != nil && now.Sub(c.sent) < codeAgain {
		return fmt.Errorf("کد همین الان فرستاده شد؛ %d ثانیهٔ دیگر دوباره امتحان کن", int((codeAgain-now.Sub(c.sent)).Seconds())+1)
	}
	if codes.by[phone] >= 5 || ip != "" && codes.by[ip] >= 15 || codes.all >= 400 {
		return errors.New("تعداد درخواست کد زیاد شد؛ یک ساعت دیگر امتحان کن")
	}
	codes.by[phone]++
	if ip != "" {
		codes.by[ip]++
	}
	codes.all++
	codes.open[phone] = &sentCode{sent: now, until: now} // holds the place while it is sent
	return nil
}

// SendLogin sends a code to a number.
func (s *StoreService) SendLogin(ctx context.Context, phone, ip string) error {
	if _, on := s.Site(); !on {
		return errors.New("فروشگاه بسته است")
	}
	if phone = NormalPhone(phone); phone == "" {
		return errors.New("شمارهٔ موبایل را کامل بنویس، مثل ۰۹۱۲۳۴۵۶۷۸۹")
	}
	sms := &SmsService{}
	if !sms.Ready() {
		return errors.New("ورود با پیامک هنوز راه نیفتاده؛ به پشتیبانی پیام بده")
	}
	now := time.Now()
	if err := reserveCode(phone, ip, now); err != nil {
		return err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(90000))
	if err != nil {
		return err
	}
	code, err := sms.SendCode(ctx, phone, fmt.Sprint(10000+n.Int64()))
	if err != nil {
		codes.Lock()
		delete(codes.open, phone)
		codes.Unlock()
		// What is wrong with the seller's account is not the customer's business.
		(&WebhookService{}).FireEvent("store.sms_failed", "shop", map[string]any{"reason": err.Error()})
		smsTrouble.Store(err.Error())
		return errors.New("پیامک فرستاده نشد؛ کمی بعد دوباره امتحان کن")
	}
	smsTrouble.Store("")
	codes.Lock()
	codes.open[phone] = &sentCode{sum: codeSum(phone, code), sent: now, until: time.Now().Add(codeLife)}
	codes.Unlock()
	return nil
}

// Verify takes the code and signs the customer in, making them one if they are new. It
// returns the secret their browser keeps.
func (s *StoreService) Verify(phone, code, name string) (string, *model.StoreCustomer, error) {
	phone = NormalPhone(phone)
	codes.Lock()
	c := codes.open[phone]
	if c == nil || time.Now().After(c.until) {
		codes.Unlock()
		return "", nil, errors.New("این کد دیگر اعتبار ندارد؛ یک کد تازه بگیر")
	}
	c.tries++
	sum := codeSum(phone, strings.TrimSpace(latinDigits(code)))
	right := subtle.ConstantTimeCompare(sum[:], c.sum[:]) == 1
	if right || c.tries >= codeTries {
		c.until = time.Time{} // used up; the time of sending still counts
	}
	codes.Unlock()
	if !right {
		return "", nil, errors.New("کد درست نیست")
	}
	db, now := database.GetDB(), time.Now().UnixMilli()
	who := &model.StoreCustomer{}
	err := db.Where(model.StoreCustomer{Phone: phone}).Attrs(model.StoreCustomer{Name: cleanLine(name, 60)}).FirstOrCreate(who).Error
	if err != nil {
		return "", nil, err
	}
	if who.Blocked {
		return "", nil, errors.New("این شماره در این فروشگاه بسته است")
	}
	// What they ordered before there was signing up, with this number.
	db.Model(&model.StoreOrder{}).Where("customer_id = 0 AND contact = ?", phone).Update("customer_id", who.Id)
	secret := presetRandomID(40)
	db.Where("seen_at < ?", time.Now().Add(-sessionLife).UnixMilli()).Delete(&model.StoreSession{})
	if err := db.Create(&model.StoreSession{CustomerId: who.Id, Hash: sessionHash(secret), SeenAt: now}).Error; err != nil {
		return "", nil, err
	}
	db.Model(who).Update("seen_at", now)
	return secret, who, nil
}

func latinDigits(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return '0' + r - '۰'
		case r >= '٠' && r <= '٩':
			return '0' + r - '٠'
		}
		return r
	}, s)
}

func sessionHash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// Who is the customer a browser's secret belongs to, or nil.
func (s *StoreService) Who(secret string) *model.StoreCustomer {
	if len(secret) != 40 {
		return nil
	}
	db := database.GetDB()
	var ses model.StoreSession
	if db.Where("hash = ?", sessionHash(secret)).Limit(1).Find(&ses).RowsAffected == 0 {
		return nil
	}
	now := time.Now()
	seen := time.UnixMilli(ses.SeenAt)
	if now.Sub(seen) > sessionLife {
		return nil
	}
	var who model.StoreCustomer
	if db.Where("blocked = ?", false).Limit(1).Find(&who, ses.CustomerId).RowsAffected == 0 {
		return nil
	}
	if now.Sub(seen) > time.Hour {
		db.Model(&ses).Update("seen_at", now.UnixMilli())
		db.Model(&who).Update("seen_at", now.UnixMilli())
	}
	return &who
}

// SignOut forgets one browser.
func (s *StoreService) SignOut(secret string) {
	database.GetDB().Where("hash = ?", sessionHash(secret)).Delete(&model.StoreSession{})
}

// Rename changes the name a customer goes by.
func (s *StoreService) Rename(who *model.StoreCustomer, name string) error {
	return database.GetDB().Model(who).Update("name", cleanLine(name, 60)).Error
}

// CustomerConfig is one account on a customer's page.
type CustomerConfig struct {
	Id      string      `json:"id"` // its subscription id
	Email   string      `json:"email"`
	Plan    string      `json:"plan"`
	Account *accountNow `json:"account"`
}

// CustomerPage is everything on it.
type CustomerPage struct {
	Phone   string           `json:"phone"`
	Name    string           `json:"name"`
	Configs []CustomerConfig `json:"configs"`
	Orders  []StoreOrderView `json:"orders"`
}

// emailsOf lists a customer's accounts, the newest first, with the plan last bought.
func emailsOf(id int) ([]string, map[string]string) {
	db := database.GetDB()
	var done []model.StoreOrder
	db.Where("customer_id = ? AND status = ? AND email <> ''", id, model.OrderDone).Order("id DESC").Find(&done)
	var own []string
	db.Model(&model.StoreOwned{}).Where("customer_id = ?", id).Order("id DESC").Pluck("email", &own)
	plans := map[string]string{}
	var emails []string
	for _, o := range done {
		if _, ok := plans[o.Email]; !ok {
			plans[o.Email] = o.PlanName
			emails = append(emails, o.Email)
		}
	}
	for _, e := range own {
		if _, ok := plans[e]; !ok {
			plans[e] = ""
			emails = append(emails, e)
		}
	}
	return emails, plans
}

// Page gives a customer their page.
func (s *StoreService) Page(who *model.StoreCustomer) *CustomerPage {
	p := &CustomerPage{Phone: who.Phone, Name: who.Name, Configs: []CustomerConfig{}, Orders: []StoreOrderView{}}
	emails, plans := emailsOf(who.Id)
	for _, e := range emails {
		acc, err := (&AccountService{}).GetAccountByEmail(e)
		if err != nil || acc == nil {
			continue // the seller deleted it
		}
		p.Configs = append(p.Configs, CustomerConfig{acc.SubID, e, plans[e], readAccount(e)})
	}
	var orders []model.StoreOrder
	database.GetDB().Where("customer_id = ?", who.Id).Order("id DESC").Limit(50).Find(&orders)
	for i := range orders {
		o := orders[i]
		p.Orders = append(p.Orders, StoreOrderView{Code: o.Code, Plan: o.PlanName, TotalGb: o.TotalGb, Days: o.Days, Price: o.Price, Status: o.Status, Reason: o.Reason, Renew: o.Renew, Created: o.CreatedAt})
	}
	return p
}

// Config gives a customer one of their own accounts with everything to connect with.
func (s *StoreService) Config(who *model.StoreCustomer, subId, host string) (*StoreOrderView, error) {
	acc := accountBySub(subId)
	emails, plans := emailsOf(who.Id)
	if acc == nil {
		return nil, errors.New("این کانفیگ پیدا نشد")
	}
	for _, e := range emails {
		if e == acc.Email {
			return s.Show(&model.StoreOrder{Status: model.OrderDone, Email: e, SubId: subId, PlanName: plans[e]}, host), nil
		}
	}
	return nil, errors.New("این کانفیگ پیدا نشد")
}

// Add puts an account the customer already has on their page. Its subscription link is
// what shows that it is theirs.
func (s *StoreService) Add(who *model.StoreCustomer, link string) error {
	link = strings.TrimSpace(link)
	if u, err := url.Parse(link); err == nil && u.Path != "" {
		link = strings.Trim(u.Path, "/")
	}
	if i := strings.LastIndex(link, "/"); i >= 0 {
		link = link[i+1:]
	}
	acc := accountBySub(link)
	if acc == nil {
		return errors.New("کانفیگی با این لینک پیدا نشد؛ لینک سابسکریپشن را کامل بچسبان")
	}
	return database.GetDB().Where(model.StoreOwned{CustomerId: who.Id, Email: acc.Email}).FirstOrCreate(&model.StoreOwned{}).Error
}

// ---- the seller's list --------------------------------------------------------

// CustomerRow is a customer in it.
type CustomerRow struct {
	model.StoreCustomer
	Orders int64 `json:"orders"`
	Paid   int64 `json:"paid"`
}

// Customers lists them, the newest first.
func (s *StoreService) Customers(search string, page, size int) ([]CustomerRow, int64, error) {
	q := database.GetDB().Model(&model.StoreCustomer{})
	if search = strings.TrimSpace(search); search != "" {
		like := "%" + latinDigits(search) + "%"
		q = q.Where("phone LIKE ? OR name LIKE ?", like, "%"+search+"%")
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var people []model.StoreCustomer
	if err := q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&people).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]CustomerRow, len(people))
	for i, c := range people {
		rows[i].StoreCustomer = c
		database.GetDB().Model(&model.StoreOrder{}).Where("customer_id = ? AND status = ?", c.Id, model.OrderDone).
			Select("COUNT(*) AS orders, COALESCE(SUM(price), 0) AS paid").Row().Scan(&rows[i].Orders, &rows[i].Paid)
	}
	return rows, total, nil
}

// Block shuts a customer out, or lets them back in. Their configs are not touched.
func (s *StoreService) Block(id int, blocked bool) error {
	db := database.GetDB()
	if blocked {
		db.Where("customer_id = ?", id).Delete(&model.StoreSession{})
	}
	return db.Model(&model.StoreCustomer{}).Where("id = ?", id).Update("blocked", blocked).Error
}
