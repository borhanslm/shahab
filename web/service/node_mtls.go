package service

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/logger"
	"github.com/mhsanaei/3x-ui/v2/util/common"
	"github.com/mhsanaei/3x-ui/v2/util/secure"
)

// Mutual TLS between a hub and a node.
//
// A node token alone lets whoever holds it act as the hub: the hub's name is
// only a header. Once a node has approved a hub, the hub enrols: it makes its own
// key, the node signs a certificate for it, and from then on the node refuses that
// hub's writes on any connection that does not present the certificate. It needs
// the node to serve HTTPS itself; over plain HTTP, or behind a proxy that ends the
// TLS, nothing is enrolled and the token and approval stay the whole gate.

const hubCertTTL = 5 * 365 * 24 * time.Hour

func certFingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

func (s *NodeService) pairingRow(hubName string) (*model.NodePairingRequest, error) {
	var req model.NodePairingRequest
	name := strings.ToLower(strings.TrimSpace(hubName))
	if name == "" {
		return nil, common.NewError("the hub's name is required")
	}
	if err := database.GetDB().Where("hub_name = ?", name).First(&req).Error; err != nil {
		return nil, common.NewError("hub ", name, " has no connection request on this node")
	}
	return &req, nil
}

// EnrolHub signs an approved hub's certificate request, once. overTLS says whether
// the request itself came over TLS: a certificate could never be presented
// otherwise, and enrolling would lock the hub out.
func (s *NodeService) EnrolHub(hubName string, csr []byte, overTLS bool) ([]byte, error) {
	if !overTLS {
		return nil, common.NewError("this node does not serve HTTPS itself, so mutual TLS cannot be used")
	}
	req, err := s.pairingRow(hubName)
	if err != nil {
		return nil, err
	}
	if req.Status != PairingApproved {
		return nil, common.NewError("hub ", req.HubName, " has not been approved by this node's operator")
	}
	if req.MtlsFingerprint != "" {
		return nil, common.NewError("hub ", req.HubName, " is already enrolled; remove its connection request on this node to enrol it again")
	}
	certPEM, fingerprint, err := (&SettingService{}).signClientCSR(csr, req.HubName, hubCertTTL)
	if err != nil {
		return nil, err
	}
	// Conditional, so two requests racing for the one enrolment cannot both win.
	res := database.GetDB().Model(&model.NodePairingRequest{}).
		Where("id = ? AND mtls_fingerprint = ''", req.Id).Update("mtls_fingerprint", fingerprint)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected != 1 {
		return nil, common.NewError("hub ", req.HubName, " is already enrolled")
	}
	logger.Info("hub", req.HubName, "enrolled for mutual TLS")
	return certPEM, nil
}

// CheckHubCertificate refuses a hub that enrolled and does not show its
// certificate. A hub that never enrolled is let through on its approval.
func (s *NodeService) CheckHubCertificate(hubName string, state *tls.ConnectionState) error {
	req, err := s.pairingRow(hubName)
	if err != nil {
		return err
	}
	if req.MtlsFingerprint == "" {
		return nil
	}
	if state != nil && len(state.VerifiedChains) > 0 &&
		certFingerprint(state.PeerCertificates[0].Raw) == req.MtlsFingerprint {
		return nil
	}
	return common.NewError("hub ", req.HubName, " must present the certificate this node issued to it")
}

func (s *NodeService) anyHubEnrolled() bool {
	var n int64
	database.GetDB().Model(&model.NodePairingRequest{}).Where("mtls_fingerprint <> ''").Count(&n)
	return n > 0
}

// AcceptHubCertificates makes the panel's TLS listener ask for a client
// certificate, but only while a hub is enrolled: nobody else is ever asked. It is
// decided per handshake, so enrolling needs no restart.
func AcceptHubCertificates(base *tls.Config) {
	var (
		mu      sync.Mutex
		checked time.Time
		asking  *tls.Config
	)
	base.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(checked) < 5*time.Second {
			return asking, nil
		}
		checked = time.Now()
		if !(&NodeService{}).anyHubEnrolled() {
			asking = nil
			return nil, nil
		}
		if asking == nil {
			ca, _, err := (&SettingService{}).mtlsAuthority()
			if err != nil {
				logger.Warning("mTLS: hub certificates cannot be checked:", err)
				return nil, nil
			}
			pool := x509.NewCertPool()
			pool.AddCert(ca)
			asking = base.Clone()
			asking.GetConfigForClient = nil
			asking.ClientCAs = pool
			asking.ClientAuth = tls.VerifyClientCertIfGiven
		}
		return asking, nil
	}
}

// EnsureHubEnrolled is the hub's half: with an approved node on HTTPS and no
// certificate yet, make a key, have the node sign it and keep both.
func (s *NodeService) EnsureHubEnrolled(n *model.Node) {
	if n.MtlsCertPem != "" || !n.PairingApproved {
		return
	}
	if u, err := url.Parse(n.BaseUrl); err != nil || u.Scheme != "https" {
		return
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: NodeHubIdentity()},
	}, key)
	if err != nil {
		return
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return
	}
	sealed, err := secure.Encrypt(string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})))
	if err != nil {
		logger.Warning("mTLS: the hub key could not be sealed:", err)
		return
	}
	var certPEM string
	err = nodeAPIRoundTrip(n, http.MethodPost, "/panel/node/mtls/sign", map[string]string{
		"hubName": NodeHubIdentity(),
		"csr":     string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csr})),
	}, &certPEM)
	if err != nil {
		// An older node, one behind a proxy, or one that enrolled us before. The
		// token and the approval still carry the connection.
		logger.Debug("mTLS: node", n.Name, "did not enrol this hub:", err)
		return
	}
	if err := database.GetDB().Model(&model.Node{}).Where("id = ?", n.Id).
		Updates(map[string]any{"mtls_cert_pem": certPEM, "mtls_key_pem": sealed}).Error; err != nil {
		logger.Error("mTLS: node", n.Name, "enrolled this hub but the certificate could not be stored:", err)
		return
	}
	n.MtlsCertPem, n.MtlsKeyPem = certPEM, sealed
}

// nodeHTTPClient is the client every call to a node goes through: it presents the
// node's own certificate for this hub once there is one.
func nodeHTTPClient(n *model.Node) *http.Client {
	client := &http.Client{Timeout: nodePollTimeout}
	if n.MtlsCertPem == "" {
		return client
	}
	pair, err := tls.X509KeyPair([]byte(n.MtlsCertPem), []byte(secure.Decrypt(n.MtlsKeyPem)))
	if err != nil {
		logger.Warning("mTLS: the stored certificate for node", n.Name, "cannot be used:", err)
		return client
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// One short call per client: a kept-alive connection would only leak.
	transport.DisableKeepAlives = true
	transport.TLSClientConfig = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	client.Transport = transport
	return client
}
