package service

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v2/logger"
	"github.com/mhsanaei/3x-ui/v2/util/common"
)

// MTLSKeyPair is the panel's own ECDSA P-256 keypair used for mTLS federation.
// The private key and the self-signed CA certificate are generated once per
// panel and persisted in the settings table; nodes pin the CA cert so the hub
// is provably itself on the wire.
type MTLSKeyPair struct {
	PrivatePem []byte `json:"privatePem"`
	CAcertPem  []byte `json:"caCertPem"`
	SubjectCN  string `json:"subjectCN"`
	CreatedAt  int64  `json:"createdAt"`
}

const mTLSStorageKey = "mTLSKeyPair"

// MTLSGenerate creates (or returns the existing) panel mTLS keypair. The key
// pair is generated once per panel and persisted. Regenerated only if absent.
func (s *SettingService) MTLSGenerate() (*MTLSKeyPair, error) {
	existing, err := s.MTLSLoad()
	if err == nil && existing != nil {
		return s.repairAuthority(existing)
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, common.NewError("generating mTLS private key: ", err.Error())
	}

	privDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, common.NewError("marshaling private key: ", err.Error())
	}
	privPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: privDER})

	hubCN := "uqui-hub"
	if name, _ := s.GetServerName(); strings.TrimSpace(name) != "" {
		hubCN = strings.TrimSpace(name)
	}

	caPEM, err := s.buildSelfSignedCert(priv, hubCN)
	if err != nil {
		return nil, err
	}

	kp := &MTLSKeyPair{
		PrivatePem: privPEM,
		CAcertPem:  caPEM,
		SubjectCN:  hubCN,
		CreatedAt:  time.Now().UnixMilli(),
	}
	if err := s.MTLSSave(kp); err != nil {
		return nil, err
	}
	logger.Info("mTLS keypair generated, subject CN:", hubCN)
	return kp, nil
}

// repairAuthority re-issues a stored CA certificate that is not one. Panels before
// this fix wrote it without the CA flag, so no certificate it signed could be
// verified; the key is kept and only the certificate around it is made again.
func (s *SettingService) repairAuthority(kp *MTLSKeyPair) (*MTLSKeyPair, error) {
	certBlock, _ := pem.Decode(kp.CAcertPem)
	keyBlock, _ := pem.Decode(kp.PrivatePem)
	if certBlock == nil || keyBlock == nil {
		return kp, nil
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil || (cert.BasicConstraintsValid && cert.IsCA) {
		return kp, nil
	}
	key, err := x509.ParseECPrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, common.NewError("parsing mTLS EC private key: ", err.Error())
	}
	if kp.CAcertPem, err = s.buildSelfSignedCert(key, kp.SubjectCN); err != nil {
		return nil, err
	}
	logger.Info("mTLS CA certificate re-issued: the stored one could not sign")
	return kp, s.MTLSSave(kp)
}

// MTLSSave persists the keypair.
func (s *SettingService) MTLSSave(kp *MTLSKeyPair) error {
	b, err := json.Marshal(kp)
	if err != nil {
		return err
	}
	return s.setString(mTLSStorageKey, string(b))
}

// MTLSLoad returns the persisted keypair, or nil when none has been generated.
func (s *SettingService) MTLSLoad() (*MTLSKeyPair, error) {
	val, err := s.getString(mTLSStorageKey)
	if err != nil {
		return nil, err
	}
	if val == "" {
		return nil, nil
	}
	var kp MTLSKeyPair
	if err := json.Unmarshal([]byte(val), &kp); err != nil {
		return nil, err
	}
	if len(kp.PrivatePem) == 0 || len(kp.CAcertPem) == 0 {
		return nil, nil
	}
	return &kp, nil
}

// MTLSCA returns the panel's self-signed CA certificate, generating the key
// pair on first use.
func (s *SettingService) MTLSCA() ([]byte, error) {
	kp, err := s.MTLSGenerate()
	if err != nil {
		return nil, err
	}
	return kp.CAcertPem, nil
}

// MTLSCertForHub returns the panel's CA cert and the subject CN it signs with.
func (s *SettingService) MTLSCertForHub() ([]byte, string, error) {
	kp, err := s.MTLSGenerate()
	if err != nil {
		return nil, "", err
	}
	return kp.CAcertPem, kp.SubjectCN, nil
}

// buildSelfSignedCert creates a 10-year self-signed CA cert for the panel.
func (s *SettingService) buildSelfSignedCert(priv *ecdsa.PrivateKey, subjectCN string) ([]byte, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		serial = big.NewInt(time.Now().UnixNano())
	}

	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   subjectCN,
			Organization: []string{"shahab"},
		},
		NotBefore:   time.Now().Add(-time.Hour),
		NotAfter:    time.Now().AddDate(10, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		IsCA:        true,
		// Without this the CA flag is not written into the certificate at all, and
		// nothing signed by it ever verifies.
		BasicConstraintsValid: true,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, common.NewError("building self-signed mTLS cert: ", err.Error())
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), nil
}

// signClientCSR issues a client certificate for the key in csrPEM, signed by this
// panel's CA. The subject is the name the panel knows the client by, never what
// the request claims.
func (s *SettingService) signClientCSR(csrPEM []byte, subjectCN string, ttl time.Duration) (certPEM []byte, fingerprint string, err error) {
	block, _ := pem.Decode(csrPEM)
	if block == nil {
		return nil, "", common.NewError("the certificate request is not PEM")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, "", common.NewError("parsing the certificate request: ", err.Error())
	}
	// Proof that the caller holds the key it asks a certificate for.
	if err := csr.CheckSignature(); err != nil {
		return nil, "", common.NewError("the certificate request is not signed by its own key: ", err.Error())
	}
	caCert, caKey, err := s.mtlsAuthority()
	if err != nil {
		return nil, "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, "", err
	}
	leaf, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: subjectCN, Organization: []string{"shahab"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(ttl),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}, caCert, csr.PublicKey, caKey)
	if err != nil {
		return nil, "", common.NewError("signing client cert: ", err.Error())
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf}), certFingerprint(leaf), nil
}

func (s *SettingService) mtlsAuthority() (*x509.Certificate, *ecdsa.PrivateKey, error) {
	kp, err := s.MTLSGenerate()
	if err != nil {
		return nil, nil, err
	}
	keyBlock, _ := pem.Decode(kp.PrivatePem)
	certBlock, _ := pem.Decode(kp.CAcertPem)
	if keyBlock == nil || certBlock == nil {
		return nil, nil, common.NewError("the stored mTLS key pair is not PEM")
	}
	key, err := x509.ParseECPrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, nil, common.NewError("parsing mTLS EC private key: ", err.Error())
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, nil, common.NewError("parsing mTLS CA cert: ", err.Error())
	}
	return cert, key, nil
}

// EnsureMtlsCertsInitialized verifies that an mTLS keypair exists and is ready
// to use. Called once at startup; if missing, it generates one. Idempotent:
// a second call returns the existing keypair without re-generating.
func (s *SettingService) EnsureMtlsCertsInitialized() error {
	_, err := s.MTLSGenerate()
	return err
}

// MTLSCertBundle returns the panel's CA cert(s), the exact byte blob a node's
// TLS client should load as its CA bundle when dialing the panel over mTLS.
func (s *SettingService) MTLSCertBundle() ([]byte, error) {
	ca, err := s.MTLSCA()
	if err != nil {
		return nil, err
	}
	return ca, nil
}
