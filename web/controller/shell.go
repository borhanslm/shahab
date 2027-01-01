package controller

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v2/config"
	"github.com/mhsanaei/3x-ui/v2/web/service"
	"github.com/mhsanaei/3x-ui/v2/web/session"
	"github.com/mhsanaei/3x-ui/v2/web/ui"
)

// shell answers with the front-end, which then shows the page the address names.
// What it is told here only decides what it SHOWS; every endpoint still checks the
// caller itself.
func shell(c *gin.Context, app string) {
	lang, err := c.Cookie("lang")
	if err != nil || lang == "" {
		lang = "fa-IR"
	}
	boot := gin.H{"base": c.GetString("base_path"), "version": config.GetVersion(), "lang": lang, "host": browserHost(c)}
	brand := "شهاب"
	if !strings.HasPrefix(lang, "fa") {
		brand = "Shahab"
	}
	if st, err := (&service.SettingService{}).GetAllSetting(); err == nil {
		if st.BrandName != "" {
			brand = st.BrandName
		}
		boot["accent"] = st.AccentColor
		if session.IsLogin(c) {
			boot["message"], boot["hidden"] = st.DashboardMessage, st.HiddenMenus
			boot["subPort"], boot["subPath"] = st.SubPort, st.SubPath
			boot["openPorts"] = service.OpenPorts()
		}
	}
	boot["brand"] = brand
	if user := session.GetLoginUser(c); user != nil {
		boot["user"] = gin.H{"id": user.Id, "name": user.Username, "twoFactor": currentTwoFactorEnabled(c)}
		boot["perms"] = templatePerms(c)
		boot["reseller"] = templateReseller(c)
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/html; charset=utf-8", ui.Render(ui.Page{Base: c.GetString("base_path"),
		Version: config.GetAssetVersion(), App: app, Lang: lang, Title: brand, Boot: boot}))
}

// UIController serves the front-end's files and the few reads only it needs.
type UIController struct{}

// NewUIController wires the routes.
func NewUIController(g *gin.RouterGroup) *UIController {
	a := &UIController{}
	g.GET("/ui/:version/*file", func(c *gin.Context) { ui.Serve(c.Writer, c.Request, c.Param("file")) })
	return a
}

// clientLinks gives everything one customer can be handed: the subscription address,
// each config as a link, and the config files of the protocols that have no link.
func (a *InboundController) clientLinks(c *gin.Context) {
	row, err := accountService.GetAccountByEmail(c.Param("email"))
	if err != nil || row == nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.notFound"), errNotOwned)
		return
	}
	host := browserHost(c)
	out := gin.H{"links": []string{}, "files": []any{}, "sub": (&service.SettingService{}).SubURL(c.Request.Host, row.SubID)}
	if service.ShareLinks != nil {
		links, files := service.ShareLinks(row.SubID, host)
		if links != nil {
			out["links"] = links
		}
		if files != nil {
			out["files"] = files
		}
	}
	out["logins"] = []any{}
	if service.ShareLogins != nil {
		if l := service.ShareLogins(row.SubID, host); l != nil {
			out["logins"] = l
		}
	}
	jsonObj(c, out, nil)
}
