package sub

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/web/service"
	"github.com/mhsanaei/3x-ui/v2/web/ui"
)

// The shop website, on the server customers already reach for their subscriptions.

var store service.StoreService

// storeFiles are the files of the front-end the site uses. The panel's own stay unseen.
var storeFiles = []string{"shop.js", "shop.css", "kit.js", "preact.js", "qrious.js", "logo.svg", "fonts/Estedad.woff2"}

func storeJSON(c *gin.Context, obj any, err error) {
	c.Header("Cache-Control", "no-store")
	if err != nil {
		status := http.StatusOK
		if errors.Is(err, service.ErrStoreBusy) {
			status = http.StatusTooManyRequests
		}
		c.JSON(status, gin.H{"success": false, "msg": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "obj": obj})
}

// customerIP is the address an order came from when it says something: everybody who
// comes through the tunnel arrives from this machine itself.
func customerIP(c *gin.Context) string {
	host, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || ip.IsPrivate() || ip.IsLoopback() {
		return ""
	}
	return ip.String()
}

func serveStore(c *gin.Context) {
	cfg, on := store.Site()
	path := strings.Trim(c.Request.URL.Path, "/")
	part := strings.Split(path, "/")
	read := c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead
	// The front-end's files, for the shop and for the customers' own pages. Those are
	// under the subscription path, which may be all that a proxy in front lets through.
	if at := slices.Index(part, "ui"); read && at >= 0 && len(part) > at+2 {
		if name := strings.Join(part[at+2:], "/"); slices.Contains(storeFiles, name) {
			c.Status(http.StatusOK) // NoRoute starts from 404
			ui.Serve(c.Writer, c.Request, name)
			return
		}
	}
	if read && len(part) == 3 && part[0] == "shop" && part[1] == "pic" {
		if kind, data, err := store.Picture(part[2]); err == nil {
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Cache-Control", "public, max-age=604800")
			c.Data(http.StatusOK, kind, data)
			return
		}
	}
	if !on {
		c.String(http.StatusNotFound, "404 page not found")
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Frame-Options", "DENY")
	c.Header("Referrer-Policy", "no-referrer") // an order's code is in its address
	switch {
	case read && (path == "" || path == "track" || len(part) == 2 && part[0] == "o"):
		c.Header("Cache-Control", "no-store")
		c.Data(http.StatusOK, "text/html; charset=utf-8", storePage(cfg, on, "/", nil, cfg.Intro))
	case read && len(part) == 3 && part[0] == "shop" && part[1] == "order":
		o, err := store.Order(part[2])
		if err != nil {
			storeJSON(c, nil, err)
			return
		}
		storeJSON(c, store.Show(o, c.Request.Host), nil)
	case c.Request.Method == http.MethodPost && path == "shop/order":
		var req service.StoreRequest
		if err := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)).Decode(&req); err != nil {
			storeJSON(c, nil, errors.New("سفارش درست نرسید؛ دوباره امتحان کن"))
			return
		}
		answer(c, func() (*model.StoreOrder, error) { return store.Place(req, customerIP(c)) })
	case c.Request.Method == http.MethodPost && len(part) == 4 && part[0] == "shop" && part[1] == "order" && part[3] == "paid":
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.MaxReceipt+64<<10)
		var picture []byte
		file, _, err := c.Request.FormFile("receipt")
		if err == nil {
			picture, err = io.ReadAll(file)
			file.Close()
		}
		if c.Request.MultipartForm != nil {
			defer c.Request.MultipartForm.RemoveAll()
		}
		if err != nil && !errors.Is(err, http.ErrMissingFile) {
			storeJSON(c, nil, errors.New("عکس نرسید؛ شاید خیلی بزرگ است"))
			return
		}
		ref := c.Request.FormValue("ref")
		answer(c, func() (*model.StoreOrder, error) { return store.Paid(part[2], ref, picture) })
	default:
		c.String(http.StatusNotFound, "404 page not found")
	}
}

func answer(c *gin.Context, do func() (*model.StoreOrder, error)) {
	o, err := do()
	if err != nil {
		storeJSON(c, nil, err)
		return
	}
	storeJSON(c, store.Show(o, c.Request.Host), nil)
}

// storePage writes a page of the site. me is set for a customer's own page, which there
// is with or without a shop.
func storePage(cfg *service.StoreConfig, open bool, files string, me any, about string) []byte {
	view := store.View(cfg, "/")
	view["base"], view["open"], view["me"] = "/", open, me
	if !open {
		view["plans"] = []string{}
	}
	return ui.RenderStore(view, files, cfg.Lang, cfg.Name, about)
}

type namedURL struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// customerPage is what opening a subscription link in a browser shows: how much is left,
// the code to scan, and every config.
func (a *SUBController) customerPage(c *gin.Context, subId, host, subURL, jsonURL, clashURL string, links []string) {
	cfg, open := store.Site()
	me := gin.H{"id": subId, "sub": subURL, "links": links, "account": service.AccountOfSub(subId), "notice": a.subAnnounce, "support": a.subSupportUrl}
	var more []namedURL
	for _, x := range []namedURL{{"JSON", jsonURL}, {"Clash", clashURL}} {
		if x.URL != "" {
			more = append(more, x)
		}
	}
	mirrors, happ, _ := subExtras(subId, subURL)
	for _, m := range mirrors {
		more = append(more, namedURL{"", m})
	}
	var files []service.SharedFile
	for _, f := range a.subService.ConfigFiles(subId, host) {
		files = append(files, service.SharedFile{Label: f.Label, Name: f.Filename, Data: string(f.Content)})
	}
	me["more"], me["happ"], me["files"] = more, happ, files
	if a.subTitle != "" {
		me["title"] = a.subTitle
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Frame-Options", "DENY")
	c.Data(http.StatusOK, "text/html; charset=utf-8", storePage(cfg, open, a.subPath, me, ""))
}
