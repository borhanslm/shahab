package shahab

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"time"
)

// secret derives everything the two ends need from their shared token.
type secret struct {
	master []byte
	auth   []byte
	// identity is the listener's TLS key. Both ends derive it, so the dialer knows
	// the exact public key to expect and nobody in between can stand in for it.
	identity *ecdsa.PrivateKey
}

func newSecret(token string) (*secret, error) {
	master, err := hex.DecodeString(token)
	if err != nil {
		return nil, err
	}
	s := &secret{master: master, auth: derive(master, "lane auth", 32)}
	for i := 0; ; i++ {
		// A candidate outside the curve's order is refused; that is a one in 2^32
		// chance, so the loop practically never runs twice.
		key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), derive(master, fmt.Sprintf("identity %d", i), 32))
		if err == nil {
			s.identity = key
			return s, nil
		}
		if i == 16 {
			return nil, err
		}
	}
}

func derive(master []byte, label string, n int) []byte {
	key, err := hkdf.Key(sha256.New, master, nil, "shahab/1 "+label, n)
	if err != nil {
		panic(err) // only for an absurd length
	}
	return key
}

func (s *secret) mac(label string, parts ...[]byte) []byte {
	h := hmac.New(sha256.New, s.auth)
	h.Write([]byte(label))
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}

// certificate is the listener's: a fresh one around the derived key every start.
func (s *secret) certificate(host string) (tls.Certificate, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: host},
		DNSNames:     []string{host},
		NotBefore:    now.AddDate(0, 0, -20),
		NotAfter:     now.AddDate(10, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &s.identity.PublicKey, s.identity)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: s.identity}, nil
}

// verifyPeer accepts exactly the derived identity and nothing else.
func (s *secret) verifyPeer(raw [][]byte, _ [][]*x509.Certificate) error {
	if len(raw) == 0 {
		return errors.New("the other end sent no certificate")
	}
	cert, err := x509.ParseCertificate(raw[0])
	if err != nil {
		return err
	}
	want, err := x509.MarshalPKIXPublicKey(&s.identity.PublicKey)
	if err != nil {
		return err
	}
	if !bytes.Equal(cert.RawSubjectPublicKeyInfo, want) {
		return errors.New("the other end does not hold this link's token")
	}
	return nil
}

// datagramAEAD is the cipher for one sender's packets. Every process start picks a
// new session id, so a counter that restarts at zero never repeats a nonce.
func (s *secret) datagramAEAD(role string, session []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(derive(s.master, "datagram "+role+" "+string(session), 16))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
