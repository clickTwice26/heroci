package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/agentapi"
	"github.com/clickTwice26/heroci/internal/archive"
	"github.com/clickTwice26/heroci/internal/pki"
	"github.com/clickTwice26/heroci/internal/store"
)

// Limits on what an agent may send.
const (
	maxAgentJSON     = 1 << 20 // join, renew and result bodies
	maxLogPost       = 8 << 20 // one log post
	maxArtifactsPost = 4 << 30 // artifact files of one job
	serverCertLife   = 365 * 24 * time.Hour
)

// agentServer answers hero agents over mutual TLS.
type agentServer struct {
	db       *store.DB
	ca       *pki.CA
	dispatch *dispatcher
	logger   *slog.Logger
}

type agentKey struct{}

// tlsConfig asks for a client certificate but lets the join request in
// without one; every other request is checked in authenticate.
func (s *agentServer) tlsConfig(hosts []string) (*tls.Config, error) {
	cert, err := s.ca.ServerCert(hosts, serverCertLife)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.VerifyClientCertIfGiven,
		ClientCAs:    s.ca.Pool(),
		MinVersion:   tls.VersionTLS13,
	}, nil
}

// serve answers agents on ln until ctx ends.
func (s *agentServer) serve(ctx context.Context, ln net.Listener, hosts []string) error {
	cfg, err := s.tlsConfig(hosts)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           s.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	err = srv.Serve(tls.NewListener(ln, cfg))
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *agentServer) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+agentapi.JoinPath, s.join)
	mux.Handle("POST "+agentapi.RenewPath, s.authenticate(s.renew))
	mux.Handle("GET "+agentapi.ClaimPath, s.authenticate(s.claim))
	mux.Handle("GET "+agentapi.SourcePath+"{id}", s.authenticate(s.source))
	mux.Handle("POST "+agentapi.LogPath+"{id}", s.authenticate(s.log))
	mux.Handle("POST "+agentapi.ArtifactsPath+"{id}", s.authenticate(s.artifacts))
	mux.Handle("POST "+agentapi.ResultPath+"{id}", s.authenticate(s.result))
	return mux
}

// authenticate lets a request through only with the current certificate
// of an active agent. Checking the database every time makes revoking
// take effect at once, without certificate revocation lists.
func (s *agentServer) authenticate(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 {
			http.Error(w, "a client certificate is required", http.StatusUnauthorized)
			return
		}
		cert := r.TLS.VerifiedChains[0][0]
		name, ok := strings.CutPrefix(cert.Subject.CommonName, pki.AgentPrefix)
		agent, err := s.db.GetAgent(r.Context(), name)
		if !ok || err != nil || agent.State != store.AgentActive || agent.CertSerial != cert.SerialNumber.String() {
			http.Error(w, "this agent is not allowed", http.StatusForbidden)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), agentKey{}, agent)))
	})
}

func agentFrom(r *http.Request) store.Agent {
	a, _ := r.Context().Value(agentKey{}).(store.Agent)
	return a
}

func (s *agentServer) join(w http.ResponseWriter, r *http.Request) {
	var req agentapi.JoinRequest
	if !readJSON(w, r, &req) {
		return
	}
	name, _, ok := agentapi.SplitToken(req.Token)
	if !ok {
		http.Error(w, "malformed token", http.StatusBadRequest)
		return
	}
	agent, err := s.db.JoinAgent(r.Context(), name, req.Token)
	if err != nil {
		s.logger.Warn("agent join refused", "name", name, "from", r.RemoteAddr)
		http.Error(w, "the token is wrong, spent or expired", http.StatusForbidden)
		return
	}
	s.logger.Info("agent joined", "name", name, "labels", agent.Labels, "from", r.RemoteAddr)
	s.issue(w, r, agent, req.CSR)
}

func (s *agentServer) renew(w http.ResponseWriter, r *http.Request) {
	var req agentapi.RenewRequest
	if readJSON(w, r, &req) {
		s.issue(w, r, agentFrom(r), req.CSR)
	}
}

// issue signs a certificate and makes it the agent's only valid one.
func (s *agentServer) issue(w http.ResponseWriter, r *http.Request, agent store.Agent, csr string) {
	cert, certPEM, err := s.ca.SignAgent([]byte(csr), agent.Name, agentapi.CertLifetime)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	expires := cert.NotAfter.UnixMilli()
	if err := s.db.SetAgentCert(r.Context(), agent.Name, cert.SerialNumber.String(), expires); err != nil {
		http.Error(w, "cannot record the certificate", http.StatusInternalServerError)
		return
	}
	writeJSON(w, agentapi.Certificate{Cert: string(certPEM), CA: string(s.ca.PEM()), Labels: agent.Labels, Expires: expires})
}

func (s *agentServer) claim(w http.ResponseWriter, r *http.Request) {
	agent := agentFrom(r)
	_ = s.db.TouchAgent(r.Context(), agent.Name)
	t := s.dispatch.claim(r.Context(), agent)
	if t == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, t.wire)
}

// source sends the checkout, everything in the workspace.
func (s *agentServer) source(w http.ResponseWriter, r *http.Request) {
	t, ok := s.dispatch.task(r.PathValue("id"), agentFrom(r).Name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	entries, err := os.ReadDir(t.opts.Dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var paths []string
	for _, e := range entries {
		paths = append(paths, e.Name())
	}
	w.Header().Set("Content-Type", "application/gzip")
	if _, err := archive.Pack(w, t.opts.Dir, paths); err != nil {
		s.logger.Warn("cannot send source to agent", "task", t.wire.ID, "err", err)
	}
}

// log relays log lines; 410 Gone tells the agent to stop the job.
func (s *agentServer) log(w http.ResponseWriter, r *http.Request) {
	t, ok := s.dispatch.task(r.PathValue("id"), agentFrom(r).Name)
	if !ok {
		http.Error(w, "the job was cancelled or is unknown", http.StatusGone)
		return
	}
	text, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxLogPost))
	if err != nil {
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		return
	}
	if len(text) > 0 {
		t.opts.Log.Relay(string(text))
	}
	w.WriteHeader(http.StatusNoContent)
}

// artifacts unpacks the job's artifact files into the server's
// workspace, where the runner keeps them as for a local job.
func (s *agentServer) artifacts(w http.ResponseWriter, r *http.Request) {
	t, ok := s.dispatch.task(r.PathValue("id"), agentFrom(r).Name)
	if !ok {
		http.Error(w, "unknown task", http.StatusGone)
		return
	}
	if err := archive.Unpack(http.MaxBytesReader(w, r.Body, maxArtifactsPost), t.opts.Dir); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *agentServer) result(w http.ResponseWriter, r *http.Request) {
	var res agentapi.Result
	if !readJSON(w, r, &res) {
		return
	}
	if !s.dispatch.finish(r.PathValue("id"), agentFrom(r).Name, res) {
		http.Error(w, "unknown task", http.StatusGone)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAgentJSON)).Decode(v); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
