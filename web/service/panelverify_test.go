package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyPanelDownload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vpn-ui")
	if err := os.WriteFile(path, []byte("released bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	good, err := fileSHA256(path)
	if err != nil {
		t.Fatal(err)
	}
	published := good + "  vpn-ui-amd64\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/vpn-ui.sha256" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(published))
	}))
	defer srv.Close()

	if err := verifyPanelDownload(context.Background(), path, srv.URL+"/vpn-ui"); err != nil {
		t.Errorf("the released file was refused: %v", err)
	}
	published = strings.Repeat("0", 64)
	if verifyPanelDownload(context.Background(), path, srv.URL+"/vpn-ui") == nil {
		t.Error("a file that does not match its digest was accepted")
	}
	published = "<html>captive portal</html>"
	if verifyPanelDownload(context.Background(), path, srv.URL+"/vpn-ui") == nil {
		t.Error("a page that holds no digest was accepted")
	}
	if verifyPanelDownload(context.Background(), path, srv.URL+"/other") == nil {
		t.Error("a file with no published digest was accepted")
	}
}
