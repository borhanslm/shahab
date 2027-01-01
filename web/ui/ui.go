// Package ui is the panel's front-end: a small program of plain modules, embedded as
// it is, with nothing to build and nothing fetched from anywhere else.
package ui

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"html"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
)

//go:embed static
var embedded embed.FS

var files = source()

// live is set while the front-end itself is being worked on: the files then come from
// a folder, fresh every time.
var live = os.Getenv("SHAHAB_UI_DIR")

func source() fs.FS {
	if dir := os.Getenv("SHAHAB_UI_DIR"); dir != "" {
		return os.DirFS(dir)
	}
	sub, err := fs.Sub(embedded, "static")
	if err != nil {
		panic(err) // the folder is part of this package
	}
	return sub
}

// Digest changes when, and only when, a file of the front-end does.
func Digest() string {
	h := sha256.New()
	_ = fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, name)
		h.Write([]byte(name))
		h.Write(data)
		return err
	})
	return hex.EncodeToString(h.Sum(nil))[:10]
}

const shell = `<!doctype html>
<html lang="{LANG}" dir="{DIR}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="robots" content="noindex, nofollow">
<meta name="color-scheme" content="dark light">
<title>{TITLE}</title>
<link rel="icon" type="image/svg+xml" href="{ROOT}/logo.svg">
<link rel="stylesheet" href="{ROOT}/{CSS}.css">
{HEAD}</head>
<body>
<div id="app"></div>
<script type="application/json" id="boot">{BOOT}</script>
<script type="module" src="{ROOT}/{APP}.js"></script>
<noscript>JavaScript is off.</noscript>
</body>
</html>
`

// Page is one of the panel's pages.
type Page struct {
	Base    string // the panel's path, with slashes on both ends
	Files   string // where the files are served under, Base when empty
	Version string // changes with every build, so browsers never mix two versions
	App     string // the module to start
	Lang    string
	Title   string
	Boot    any    // what the page knows from the start
	CSS     string // the stylesheet, ui when empty
	About   string // what a link to the page says about it, for the public ones
}

// Render writes the page out.
func Render(p Page) []byte {
	boot, err := json.Marshal(p.Boot) // escapes < and >, so it cannot end the script
	if err != nil {
		boot = []byte("{}")
	}
	dir := "ltr"
	if strings.HasPrefix(p.Lang, "fa") || strings.HasPrefix(p.Lang, "ar") {
		dir = "rtl"
	}
	if p.Files == "" {
		p.Files = p.Base
	}
	root := p.Files + "ui/" + p.Version
	if p.CSS == "" {
		p.CSS = "ui"
	}
	head := ""
	if p.About != "" {
		head = `<meta name="description" content="` + html.EscapeString(p.About) + `">
<meta property="og:title" content="` + html.EscapeString(p.Title) + `">
<meta property="og:description" content="` + html.EscapeString(p.About) + `">
`
	}
	return []byte(strings.NewReplacer("{LANG}", html.EscapeString(p.Lang), "{DIR}", dir, "{TITLE}", html.EscapeString(p.Title),
		"{ROOT}", html.EscapeString(root), "{APP}", html.EscapeString(p.App), "{CSS}", html.EscapeString(p.CSS), "{HEAD}", head, "{BOOT}", string(boot)).Replace(shell))
}

// Serve answers for one file of the front-end. The version is part of the address, so
// what it returns may be kept for good.
func Serve(w http.ResponseWriter, r *http.Request, name string) {
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	data, err := fs.ReadFile(files, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	kind := mime.TypeByExtension(path.Ext(name))
	switch path.Ext(name) { // some systems map these wrongly, and modules are refused then
	case ".js":
		kind = "text/javascript; charset=utf-8"
	case ".css":
		kind = "text/css; charset=utf-8"
	case ".svg":
		kind = "image/svg+xml"
	case ".woff2":
		kind = "font/woff2"
	}
	w.Header().Set("Content-Type", kind)
	if live == "" {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	http.ServeContent(w, r, "", noTime, bytes.NewReader(data))
}
