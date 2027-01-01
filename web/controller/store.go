package controller

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/util/common"
	"github.com/mhsanaei/3x-ui/v2/web/service"
	"github.com/mhsanaei/3x-ui/v2/web/ui"
)

// StoreController is the seller's side of the shop website.
type StoreController struct {
	store service.StoreService
	sms   service.SmsService
}

// NewStoreController wires the routes.
func NewStoreController(g *gin.RouterGroup) *StoreController {
	a := &StoreController{}
	g.GET("/panel/store", requirePerm(model.PermPanelSettings), func(c *gin.Context) { shell(c, "app") })
	api := g.Group("/panel/api/store", requirePerm(model.PermPanelSettings))
	api.GET("/site", a.site)
	api.POST("/site", a.saveSite)
	api.GET("/preview", a.preview)
	api.GET("/orders", a.orders)
	api.GET("/totals", func(c *gin.Context) { jsonObj(c, a.store.Totals(), nil) })
	api.GET("/orders/:id/receipt", a.receipt)
	api.POST("/orders/:id/approve", a.approve)
	api.POST("/orders/:id/reject", a.reject)
	api.POST("/orders/:id/del", a.del)
	api.GET("/customers", a.customers)
	api.POST("/customers/:id/block", a.block)
	api.GET("/sms", func(c *gin.Context) {
		jsonObj(c, gin.H{"sms": a.sms.Settings(), "ready": a.sms.Ready(), "trouble": service.SmsTrouble()}, nil)
	})
	api.POST("/sms", a.saveSms)
	api.POST("/sms/test", a.testSms)
	return a
}

func (a *StoreController) fail(c *gin.Context, err error) {
	jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
}

func (a *StoreController) site(c *gin.Context) {
	cfg, on := a.store.Site()
	s := &service.SettingService{}
	subs, _ := s.GetSubEnable()
	jsonObj(c, gin.H{"site": cfg, "enable": on, "served": subs, "smsReady": a.sms.Ready(), "url": s.SubBase(c.Request.Host) + "/", "sections": service.StoreSections}, nil)
}

func (a *StoreController) saveSite(c *gin.Context) {
	var in struct {
		Site   service.StoreConfig `json:"site"`
		Enable bool                `json:"enable"`
	}
	if err := body(c, &in); err != nil {
		a.fail(c, err)
		return
	}
	if err := a.store.Save(&in.Site, in.Enable); err != nil {
		a.fail(c, err)
		return
	}
	jsonObj(c, nil, nil)
}

// preview is the site inside the panel, before it is saved and before it is open.
func (a *StoreController) preview(c *gin.Context) {
	cfg, _ := a.store.Site()
	view := a.store.View(cfg, "")
	view["site"] = cfg // the pictures themselves, since their addresses are the site's
	view["base"], view["draft"], view["open"] = "/", true, true
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/html; charset=utf-8", ui.RenderStore(view, c.GetString("base_path"), cfg.Lang, cfg.Name, ""))
}

func (a *StoreController) orders(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	rows, total, err := a.store.Orders(c.Query("status"), c.Query("search"), max(page, 1), 50)
	if err != nil {
		a.fail(c, err)
		return
	}
	jsonObj(c, gin.H{"rows": rows, "total": total, "totals": a.store.Totals()}, nil)
}

func (a *StoreController) id(c *gin.Context) (int, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		a.fail(c, common.NewError("the number is not valid"))
		return 0, false
	}
	return id, true
}

func (a *StoreController) receipt(c *gin.Context) {
	id, ok := a.id(c)
	if !ok {
		return
	}
	path, err := a.store.ReceiptFile(id)
	if err != nil {
		c.String(http.StatusNotFound, "404 page not found")
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "private, no-store")
	c.File(path)
}

func (a *StoreController) approve(c *gin.Context) {
	if id, ok := a.id(c); ok {
		o, err := a.store.Approve(id)
		if err != nil {
			a.fail(c, err)
			return
		}
		jsonObj(c, o, nil)
	}
}

func (a *StoreController) reject(c *gin.Context) {
	if id, ok := a.id(c); ok {
		if err := a.store.Reject(id, c.PostForm("reason")); err != nil {
			a.fail(c, err)
			return
		}
		jsonObj(c, nil, nil)
	}
}

func (a *StoreController) customers(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	rows, total, err := a.store.Customers(c.Query("search"), max(page, 1), 50)
	if err != nil {
		a.fail(c, err)
		return
	}
	jsonObj(c, gin.H{"rows": rows, "total": total}, nil)
}

func (a *StoreController) block(c *gin.Context) {
	if id, ok := a.id(c); ok {
		if err := a.store.Block(id, c.PostForm("blocked") == "true"); err != nil {
			a.fail(c, err)
			return
		}
		jsonObj(c, nil, nil)
	}
}

func (a *StoreController) saveSms(c *gin.Context) {
	var in service.SmsSettings
	if err := body(c, &in); err != nil {
		a.fail(c, err)
		return
	}
	if err := a.sms.Save(in); err != nil {
		a.fail(c, err)
		return
	}
	jsonObj(c, nil, nil)
}

// testSms sends one code, to see that the settings are right.
func (a *StoreController) testSms(c *gin.Context) {
	phone := service.NormalPhone(c.PostForm("phone"))
	if phone == "" {
		a.fail(c, common.NewError("شمارهٔ موبایل را کامل بنویس"))
		return
	}
	code, err := a.sms.SendCode(c.Request.Context(), phone, "12345")
	if err != nil {
		a.fail(c, err)
		return
	}
	jsonObj(c, code, nil)
}

func (a *StoreController) del(c *gin.Context) {
	if id, ok := a.id(c); ok {
		if err := a.store.Delete(id); err != nil {
			a.fail(c, err)
			return
		}
		jsonObj(c, nil, nil)
	}
}
