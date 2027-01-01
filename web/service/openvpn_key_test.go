package service

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestTlsCryptKeyHasTheFormOpenVPNReads(t *testing.T) {
	s := &InboundService{}
	_, _, _, _, made := s.presetOpenVPNCerts()
	old := base64.StdEncoding.EncodeToString(make([]byte, 256))
	for name, key := range map[string]string{"made now": made, "made by an earlier version": old} {
		lines := strings.Split(strings.TrimSpace(staticKey(key)), "\n")
		if len(lines) != 3+1+16+1 || lines[3] != "-----BEGIN OpenVPN Static key V1-----" || len(lines[4]) != 32 || lines[20] != "-----END OpenVPN Static key V1-----" {
			t.Errorf("%s: %d lines: %q", name, len(lines), lines)
		}
	}
	if staticKey(made) != made || staticKey("") != "" {
		t.Error("a key in the right form was changed")
	}
}
