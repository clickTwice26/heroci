package agent

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/agentapi"
	"github.com/clickTwice26/heroci/internal/pki"
)

// fakeServer signs whatever it is asked to, like the real agents port.
func fakeServer(t *testing.T) (*httptest.Server, *pki.CA) {
	t.Helper()
	ca, err := pki.LoadOrCreateCA(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sign := func(w http.ResponseWriter, csr string) {
		_, certPEM, err := ca.SignAgent([]byte(csr), "box", agentapi.CertLifetime)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(agentapi.Certificate{Cert: string(certPEM), CA: string(ca.PEM())})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+agentapi.JoinPath, func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.JoinRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		sign(w, req.CSR)
	})
	mux.HandleFunc("POST "+agentapi.RenewPath, func(w http.ResponseWriter, r *http.Request) {
		if len(r.TLS.PeerCertificates) == 0 {
			http.Error(w, "no certificate", http.StatusUnauthorized)
			return
		}
		var req agentapi.RenewRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		sign(w, req.CSR)
	})
	srv := httptest.NewUnstartedServer(mux)
	cert, _ := ca.ServerCert([]string{"127.0.0.1"}, time.Hour)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, ClientAuth: tls.VerifyClientCertIfGiven, ClientCAs: ca.Pool(), MinVersion: tls.VersionTLS13}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, ca
}

func TestJoinAndRenew(t *testing.T) {
	srv, ca := fakeServer(t)
	dir := t.TempDir()
	ctx := context.Background()

	if _, err := Join(ctx, dir, srv.URL, "no-dot", ca.Fingerprint()); err == nil {
		t.Error("malformed token accepted")
	}
	id, err := Join(ctx, dir, srv.URL, "box.secret", ca.Fingerprint())
	if err != nil || id.Name != "box" {
		t.Fatalf("Join = %+v, %v", id, err)
	}
	if info, _ := os.Stat(filepath.Join(dir, keyFile)); info.Mode().Perm() != 0o600 {
		t.Errorf("key mode = %v", info.Mode().Perm())
	}

	creds, err := loadCredentials(dir)
	if err != nil {
		t.Fatal(err)
	}
	before := creds.leaf.SerialNumber.String()
	if err := creds.renewIfDue(ctx, creds.client(), time.Now()); err != nil || creds.leaf.SerialNumber.String() != before {
		t.Errorf("renewed too early: %v", err)
	}
	if err := creds.renewIfDue(ctx, creds.client(), time.Now().Add(agentapi.RenewAfter)); err != nil {
		t.Fatal(err)
	}
	if creds.leaf.SerialNumber.String() == before {
		t.Error("certificate not renewed")
	}
	again, _ := loadCredentials(dir)
	if again.leaf.SerialNumber.String() == before {
		t.Error("renewed certificate not saved")
	}
}
