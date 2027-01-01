package ui

import "github.com/mhsanaei/3x-ui/v2/config"

// RenderStore writes the shop website's page, and a customer's own page which looks the
// same. files is the path the front-end is served under.
func RenderStore(view map[string]any, files, lang, name, about string) []byte {
	code := "fa-IR"
	if lang == "en" {
		code = "en-US"
	}
	view["lang"], view["brand"] = code, name
	return Render(Page{Files: files, Version: config.GetAssetVersion(), App: "shop", Lang: code, Title: name, About: about, CSS: "shop", Boot: view})
}
