package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/clickTwice26/heroci/internal/agentapi"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/pki"
	"github.com/clickTwice26/heroci/internal/rpc"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/worker"
)

// labels are the server's own labels for runs_on: its OS and
// architecture, and server.yml's labels.
func (s *Server) labels() []string {
	return slices.Compact(slices.Sorted(slices.Values(append([]string{runtime.GOOS, runtime.GOARCH}, s.cfg.Labels...))))
}

// prepareAgents sets up the agent port's CA and dispatcher when
// server.yml has agents:, and binds the port.
func (s *Server) prepareAgents(deps *worker.Deps) error {
	deps.Labels = s.labels()
	if s.cfg.Agents == nil {
		return nil
	}
	ca, err := pki.LoadOrCreateCA(filepath.Join(s.cfg.DataDir, "agents"))
	if err != nil {
		return fmt.Errorf("agents CA: %w", err)
	}
	d := newDispatcher(s.db)
	deps.Agents = d
	s.agents = &agentServer{db: s.db, ca: ca, dispatch: d, logger: s.logger}
	if s.agentListener, err = net.Listen("tcp", s.cfg.Agents.Listen); err != nil {
		return fmt.Errorf("listen for agents on %s: %w", s.cfg.Agents.Listen, err)
	}
	return nil
}

// serveAgents answers agents until ctx ends; it returns at once without
// agents: in server.yml.
func (s *Server) serveAgents(ctx context.Context) {
	if s.agents == nil {
		return
	}
	s.logger.Info("agents port ready", "listen", s.agentListener.Addr().String(), "ca", s.agents.ca.Fingerprint())
	if err := s.agents.serve(ctx, s.agentListener, s.cfg.Agents.Hosts); err != nil {
		s.logger.Error("agents port stopped", "err", err)
	}
}

// AgentParams name an agent; Labels only for "agents.add".
type AgentParams struct {
	Name   string   `json:"name"`
	Labels []string `json:"labels,omitempty"`
}

// AgentAdded is the reply to "agents.add": what the agent's machine needs
// to join. The token works once, within a day.
type AgentAdded struct {
	Name        string   `json:"name"`
	Labels      []string `json:"labels"`
	Token       string   `json:"token"`
	URL         string   `json:"url"` // https://<first host>:<port>
	Fingerprint string   `json:"fingerprint"`
	Expires     int64    `json:"expires"`
}

func (a *api) handleAgents(ctx context.Context, method string, params []byte) (any, bool, error) {
	switch method {
	case "agents.list", "agents.add", "agents.revoke":
	default:
		return nil, false, nil
	}
	if a.agents == nil {
		return nil, true, errcode.New(errcode.ServerConfig, "agents are not enabled: add agents: {listen, hosts} to server.yml")
	}
	if method == "agents.list" {
		list, err := a.db.Agents(ctx)
		return list, true, err
	}
	var p AgentParams
	if err := decode(params, &p); err != nil {
		return nil, true, err
	}
	if !labelPattern.MatchString(p.Name) {
		return nil, true, errcode.New(errcode.Usage, "agent names may only use letters, digits, '-' and '_'")
	}
	if method == "agents.revoke" {
		err := a.db.RevokeAgent(ctx, p.Name)
		if errors.Is(err, store.ErrNotFound) {
			return nil, true, errcode.New(errcode.Usage, "no agent %q", p.Name)
		}
		a.logger.Info("agent revoked", "name", p.Name, "by", rpc.Actor(ctx))
		return map[string]bool{"revoked": err == nil}, true, err
	}
	added, err := a.addAgent(ctx, p)
	return added, true, err
}

func (a *api) addAgent(ctx context.Context, p AgentParams) (AgentAdded, error) {
	for _, l := range p.Labels {
		if !labelPattern.MatchString(l) {
			return AgentAdded{}, errcode.New(errcode.Usage, "label %q may only use letters, digits, '-' and '_'", l)
		}
	}
	secret := make([]byte, 24)
	_, _ = rand.Read(secret)
	token := p.Name + "." + base64.RawURLEncoding.EncodeToString(secret)
	expires := time.Now().Add(agentapi.TokenLifetime).UnixMilli()
	err := a.db.AddAgent(ctx, p.Name, p.Labels, token, expires, rpc.Actor(ctx))
	if errors.Is(err, store.ErrConflict) {
		return AgentAdded{}, errcode.New(errcode.Usage, "agent %q exists; hero agents revoke %s first to replace it", p.Name, p.Name)
	}
	if err != nil {
		return AgentAdded{}, err
	}
	a.logger.Info("agent added", "name", p.Name, "labels", p.Labels, "by", rpc.Actor(ctx))
	_, port, _ := net.SplitHostPort(a.cfg.Agents.Listen)
	return AgentAdded{
		Name: p.Name, Labels: p.Labels, Token: token, Expires: expires,
		URL:         "https://" + net.JoinHostPort(a.cfg.Agents.Hosts[0], port),
		Fingerprint: a.agents.ca.Fingerprint(),
	}, nil
}
