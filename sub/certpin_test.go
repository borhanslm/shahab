package sub

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
)

func TestSelfSignedCertificateIsNamedInTheLink(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(1)}, &x509.Certificate{SerialNumber: big.NewInt(1)}, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	want := hex.EncodeToString(sum[:])
	text := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	var lines []any
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		lines = append(lines, l)
	}
	for _, cert := range []any{lines, text} {
		tls := map[string]any{"certificates": []any{map[string]any{"certificate": cert}}, "settings": map[string]any{"allowInsecure": true}}
		params := map[string]string{}
		applyFixedTLSParams(map[string]any{"tlsSettings": tls}, params)
		if params["pcs"] != want || params["allow_insecure"] != "1" {
			t.Errorf("params: %v", params)
		}
		tls["settings"] = map[string]any{}
		params = map[string]string{}
		if applyFixedTLSParams(map[string]any{"tlsSettings": tls}, params); len(params) != 0 {
			t.Errorf("a real certificate is pinned: %v", params)
		}
	}
	if certPin(map[string]any{"certificates": []any{map[string]any{"certificate": "no"}}}) != "" || certPin(nil) != "" {
		t.Error("something that is no certificate was pinned")
	}
}
