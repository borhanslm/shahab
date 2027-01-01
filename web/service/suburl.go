package service

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

// Where a customer's subscription link points.
//
// The panel and the Telegram bot each built this address by themselves and did not
// agree: the panel took whatever address the operator happened to open it on, a
// private one included, and the bot fell back to the machine's own host name, which
// resolves nowhere. Both ask here now.

// SubShareHost, when set, names the address customers reach this panel through (the
// Iran end of a tunnel) and the port the subscription server is forwarded on there.
// Port 0 means the subscription server's own.
var SubShareHost func() (host string, port int)

// SharedFile is a config handed over as a file: OpenVPN, WireGuard and the like.
type SharedFile struct {
	Label string `json:"label"`
	Name  string `json:"name"`
	Data  string `json:"data"`
}

// ShareLinks gives the configs behind a subscription. The package that writes them
// sets it, since it is built on top of this one.
var ShareLinks func(subId, host string) ([]string, []SharedFile)

// SharedLogin is a config with no link and no file that says it all: the customer types
// these in, or is asked for them.
type SharedLogin struct {
	Protocol string `json:"protocol"`
	Label    string `json:"label"`
	Host     string `json:"host"`
	Port     int    `json:"port"` // 0 when the program asks for none
	User     string `json:"user"`
	Password string `json:"password"`
	Secret   string `json:"secret,omitempty"` // the key shared by everybody, IPsec's
}

// ShareLogins gives those behind a subscription; see ShareLinks.
var ShareLogins func(subId, host string) []SharedLogin

var publicIPv4 struct {
	sync.Mutex
	ip      string
	checked time.Time
}

// cachedPublicIPv4 is this server's public address, or "" when it cannot be found.
// A failed lookup is remembered briefly, so an offline box does not wait for every
// lookup service on every link.
func cachedPublicIPv4() string {
	publicIPv4.Lock()
	defer publicIPv4.Unlock()
	keep := time.Hour
	if publicIPv4.ip == "" {
		keep = time.Minute
	}
	if time.Since(publicIPv4.checked) < keep {
		return publicIPv4.ip
	}
	publicIPv4.checked = time.Now()
	publicIPv4.ip = ""
	if ip := net.ParseIP(strings.TrimSpace(GetServerIPv4())); ip != nil {
		publicIPv4.ip = ip.String()
	}
	return publicIPv4.ip
}

// reachableHost reports whether a host could be reached by a customer: a name, or an
// address that is not private to this machine or its network.
func reachableHost(host string) bool {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" || strings.EqualFold(host, "localhost") {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return true
	}
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast())
}

// SubBase is the scheme, host and port subscription links start with. requestHost is
// the host the panel was opened on, or "" when there is no request (the bot).
//
// In order: the operator's own subscription domain, the tunnel customers come in
// through, the address the panel was opened on, the panel's domain, and this
// server's public address. A private address is used only when nothing else is known.
func (s *SettingService) SubBase(requestHost string) string {
	port, _ := s.GetSubPort()
	keyFile, _ := s.GetSubKeyFile()
	certFile, _ := s.GetSubCertFile()
	scheme, standard := "http", 80
	if keyFile != "" && certFile != "" {
		scheme, standard = "https", 443
	}

	host, _ := s.GetSubDomain()
	if host == "" && SubShareHost != nil {
		if h, p := SubShareHost(); h != "" {
			host = h
			if p > 0 {
				port = p
			}
		}
	}
	if host == "" {
		opened := ""
		if requestHost != "" {
			opened = extractHostname(requestHost)
		}
		webDomain, _ := s.GetWebDomain()
		switch {
		case reachableHost(opened):
			host = opened
		case webDomain != "":
			host = webDomain
		default:
			if host = cachedPublicIPv4(); host == "" {
				host = opened
			}
		}
	}
	if host == "" {
		host = "localhost"
	}
	if port == standard {
		return fmt.Sprintf("%s://%s", scheme, host)
	}
	return fmt.Sprintf("%s://%s:%d", scheme, host, port)
}

// subLink joins a configured or computed base with one subscription id.
func subLink(configured, base, path, subId string) string {
	if configured != "" {
		return strings.TrimSuffix(configured, "/") + "/" + subId
	}
	return base + "/" + strings.Trim(path, "/") + "/" + subId
}

// SubURL is the whole address of one subscription, or "" when they are switched off.
func (s *SettingService) SubURL(requestHost, subId string) string {
	on, err := s.GetSubEnable()
	if err != nil || !on || subId == "" {
		return ""
	}
	configured, _ := s.GetSubURI()
	path, _ := s.GetSubPath()
	return subLink(configured, s.SubBase(requestHost), path, subId)
}
