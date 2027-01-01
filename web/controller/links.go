package controller

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/links"
	"github.com/mhsanaei/3x-ui/v2/logger"
	"github.com/mhsanaei/3x-ui/v2/util/common"
	"github.com/mhsanaei/3x-ui/v2/web/service"
)

// LinksController is the Tunnels page: the servers, the tunnels between them, their
// speed tests, and the button that makes the configs.
type LinksController struct {
	links service.LinkService
	xray  service.XrayService
}

// NewLinksController wires the routes.
func NewLinksController(g *gin.RouterGroup) *LinksController {
	a := &LinksController{}
	// These hold root logins of other machines, so they stay with whoever may
	// change the core itself.
	g.GET("/panel/tunnels", requirePerm(model.PermXraySettings), a.page)
	api := g.Group("/panel/api/links")
	api.Use(requirePerm(model.PermXraySettings))
	api.GET("/all", a.all)
	api.POST("/server/save", a.saveServer)
	api.POST("/server/:id/test", a.testServer)
	api.POST("/server/:id/del", a.delServer)
	api.POST("/save", a.save)
	api.POST("/:id/setup", a.setup)
	api.POST("/:id/stop", a.stop)
	api.POST("/:id/del", a.del)
	api.POST("/configs", a.configs)
	return a
}

func (a *LinksController) page(c *gin.Context) { html(c, "links.html", "pages.tunnels.title", nil) }

// body reads the one field the page posts: a JSON document. API callers may post the
// document itself.
func body(c *gin.Context, into any) error {
	if raw := c.PostForm("data"); raw != "" {
		return json.Unmarshal([]byte(raw), into)
	}
	return c.ShouldBindJSON(into)
}

func linkID(c *gin.Context) (int, error) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		return 0, common.NewError("the number is not valid")
	}
	return id, nil
}

func answer(c *gin.Context, obj any, err error) {
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, obj, nil)
}

func (a *LinksController) all(c *gin.Context) {
	servers, err := a.links.Servers()
	if err != nil {
		answer(c, nil, err)
		return
	}
	rows, err := a.links.Links()
	if err != nil {
		answer(c, nil, err)
		return
	}
	type row struct {
		model.Link
		Job   *service.LinkJob   `json:"job"`
		State *service.LinkState `json:"state"`
	}
	out := make([]row, 0, len(rows))
	for _, l := range rows {
		out = append(out, row{l, a.links.Job(l.Id), a.links.State(l.Id)})
	}
	key, err := a.links.PublicKey()
	answer(c, gin.H{"servers": servers, "links": out, "methods": links.Methods, "kinds": service.ConfigKinds, "publicKey": key}, err)
}

func (a *LinksController) saveServer(c *gin.Context) {
	var in struct {
		model.LinkServer
		Secret string `json:"secret"`
	}
	if err := body(c, &in); err != nil {
		answer(c, nil, err)
		return
	}
	saved, err := a.links.SaveServer(&in.LinkServer, in.Secret)
	answer(c, saved, err)
}

func (a *LinksController) testServer(c *gin.Context) {
	id, err := linkID(c)
	if err != nil {
		answer(c, nil, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
	defer cancel()
	row, err := a.links.TestServer(ctx, id)
	answer(c, row, err)
}

func (a *LinksController) delServer(c *gin.Context) {
	id, err := linkID(c)
	if err == nil {
		err = a.links.DeleteServer(id)
	}
	answer(c, nil, err)
}

func (a *LinksController) save(c *gin.Context) {
	var in model.Link
	if err := body(c, &in); err != nil {
		answer(c, nil, err)
		return
	}
	saved, err := a.links.SaveLink(&in)
	answer(c, saved, err)
}

func (a *LinksController) setup(c *gin.Context) {
	id, err := linkID(c)
	if err == nil {
		err = a.links.Setup(id, c.PostForm("test") == "true")
	}
	answer(c, nil, err)
}

func (a *LinksController) stop(c *gin.Context) {
	id, err := linkID(c)
	if err == nil {
		err = a.links.Stop(id)
	}
	answer(c, nil, err)
}

func (a *LinksController) del(c *gin.Context) {
	id, err := linkID(c)
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		err = a.links.DeleteLink(ctx, id, c.PostForm("force") == "true")
	}
	answer(c, nil, err)
}

func (a *LinksController) configs(c *gin.Context) {
	var in struct {
		LinkId int      `json:"linkId"`
		Kinds  []string `json:"kinds"`
		Prefix string   `json:"prefix"`
	}
	if err := body(c, &in); err != nil {
		answer(c, nil, err)
		return
	}
	made, restart, err := a.links.BuildConfigs(in.LinkId, in.Kinds, in.Prefix)
	for _, m := range made {
		if m.InboundId == 0 {
			continue
		}
		if serr := accountService.SyncInboundAccounts(database.GetDB(), m.InboundId); serr != nil {
			logger.Warning("syncing the accounts of a new config: ", serr)
		}
	}
	if err == nil {
		go a.links.Watch() // the running tunnels take the new ports at once
	}
	if restart {
		a.xray.SetToNeedRestart()
	}
	answer(c, made, err)
}
