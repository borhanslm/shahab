package ui

import (
	"io/fs"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// A module that imports a file or a name that is not there fails only in the browser,
// and takes the whole panel with it.
func TestModulesFindEachOther(t *testing.T) {
	imports := regexp.MustCompile(`import\s*(?:\{([^}]*)\}\s*from\s*)?(?:\*\s*as\s*\w+\s*from\s*)?['"]\./([^'"]+)['"]`)
	exports := regexp.MustCompile(`export\s+(?:async\s+)?(?:const|let|function|class)\s+(\w+)`)
	lists := regexp.MustCompile(`export\s*\{([^}]*)\}`)
	names := map[string]map[string]bool{}
	sources := map[string]string{}
	err := fs.WalkDir(files, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return err
		}
		raw, err := fs.ReadFile(files, p)
		if err != nil {
			return err
		}
		sources[p] = string(raw)
		names[p] = map[string]bool{}
		for _, m := range exports.FindAllStringSubmatch(sources[p], -1) {
			names[p][m[1]] = true
		}
		for _, m := range lists.FindAllStringSubmatch(sources[p], -1) {
			for _, n := range strings.Split(m[1], ",") {
				parts := strings.Fields(n)
				if len(parts) > 0 {
					names[p][parts[len(parts)-1]] = true
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for p, src := range sources {
		for _, m := range imports.FindAllStringSubmatch(src, -1) {
			have, ok := names[m[2]]
			if !ok {
				t.Errorf("%s imports %s, which does not exist", p, m[2])
				continue
			}
			for _, n := range strings.Split(m[1], ",") {
				if parts := strings.Fields(n); len(parts) > 0 && !have[parts[0]] {
					t.Errorf("%s imports %s from %s, which does not export it", p, parts[0], m[2])
				}
			}
		}
	}
}

func TestBootCannotEndItsScript(t *testing.T) {
	out := string(Render(Page{Base: "/", Version: "1", App: "app", Lang: "fa", Title: "<x>", Boot: map[string]string{"a": "</script><b>"}}))
	if strings.Contains(out, "</script><b>") || strings.Contains(out, "<title><x>") || !strings.Contains(out, `dir="rtl"`) {
		t.Error(out)
	}
}

func TestServeStaysInside(t *testing.T) {
	for name, want := range map[string]int{"ui.css": 200, "../ui.go": 404, "nothing": 404} {
		w := httptest.NewRecorder()
		Serve(w, httptest.NewRequest("GET", "/", nil), name)
		if w.Code != want {
			t.Errorf("%s: %d, want %d", name, w.Code, want)
		}
	}
}
