package server

import (
	"context"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/pki"
	"github.com/clickTwice26/heroci/internal/store"
)

func TestAPIAgents(t *testing.T) {
	e := newAPIEnv(t)
	wantCode(t, e.call(t, "agents.list", nil, nil), errcode.ServerConfig) // not enabled

	ca, err := pki.LoadOrCreateCA(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e.api.cfg.Agents = &Agents{Listen: ":7443", Hosts: []string{"ci.example.com"}}
	e.api.agents = &agentServer{db: e.db, ca: ca}

	var added AgentAdded
	if err := e.call(t, "agents.add", AgentParams{Name: "gpu-1", Labels: []string{"linux", "gpu"}}, &added); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(added.Token, "gpu-1.") || added.URL != "https://ci.example.com:7443" || added.Fingerprint != ca.Fingerprint() {
		t.Errorf("added = %+v", added)
	}
	if _, err := e.db.JoinAgent(context.Background(), "gpu-1", added.Token); err != nil {
		t.Errorf("the token does not join: %v", err)
	}
	wantCode(t, e.call(t, "agents.add", AgentParams{Name: "gpu-1"}, nil), errcode.Usage)
	wantCode(t, e.call(t, "agents.add", AgentParams{Name: "bad name"}, nil), errcode.Usage)

	var list []store.Agent
	if err := e.call(t, "agents.list", nil, &list); err != nil || len(list) != 1 || list[0].State != store.AgentActive {
		t.Errorf("list = %+v, %v", list, err)
	}
	if err := e.call(t, "agents.revoke", AgentParams{Name: "gpu-1"}, nil); err != nil {
		t.Fatal(err)
	}
	wantCode(t, e.call(t, "agents.revoke", AgentParams{Name: "nobody"}, nil), errcode.Usage)
}

func TestServerLabels(t *testing.T) {
	s := &Server{cfg: &Config{Labels: []string{"gpu", "linux"}}}
	got := strings.Join(s.labels(), ",")
	if !strings.Contains(got, "gpu") || strings.Count(got, "linux") > 1 {
		t.Errorf("labels = %s", got)
	}
}
