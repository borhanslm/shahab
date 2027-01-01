package service

import (
	"testing"
	"time"
)

func TestSubBase(t *testing.T) {
	newInboundDB(t)
	s := &SettingService{}
	publicIPv4.ip, publicIPv4.checked = "203.0.113.7", time.Now()
	t.Cleanup(func() { publicIPv4.ip, publicIPv4.checked = "", time.Time{}; SubShareHost = nil })

	check := func(name, requestHost, want string) {
		t.Helper()
		if got := s.SubBase(requestHost); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	check("the address the panel was opened on", "198.51.100.4:2053", "http://198.51.100.4:2097")
	check("the bot has no request", "", "http://203.0.113.7:2097")
	check("opened over the local network", "192.168.1.4:2053", "http://203.0.113.7:2097")
	check("opened through an ssh tunnel", "127.0.0.1:2053", "http://203.0.113.7:2097")
	check("opened on a name", "panel.example.com", "http://panel.example.com:2097")

	SubShareHost = func() (string, int) { return "iran.example.com", 2083 }
	check("behind a tunnel", "198.51.100.4:2053", "http://iran.example.com:2083")
	s.setString("subDomain", "sub.example.com")
	s.setString("subPort", "443")
	s.setString("subCertFile", "/c.pem")
	s.setString("subKeyFile", "/k.pem")
	check("the operator's own domain wins", "198.51.100.4:2053", "https://sub.example.com")

	if got := subLink("", "http://h:1", "/sub/", "id"); got != "http://h:1/sub/id" {
		t.Error(got)
	}
	if got := subLink("https://x/y/", "http://h:1", "/sub/", "id"); got != "https://x/y/id" {
		t.Error(got)
	}
}
