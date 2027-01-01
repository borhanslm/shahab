package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/links"
	"github.com/mhsanaei/3x-ui/v2/logger"
	"github.com/mhsanaei/3x-ui/v2/util/secure"
)

// Text messages through Melipayamak, in the four ways an account there can have:
//
//	otp     the console's API key alone; they make the code and its text
//	shared  the console's API key and a text of the seller's they approved
//	base    the older username and password, and such a text
//	line    username and password, and a line of the seller's own; any text
const (
	smsConsole = "https://console.melipayamak.com/api/send/"
	smsClassic = "https://rest.payamak-panel.com/api/SendSMS/"
)

// SmsService sends them.
type SmsService struct{}

// SmsSettings is what the seller's form holds. The secrets only go in.
type SmsSettings struct {
	model.StoreSms
	ApiKey      string `json:"apiKey"`
	Password    string `json:"password"`
	HasKey      bool   `json:"hasKey"`
	HasPassword bool   `json:"hasPassword"`
}

func (s *SmsService) row() *model.StoreSms {
	r := &model.StoreSms{}
	database.GetDB().Limit(1).Find(r, 1)
	r.Id = 1
	return r
}

// Settings reads the form, without the secrets.
func (s *SmsService) Settings() SmsSettings {
	r := s.row()
	return SmsSettings{StoreSms: *r, HasKey: r.ApiKey != "", HasPassword: r.Password != ""}
}

// Ready says whether messages can be sent at all.
func (s *SmsService) Ready() bool { return s.check(s.row()) == nil }

func (s *SmsService) check(r *model.StoreSms) error {
	key, login := r.ApiKey != "", r.Username != "" && r.Password != ""
	switch {
	case r.Mode == "otp" && key, r.Mode == "shared" && key && r.BodyId > 0, r.Mode == "base" && login && r.BodyId > 0, r.Mode == "line" && login && r.Sender != "":
		return nil
	case r.Mode == "":
		return errors.New("پیامک هنوز تنظیم نشده")
	}
	return errors.New("همهٔ خانه‌های این روش پیامک پر نشده")
}

// Save stores the form. An empty secret keeps the one that is there.
func (s *SmsService) Save(in SmsSettings) error {
	r := s.row()
	r.Mode, r.Username, r.BodyId, r.ReadyId, r.Sender = in.Mode, strings.TrimSpace(in.Username), in.BodyId, in.ReadyId, strings.TrimSpace(in.Sender)
	for _, x := range []struct {
		new string
		old *string
	}{{in.ApiKey, &r.ApiKey}, {in.Password, &r.Password}} {
		if v := strings.TrimSpace(x.new); v != "" {
			// The console shows the key at the end of an address; taking all of it is an
			// easy mistake.
			if i := strings.LastIndex(v, "/"); i >= 0 && strings.HasPrefix(v, "https://") {
				v = v[i+1:]
			}
			sealed, err := secure.Encrypt(v)
			if err != nil {
				return err
			}
			*x.old = sealed
		}
	}
	if r.Mode != "" {
		if err := s.check(r); err != nil {
			return err
		}
	}
	return database.GetDB().Save(r).Error
}

// SendCode sends a code to sign in with, and returns the one that was sent: in one of the
// ways they make it, not us.
func (s *SmsService) SendCode(ctx context.Context, phone, code string) (string, error) {
	r := s.row()
	if err := s.check(r); err != nil {
		return "", err
	}
	if r.Mode == "otp" {
		var out struct {
			Code   any    `json:"code"` // text or a number
			Status string `json:"status"`
		}
		if err := s.post(ctx, smsConsole+"otp/"+secure.Decrypt(r.ApiKey), map[string]any{"to": phone}, &out); err != nil {
			return "", err
		}
		made := ""
		switch v := out.Code.(type) {
		case string:
			made = strings.TrimSpace(v)
		case float64:
			made = strconv.FormatInt(int64(v), 10)
		}
		if len(made) < 4 {
			return "", smsRefused(out.Status)
		}
		return made, nil
	}
	return code, s.send(ctx, r, phone, r.BodyId, []string{code}, "کد ورود: "+code)
}

// send sends an approved text with its blanks filled in, or on an own line, a whole text.
func (s *SmsService) send(ctx context.Context, r *model.StoreSms, phone string, bodyId int, blanks []string, text string) error {
	if r.Mode == "shared" || r.Mode == "otp" {
		var out struct {
			RecId  json.Number `json:"recId"`
			Status string      `json:"status"`
		}
		if err := s.post(ctx, smsConsole+"shared/"+secure.Decrypt(r.ApiKey), map[string]any{"bodyId": bodyId, "to": phone, "args": blanks}, &out); err != nil {
			return err
		}
		if n, err := out.RecId.Int64(); err != nil || n <= 0 {
			return smsRefused(out.Status)
		}
		return nil
	}
	method, body := "BaseServiceNumber", map[string]any{"username": r.Username, "password": secure.Decrypt(r.Password), "to": phone}
	if r.Mode == "line" {
		method, body["from"], body["text"], body["isFlash"] = "SendSMS", r.Sender, text, false
	} else {
		body["bodyId"], body["text"] = bodyId, strings.Join(blanks, ";")
	}
	var out struct {
		Value     string
		RetStatus int
	}
	if err := s.post(ctx, smsClassic+method, body, &out); err != nil {
		return err
	}
	// A good answer is the long number of the message. A short one is the reason.
	if out.RetStatus == 1 && len(out.Value) >= 6 && !strings.HasPrefix(out.Value, "-") {
		return nil
	}
	if out.RetStatus == 1 && out.Value != "" {
		return smsRefused(out.Value)
	}
	return smsRefused(strconv.Itoa(out.RetStatus))
}

