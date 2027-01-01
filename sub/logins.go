package sub

import (
	"encoding/json"

	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/web/service"
)

// loginNames are the protocols a customer signs in to with a name and a password.
var loginNames = map[model.Protocol]string{model.OPENVPN: "OpenVPN", model.L2TP: "L2TP", model.PPTP: "PPTP", model.OPENCONNECT: "OpenConnect",
	model.SSTP: "SSTP", model.IKEV2: "IKEv2", model.SSH: "SSH"}

// logins are the names and passwords behind a subscription.
func (s *SubService) logins(subId, host string) []service.SharedLogin {
	inbounds, err := s.getInboundsBySubId(subId)
	if err != nil {
		return nil
	}
	var out []service.SharedLogin
	for _, in := range inbounds {
		name := loginNames[in.Protocol]
		if name == "" {
			continue
		}
		clients, err := s.inboundService.GetClients(in)
		if err != nil {
			continue
		}
		var extra struct {
			IpsecEnable bool   `json:"ipsecEnable"`
			IpsecPsk    string `json:"ipsecPsk"`
			AuthMode    string `json:"authMode"`
			Psk         string `json:"psk"`
		}
		_ = json.Unmarshal([]byte(in.Settings), &extra)
		for _, c := range clients {
			if !c.Enable || c.SubID != subId || c.Password == "" {
				continue
			}
			l := service.SharedLogin{Protocol: string(in.Protocol), Label: name + labelSuffix(in.Remark), Host: host, Port: in.Port, User: c.ID, Password: c.Password}
			if l.User == "" {
				l.User = c.Email
			}
			if shared := linkShareHost(in); shared != "" {
				l.Host = shared
			}
			switch in.Protocol {
			case model.L2TP, model.PPTP, model.IKEV2: // always on the same port
				l.Port = 0
			}
			if in.Protocol == model.L2TP && extra.IpsecEnable {
				l.Secret = extra.IpsecPsk
			}
			if in.Protocol == model.IKEV2 && extra.AuthMode == "psk" {
				l.Secret = extra.Psk
			}
			out = append(out, l)
		}
	}
	return out
}
