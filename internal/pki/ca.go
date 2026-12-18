package pki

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
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// AgentPrefix starts the common name of every agent certificate.
const AgentPrefix = "agent:"

// caLifetime is long: rotating the CA means joining every agent again.
const caLifetime = 10 * 365 * 24 * time.Hour

// CA signs certificates.
type CA struct {
	Cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

// LoadOrCreateCA reads the CA from dir (ca.pem, ca-key.pem), creating it
// the first time.
func LoadOrCreateCA(dir string) (*CA, error) {
	certFile, keyFile := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "ca-key.pem")
	certPEM, err := os.ReadFile(certFile) //nolint:gosec // path inside the data dir
	if errors.Is(err, os.ErrNotExist) {
		return createCA(dir, certFile, keyFile)
	}
	if err != nil {
		return nil, fmt.Errorf("read CA: %w", err)
	}
	keyPEM, err := os.ReadFile(keyFile) //nolint:gosec // path inside the data dir
	if err != nil {
		return nil, fmt.Errorf("read CA key: %w", err)
	}
	cert, err := ParseCert(certPEM)
	if err != nil {
		return nil, err
	}
	key, err := ParseKey(keyPEM)
	if err != nil {
		return nil, err
	}
	return &CA{Cert: cert, key: key}, nil
}

func createCA(dir, certFile, keyFile string) (*CA, error) {
	key, err := NewKey()
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial(),
		Subject:               pkix.Name{CommonName: "heroci agents CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(caLifetime),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("create CA: %w", err)
	}
	cert, _ := x509.ParseCertificate(der)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// The key first: a CA cert without its key would be useless.
	keyPEM, err := EncodeKey(key)
	if err != nil {
		return nil, err
	}
	if err := WriteFile(keyFile, keyPEM, 0o600); err != nil {
		return nil, err
	}
	if err := WriteFile(certFile, EncodeCert(der), 0o644); err != nil {
		return nil, err
	}
	return &CA{Cert: cert, key: key}, nil
}

// Fingerprint identifies the CA: "sha256:" and the hex hash of its
// certificate. An agent checks it when it joins.
func (ca *CA) Fingerprint() string { return Fingerprint(ca.Cert) }

// Fingerprint of any certificate, as CA.Fingerprint.
func Fingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// VerifyPinned checks a server's certificate chain against a CA
// fingerprint, for the first contact when the CA itself is not known
// yet. rawCerts is the chain the server sent: its certificate, then the
// CA. It returns the CA.
func VerifyPinned(rawCerts [][]byte, fingerprint string) (*x509.Certificate, error) {
	if len(rawCerts) < 2 {
		return nil, errors.New("the server did not send its CA")
	}
	ca, err := x509.ParseCertificate(rawCerts[len(rawCerts)-1])
	if err != nil {
		return nil, err
	}
	if Fingerprint(ca) != fingerprint {
		return nil, fmt.Errorf("the server's CA is %s, not %s: is this the right server?", Fingerprint(ca), fingerprint)
	}
	leaf, err := x509.ParseCertificate(rawCerts[0])
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool}); err != nil {
		return nil, fmt.Errorf("server certificate: %w", err)
	}
	return ca, nil
}

// Pool holds just the CA, for verifying the other side.
func (ca *CA) Pool() *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(ca.Cert)
	return pool
}

// PEM is the CA certificate, for agents.
func (ca *CA) PEM() []byte { return EncodeCert(ca.Cert.Raw) }

// ServerCert makes the controller's TLS certificate for hosts (names or
// IP addresses), valid for ttl.
func (ca *CA) ServerCert(hosts []string, ttl time.Duration) (tls.Certificate, error) {
	key, err := NewKey()
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := ca.leaf("heroci controller", ttl, x509.ExtKeyUsageServerAuth)
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Cert, &key.PublicKey, ca.key)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("create server certificate: %w", err)
	}
	// The CA goes with the certificate, so an agent that joins can check
	// the CA's fingerprint before it trusts anything.
	return tls.Certificate{Certificate: [][]byte{der, ca.Cert.Raw}, PrivateKey: key}, nil
}

// SignAgent signs an agent's certificate request. The certificate's
// common name is AgentPrefix+name, whatever the request asked for.
func (ca *CA) SignAgent(csrPEM []byte, name string, ttl time.Duration) (*x509.Certificate, []byte, error) {
	block, _ := pem.Decode(csrPEM)
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		return nil, nil, errors.New("not a PEM certificate request")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("parse certificate request: %w", err)
	}
	if err := csr.CheckSignature(); err != nil {
		return nil, nil, fmt.Errorf("certificate request signature: %w", err)
	}
	tmpl := ca.leaf(AgentPrefix+name, ttl, x509.ExtKeyUsageClientAuth)
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Cert, csr.PublicKey, ca.key)
	if err != nil {
		return nil, nil, fmt.Errorf("sign agent certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	return cert, EncodeCert(der), err
}

func (ca *CA) leaf(cn string, ttl time.Duration, usage x509.ExtKeyUsage) *x509.Certificate {
	return &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-5 * time.Minute), // small clock differences
		NotAfter:     time.Now().Add(ttl),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{usage},
	}
}

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	return n
}

// NewKey makes a P-256 private key.
func NewKey() (*ecdsa.PrivateKey, error) {
	return ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
}
