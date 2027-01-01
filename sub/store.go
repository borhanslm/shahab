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
		c.JSON(status, gin.H{"success": false, "msg": err.Error(), "signIn": errors.Is(err, service.ErrSignIn)})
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
	case read && (path == "" || path == "track" || path == "me" || len(part) == 2 && part[0] == "o"):
		c.Header("Cache-Control", "no-store")
		c.Data(http.StatusOK, "text/html; charset=utf-8", storePage(cfg, on, "/", nil, customer(c), cfg.Intro))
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
		answer(c, func() (*model.StoreOrder, error) { return store.Place(req, customer(c), customerIP(c)) })
	case c.Request.Method == http.MethodPost && len(part) == 2 && part[0] == "shop":
		signIn(c, part[1])
	case read && path == "shop/me":
		who := customer(c)
		if who == nil {
			storeJSON(c, nil, service.ErrSignIn)
			return
		}
		storeJSON(c, store.Page(who), nil)
	case read && len(part) == 4 && part[0] == "shop" && part[1] == "me" && part[2] == "config":
		who := customer(c)
		if who == nil {
			storeJSON(c, nil, service.ErrSignIn)
			return
		}
		v, err := store.Config(who, part[3], c.Request.Host)
		storeJSON(c, v, err)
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

const customerCookie = "shop"

// customer is who a request comes from, when they are signed in.
func customer(c *gin.Context) *model.StoreCustomer {
	secret, err := c.Cookie(customerCookie)
	if err != nil {
		return nil
	}
	return store.Who(secret)
}

func setCustomer(c *gin.Context, secret string, seconds int) {
	https := c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https")
	http.SetCookie(c.Writer, &http.Cookie{Name: customerCookie, Value: secret, Path: "/", MaxAge: seconds, HttpOnly: true, Secure: https, SameSite: http.SameSiteLaxMode})
}

// signIn answers for everything about a customer's own account. Each takes a JSON
// document, which another site's form cannot send.
func signIn(c *gin.Context, what string) {
	var in struct{ Phone, Code, Name, Link string }
	if !strings.HasPrefix(c.ContentType(), "application/json") || json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)).Decode(&in) != nil {
		storeJSON(c, nil, errors.New("درخواست درست نرسید؛ دوباره امتحان کن"))
		return
	}
	switch what {
	case "code":
		storeJSON(c, nil, store.SendLogin(c.Request.Context(), in.Phone, customerIP(c)))
		return
	case "login":
		secret, who, err := store.Verify(in.Phone, in.Code, in.Name)
		if err != nil {
			storeJSON(c, nil, err)
			return
		}
		setCustomer(c, secret, 90*24*3600)
		storeJSON(c, gin.H{"phone": who.Phone, "name": who.Name}, nil)
		return
	}
	who := customer(c)
	if who == nil {
		storeJSON(c, nil, service.ErrSignIn)
		return
	}
	switch what {
	case "logout":
		secret, _ := c.Cookie(customerCookie)
		store.SignOut(secret)
		setCustomer(c, "", -1)
		storeJSON(c, nil, nil)
	case "name":
		storeJSON(c, nil, store.Rename(who, in.Name))
	case "add":
		storeJSON(c, nil, store.Add(who, in.Link))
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
func storePage(cfg *service.StoreConfig, open bool, files string, me any, who *model.StoreCustomer, about string) []byte {
	view := store.View(cfg, "/")
	view["base"], view["open"], view["me"] = "/", open, me
	if !open {
		view["plans"] = []string{}
	}
	if who != nil {
		view["who"] = gin.H{"phone": who.Phone, "name": who.Name}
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
	me["more"], me["happ"], me["files"], me["logins"] = more, happ, files, a.subService.logins(subId, host)
	if a.subTitle != "" {
		me["title"] = a.subTitle
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Frame-Options", "DENY")
	c.Data(http.StatusOK, "text/html; charset=utf-8", storePage(cfg, open, a.subPath, me, customer(c), ""))
}
