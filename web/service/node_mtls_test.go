package service

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/util/secure"
)

// The whole path over a real TLS listener: enrol, be let in with the certificate,
// be refused without it.
func TestHubMutualTLS(t *testing.T) {
	newInboundDB(t)
	svc := &NodeService{}
	hub := NodeHubIdentity()

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := svc.CheckHubCertificate(r.Header.Get("X-Hub-Name"), r.TLS); err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
		}
	}))
	srv.TLS = &tls.Config{}
	AcceptHubCertificates(srv.TLS)
	srv.StartTLS()
	defer srv.Close()
	call := func(client *http.Client) int {
		t.Helper()
		tr, _ := client.Transport.(*http.Transport)
		if tr == nil {
			tr = http.DefaultTransport.(*http.Transport).Clone()
			tr.DisableKeepAlives = true
		}
		if tr.TLSClientConfig == nil {
			tr.TLSClientConfig = &tls.Config{}
		}
		tr.TLSClientConfig.InsecureSkipVerify = true // the test server's own certificate
		client.Transport = tr
		req, _ := http.NewRequest(http.MethodPost, srv.URL, nil)
		req.Header.Set("X-Hub-Name", hub)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	node := &model.Node{Name: "n", BaseUrl: srv.URL, Token: "x"}
	csr, key := testCSR(t)
	if _, err := svc.EnrolHub(hub, csr, true); err == nil {
		t.Fatal("a hub that never asked was enrolled")
	}
	req, err := svc.UpsertPairingRequest(hub, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EnrolHub(hub, csr, true); err == nil {
		t.Fatal("a hub nobody approved was enrolled")
	}
	if err := svc.DecidePairing(req.Id, true); err != nil {
		t.Fatal(err)
	}
	if got := call(nodeHTTPClient(node)); got != http.StatusOK {
		t.Fatalf("an approved hub that has not enrolled got %d", got)
	}
	if _, err := svc.EnrolHub(hub, csr, false); err == nil {
		t.Fatal("enrolled over plain HTTP, which would lock the hub out")
	}
	cert, err := svc.EnrolHub(hub, csr, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EnrolHub(hub, csr, true); err == nil {
		t.Fatal("a second enrolment replaced the hub's certificate")
	}

	// A fresh listener config: the first one may have answered "nobody enrolled"
	// within its few seconds of memory.
	AcceptHubCertificates(srv.TLS)
	if got := call(nodeHTTPClient(node)); got != http.StatusForbidden {
		t.Fatalf("the token alone still acts as an enrolled hub: %d", got)
	}
	sealed, err := secure.Encrypt(string(key))
	if err != nil {
		t.Fatal(err)
	}
	node.MtlsCertPem, node.MtlsKeyPem = string(cert), sealed
	if got := call(nodeHTTPClient(node)); got != http.StatusOK {
		t.Fatalf("the hub's own certificate was refused: %d", got)
	}
	if err := svc.DeletePairing(req.Id); err != nil {
		t.Fatal(err)
	}
	var left int64
	database.GetDB().Model(&model.NodePairingRequest{}).Count(&left)
	if left != 0 {
		t.Fatal("removing the request did not clear the enrolment")
	}
}

func testCSR(t *testing.T) (csrPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "anything"}}, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

// A panel upgraded from before the fix holds a CA certificate without the CA flag.
func TestBrokenAuthorityIsReissuedWithTheSameKey(t *testing.T) {
	newInboundDB(t)
	settings := &SettingService{}
	kp, err := settings.MTLSGenerate()
	if err != nil {
		t.Fatal(err)
	}
	_, key, err := settings.mtlsAuthority()
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "old"}, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kp.CAcertPem = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := settings.MTLSSave(kp); err != nil {
		t.Fatal(err)
	}
	cert, sameKey, err := settings.mtlsAuthority()
	if err != nil {
		t.Fatal(err)
	}
	if !cert.IsCA || !cert.BasicConstraintsValid || !sameKey.Equal(key) {
		t.Errorf("isCA=%v, same key=%v", cert.IsCA, sameKey.Equal(key))
	}
}
