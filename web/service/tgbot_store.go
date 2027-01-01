package service

import (
	"context"
	"fmt"
	"html"
	"os"
	"strconv"
	"time"

	"github.com/mymmrac/telego"
	tu "github.com/mymmrac/telego/telegoutil"

	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/logger"
)

// Orders of the shop website, answered from Telegram.

// storeOrderWaiting shows the admins an order with its receipt and the two answers.
func (t *Tgbot) storeOrderWaiting(o *model.StoreOrder) {
	if bot == nil || !t.IsRunning() {
		return
	}
	line := func(label, value string) string {
		if value == "" {
			return ""
		}
		return "\n" + label + ": " + html.EscapeString(value)
	}
	kind := "سفارش تازه"
	if o.Renew {
		kind = "تمدید " + o.Email
	}
	text := fmt.Sprintf("🛒 <b>%s</b> #%d\n%s، %d", html.EscapeString(kind), o.Id, html.EscapeString(o.PlanName), o.Price) +
		line("نام", o.Name) + line("تماس", o.Contact) + line("شمارهٔ پیگیری", o.PayRef) + line("یادداشت", o.Note)
	keys := tu.InlineKeyboard(tu.InlineKeyboardRow(
		tu.InlineKeyboardButton("✅ تأیید و تحویل").WithCallbackData(fmt.Sprintf("store_ok %d", o.Id)),
		tu.InlineKeyboardButton("❌ رد").WithCallbackData(fmt.Sprintf("store_no %d", o.Id)),
	))
	path, err := (&StoreService{}).ReceiptFile(o.Id)
	for _, admin := range adminIds {
		if err == nil && t.sendReceipt(admin, path, text, keys) {
			continue
		}
		t.SendMsgToTgbot(admin, text, keys)
	}
}

func (t *Tgbot) sendReceipt(chat int64, path, text string, keys *telego.InlineKeyboardMarkup) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if len([]rune(text)) > 1000 { // Telegram's limit for a caption; the note is the long part
		return false
	}
	_, err = bot.SendPhoto(ctx, tu.Photo(tu.ID(chat), tu.File(file)).WithCaption(text).WithParseMode("HTML").WithReplyMarkup(keys))
	if err != nil {
		logger.Warning("sending a receipt to Telegram: ", err)
	}
	return err == nil
}

// storeAnswer is an admin pressing one of the two buttons.
func (t *Tgbot) storeAnswer(chat int64, callback, action, number string) {
	id, err := strconv.Atoi(number)
	if err != nil {
		return
	}
	store := &StoreService{}
	if action == "store_no" {
		if err = store.Reject(id, "پرداخت تأیید نشد"); err == nil {
			t.sendCallbackAnswerTgBot(callback, "رد شد")
			t.SendMsgToTgbot(chat, fmt.Sprintf("❌ سفارش #%d رد شد.", id))
			return
		}
	} else {
		var o *model.StoreOrder
		if o, err = store.Approve(id); err == nil {
			t.sendCallbackAnswerTgBot(callback, "تحویل شد")
			t.SendMsgToTgbot(chat, fmt.Sprintf("✅ سفارش #%d تحویل شد: %s", id, html.EscapeString(o.Email)))
			return
		}
	}
	t.sendCallbackAnswerTgBot(callback, err.Error())
}
