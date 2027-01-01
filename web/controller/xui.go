package controller

import (
	"github.com/mhsanaei/3x-ui/v2/database/model"

	"github.com/gin-gonic/gin"
)

// XUIController is the main controller for the shahab panel, managing sub-controllers.
type XUIController struct {
	BaseController

	settingController     *SettingController
	xraySettingController *XraySettingController
	coreController        *CoreController
	adminController       *AdminController
	resellerController    *ResellerController
}

// NewXUIController creates a new XUIController and initializes its routes.
func NewXUIController(g *gin.RouterGroup) *XUIController {
	a := &XUIController{}
	a.initRouter(g)
	return a
}

// initRouter sets up the main panel routes and initializes sub-controllers.
func (a *XUIController) initRouter(g *gin.RouterGroup) {
	g = g.Group("/panel")
	g.Use(a.checkLogin)

	// One front-end for every page: the address tells it which to show, the checks
	// here keep a caller off the pages that are not theirs.
	page := func(c *gin.Context) { shell(c, "app") }

	// Not requirePerm: the overview is the one page whose grant lives in two columns
	// (an admin's PermAccessOverview, a reseller's AllowOverview), and
	// requireOverviewAccess reads both. A denial here goes to landingPath, never
	// blindly back to this route, which is what used to make gating it impossible.
	g.GET("/", requireOverviewAccess(), page)
	g.GET("/inbounds", requirePerm(model.PermAccessInbounds), page)
	// The account-centric view of the same data the Inbounds page shows, so it
	// takes the same claim.
	g.GET("/clients", requirePerm(model.PermAccessInbounds), page)
	g.GET("/settings", requirePerm(model.PermPanelSettings), page)
	g.GET("/xray", requirePerm(model.PermXraySettings), page)
	// Multi-node dashboard: the fleet view. Xray-settings class, like the other
	// fleet-wide configuration pages.
	g.GET("/nodes", requirePerm(model.PermXraySettings), page)
	g.GET("/core", requirePerm(model.PermCoreSettings), page)
	g.GET("/admins", requireSuperAdmin(), page)
	g.GET("/outbounds", requirePerm(model.PermXraySettings), page)
	g.GET("/bot", requirePerm(model.PermPanelSettings), page)
	g.GET("/logs", requireOverviewManage(), page)
	// Resellers is a permission and not requireSuperAdmin(), so a delegated admin can
	// run their own resellers. The escalation that opens (assigning someone else's
	// inbound to a reseller you then log in as) is closed in the service.
	g.GET("/resellers", requirePerm(model.PermManageResellers), page)

	a.settingController = NewSettingController(g)
	a.xraySettingController = NewXraySettingController(g)
	a.coreController = NewCoreController(g)
	a.adminController = NewAdminController(g)
	a.resellerController = NewResellerController(g)
}
