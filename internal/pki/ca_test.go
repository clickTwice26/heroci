package pki

import (
	"crypto/tls"
	"io"
	"net"
	"testing"
	"time"
)

func TestCAPersists(t *testing.T) {
	dir := t.TempDir()
	ca, err := LoadOrCreateCA(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, err := LoadOrCreateCA(dir)
	if err != nil || again.Fingerprint() != ca.Fingerprint() {
		t.Errorf("reloaded CA differs: %v", err)
	}
}

// TestMutualTLS: an agent certificate signed by the CA can talk to a
// server certificate signed by it, and both sides see who the other is.
func TestMutualTLS(t *testing.T) {
	ca, err := LoadOrCreateCA(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	serverCert, err := ca.ServerCert([]string{"127.0.0.1"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := NewKey()
	csr, _ := CertRequest(key, "ignored")
	agentCert, certPEM, err := ca.SignAgent(csr, "build-1", time.Hour)
	if err != nil || agentCert.Subject.CommonName != "agent:build-1" {
		t.Fatalf("SignAgent: %v, %v", agentCert, err)
	}
	keyPEM, _ := EncodeKey(key)
	clientCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{serverCert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    ca.Pool(),
		MinVersion:   tls.VersionTLS13,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	seen := make(chan string, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				tc := c.(*tls.Conn)
				_ = tc.SetDeadline(time.Now().Add(5 * time.Second))
				if err := tc.Handshake(); err != nil {
					seen <- "handshake: " + err.Error()
					return
				}
				seen <- tc.ConnectionState().PeerCertificates[0].Subject.CommonName
				_, _ = io.WriteString(c, "ok")
			}()
		}
	}()

	conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{
		Certificates: []tls.Certificate{clientCert}, RootCAs: ca.Pool(), MinVersion: tls.VersionTLS13,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if got := <-seen; got != "agent:build-1" {
		t.Errorf("server saw %q", got)
	}

	// A certificate from another CA is refused.
	other, _ := LoadOrCreateCA(t.TempDir())
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if c, err := tls.DialWithDialer(dialer, "tcp", ln.Addr().String(), &tls.Config{RootCAs: other.Pool(), MinVersion: tls.VersionTLS13}); err == nil {
		_ = c.Close()
		t.Error("connected while trusting another CA")
	}
}

func TestVerifyPinned(t *testing.T) {
	ca, _ := LoadOrCreateCA(t.TempDir())
	cert, _ := ca.ServerCert([]string{"ci.example.com"}, time.Hour)
	if got, err := VerifyPinned(cert.Certificate, ca.Fingerprint()); err != nil || !got.Equal(ca.Cert) {
		t.Errorf("right fingerprint: %v", err)
	}
	other, _ := LoadOrCreateCA(t.TempDir())
	if _, err := VerifyPinned(cert.Certificate, other.Fingerprint()); err == nil {
		t.Error("wrong fingerprint accepted")
	}
	if _, err := VerifyPinned(cert.Certificate[:1], ca.Fingerprint()); err == nil {
		t.Error("chain without CA accepted")
	}
}
