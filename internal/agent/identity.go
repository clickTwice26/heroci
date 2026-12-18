package agent

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/agentapi"
	"github.com/clickTwice26/heroci/internal/pki"
)

// Identity is what agent.json holds.
type Identity struct {
	URL  string `json:"url"`  // the server's agents port, https://host:port
	Name string `json:"name"` // as added with hero agents add
}

// files in the identity directory
const (
	identityFile = "agent.json"
	keyFile      = "key.pem"
	certFile     = "cert.pem"
	caFile       = "ca.pem"
)

// Join spends a join token for the agent's first certificate, and writes
// the identity into dir. fingerprint is the server CA's, from
// `hero agents add`: the first contact trusts only a server with that CA.
func Join(ctx context.Context, dir, url, token, fingerprint string) (Identity, error) {
	name, _, ok := agentapi.SplitToken(token)
	if !ok {
		return Identity{}, errors.New("the token should look like <name>.<secret>, as hero agents add printed it")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Identity{}, err
	}
	key, err := pki.NewKey()
	if err != nil {
		return Identity{}, err
	}
	csr, err := pki.CertRequest(key, name)
	if err != nil {
		return Identity{}, err
	}
	client := &http.Client{Timeout: time.Minute, Transport: &http.Transport{TLSClientConfig: &tls.Config{
		MinVersion: tls.VersionTLS13,
		// The CA is not known yet: VerifyConnection pins it by
		// fingerprint and checks the chain itself, also on resumed sessions.
		InsecureSkipVerify: true, //nolint:gosec // verified in VerifyConnection
		VerifyConnection: func(cs tls.ConnectionState) error {
			raw := make([][]byte, len(cs.PeerCertificates))
			for i, c := range cs.PeerCertificates {
				raw[i] = c.Raw
			}
			_, err := pki.VerifyPinned(raw, fingerprint)
			return err
		},
	}}}
	var cert agentapi.Certificate
	if err := postJSON(ctx, client, strings.TrimSuffix(url, "/")+agentapi.JoinPath, agentapi.JoinRequest{Token: token, CSR: string(csr)}, &cert); err != nil {
		return Identity{}, fmt.Errorf("join %s: %w", url, err)
	}
	keyPEM, err := pki.EncodeKey(key)
	if err != nil {
		return Identity{}, err
	}
	id := Identity{URL: strings.TrimSuffix(url, "/"), Name: name}
	idJSON, _ := json.MarshalIndent(id, "", "  ")
	for _, f := range []struct {
		name string
		data []byte
		perm os.FileMode
	}{
		{keyFile, keyPEM, 0o600}, {caFile, []byte(cert.CA), 0o644},
		{certFile, []byte(cert.Cert), 0o644}, {identityFile, idJSON, 0o644},
	} {
		if err := pki.WriteFile(filepath.Join(dir, f.name), f.data, f.perm); err != nil {
			return Identity{}, err
		}
	}
	return id, nil
}

// credentials is a loaded identity, ready to connect.
type credentials struct {
	Identity
	dir    string
	key    []byte
	cert   tls.Certificate
	leaf   *x509.Certificate
	caPool *x509.CertPool
}

func loadCredentials(dir string) (*credentials, error) {
	data, err := os.ReadFile(filepath.Join(dir, identityFile)) //nolint:gosec // the agent's own directory
	if err != nil {
		return nil, fmt.Errorf("not joined yet (hero agent join): %w", err)
	}
	c := &credentials{dir: dir}
	if err := json.Unmarshal(data, &c.Identity); err != nil {
		return nil, fmt.Errorf("%s: %w", identityFile, err)
	}
	caPEM, err := os.ReadFile(filepath.Join(dir, caFile)) //nolint:gosec // the agent's own directory
	if err != nil {
		return nil, err
	}
	c.caPool = x509.NewCertPool()
	if !c.caPool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("ca.pem holds no certificate")
	}
	if c.key, err = os.ReadFile(filepath.Join(dir, keyFile)); err != nil { //nolint:gosec // the agent's own directory
		return nil, err
	}
	certPEM, err := os.ReadFile(filepath.Join(dir, certFile)) //nolint:gosec // the agent's own directory
	if err != nil {
		return nil, err
	}
	return c, c.useCert(certPEM)
}

func (c *credentials) useCert(certPEM []byte) error {
	cert, err := tls.X509KeyPair(certPEM, c.key)
	if err != nil {
		return err
	}
	c.leaf, err = x509.ParseCertificate(cert.Certificate[0])
	c.cert = cert
	return err
}

// client makes an HTTPS client that shows the current certificate and
// trusts only the server's CA.
func (c *credentials) client() *http.Client {
	return &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
		MinVersion: tls.VersionTLS13,
		RootCAs:    c.caPool,
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return &c.cert, nil
		},
	}}}
}

// renewIfDue replaces the certificate once half its life has passed.
func (c *credentials) renewIfDue(ctx context.Context, client *http.Client, now time.Time) error {
	if now.Before(c.leaf.NotBefore.Add(agentapi.RenewAfter)) {
		return nil
	}
	key, err := pki.ParseKey(c.key)
	if err != nil {
		return err
	}
	csr, err := pki.CertRequest(key, c.Name)
	if err != nil {
		return err
	}
	var cert agentapi.Certificate
	if err := postJSON(ctx, client, c.URL+agentapi.RenewPath, agentapi.RenewRequest{CSR: string(csr)}, &cert); err != nil {
		return fmt.Errorf("renew certificate: %w", err)
	}
	if err := pki.WriteFile(filepath.Join(c.dir, certFile), []byte(cert.Cert), 0o644); err != nil {
		return err
	}
	return c.useCert([]byte(cert.Cert))
}

func postJSON(ctx context.Context, client *http.Client, url string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