// What their codes mean, for those a seller can do something about.
var smsReasons = map[string]string{
	"0": "نام کاربری یا رمز ملی پیامک درست نیست", "2": "اعتبار ملی پیامک تمام شده", "3": "سقف ارسال روزانهٔ ملی پیامک پر شده", "4": "سقف حجم ارسال ملی پیامک پر شده",
	"5": "شمارهٔ فرستنده درست نیست", "6": "ملی پیامک در حال به‌روزرسانی است", "7": "متن پیامک کلمهٔ فیلترشده دارد", "9": "از خط عمومی نمی‌شود با وب‌سرویس فرستاد",
	"10": "حساب ملی پیامک فعال نیست", "11": "پیامک ارسال نشد", "12": "مدارک حساب ملی پیامک کامل نیست", "16": "شمارهٔ گیرنده پیدا نشد", "18": "شمارهٔ گیرنده درست نیست", "35": "این شماره در لیست سیاه مخابرات است",
	"-1": "وب‌سرویس این حساب ملی پیامک فعال نیست", "-3": "خط ارسالی در ملی پیامک تعریف نشده", "-4": "کد پترن درست نیست یا هنوز تأیید نشده", "-5": "متن با متغیرهای پترن جور نیست", "-6": "خطای داخلی ملی پیامک", "-7": "خطای شمارهٔ فرستنده در ملی پیامک", "-10": "داخل متغیر پترن لینک هست",
	"108": "آی‌پی این سرور به خاطر تلاش ناموفق در ملی پیامک بسته شده", "109": "باید آی‌پی این سرور را در ملی پیامک مجاز کنی", "110": "در ملی پیامک به‌جای رمز باید ApiKey را بنویسی", "111": "آی‌پی این سرور در ملی پیامک مجاز نیست",
}

func smsRefused(why string) error {
	why = strings.TrimSpace(why)
	if t := smsReasons[strings.TrimSuffix(why, "-")]; t != "" {
		return errors.New(t)
	}
	if t := smsReasons[why]; t != "" {
		return errors.New(t)
	}
	if why == "" {
		why = "بدون توضیح"
	}
	return fmt.Errorf("ملی پیامک نپذیرفت: %s", why)
}

var errSmsNet = errors.New("ملی پیامک جواب نمی‌دهد")

// post sends one request, from here or, when nothing answers here, from the Iran server:
// their side may one day turn servers abroad away.
func (s *SmsService) post(ctx context.Context, url string, body, answer any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	out, err := smsPost(ctx, url, raw)
	if err != nil {
		var fromIran []byte
		if fromIran, err = s.postFromIran(ctx, url, raw); err != nil {
			return errSmsNet
		}
		out = fromIran
	}
	if err := json.Unmarshal(out, answer); err != nil {
		return errors.New("ملی پیامک جواب نامفهومی داد؛ کلید یا رمز را نگاه کن")
	}
	return nil
}

// smsPost is replaced in tests.
var smsPost = func(ctx context.Context, url string, body []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		// The address holds the key, and so does the error that quotes it.
		logger.Warning("the text message provider does not answer")
		return nil, errSmsNet
	}
	defer res.Body.Close()
	return io.ReadAll(io.LimitReader(res.Body, 64<<10))
}

func (s *SmsService) postFromIran(ctx context.Context, url string, body []byte) ([]byte, error) {
	var iran model.LinkServer
	if database.GetDB().Where("role = ? AND local = ?", "iran", false).Order("id").Limit(1).Find(&iran).RowsAffected == 0 {
		return nil, errSmsNet
	}
	r, _, err := (&LinkService{}).connect(ctx, iran.Id)
	if err != nil {
		return nil, err
	}
	return links.PostFrom(ctx, r, url, body)
}

// tellReady tells a customer that their order is delivered, when the seller has a text
// for it.
func (s *StoreService) tellReady(o model.StoreOrder) {
	sms := &SmsService{}
	r := sms.row()
	if o.CustomerId == 0 || sms.check(r) != nil || r.ReadyId <= 0 && r.Mode != "line" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cfg, _ := s.Site()
	if err := sms.send(ctx, r, o.Contact, r.ReadyId, []string{o.PlanName}, cfg.Name+"\nکانفیگ «"+o.PlanName+"» آماده است. در پنل کاربری‌ات ببین."); err != nil {
		logger.Warning("telling a customer about order ", o.Id, ": ", err)
	}
}
