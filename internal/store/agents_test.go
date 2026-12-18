package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAgentLifecycle(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	later := time.Now().Add(time.Hour).UnixMilli()

	if err := db.AddAgent(ctx, "build-1", []string{"linux", "arm64"}, "secret", later, "cli:alice"); err != nil {
		t.Fatal(err)
	}
	if err := db.AddAgent(ctx, "build-1", nil, "x", later, "cli:alice"); !errors.Is(err, ErrConflict) {
		t.Errorf("add twice: err = %v", err)
	}
	if _, err := db.JoinAgent(ctx, "build-1", "wrong"); !errors.Is(err, ErrNotFound) {
		t.Errorf("wrong token: err = %v", err)
	}
	a, err := db.JoinAgent(ctx, "build-1", "secret")
	if err != nil || a.State != AgentActive || len(a.Labels) != 2 {
		t.Fatalf("join = %+v, %v", a, err)
	}
	if _, err := db.JoinAgent(ctx, "build-1", "secret"); !errors.Is(err, ErrNotFound) {
		t.Errorf("token spent twice: err = %v", err)
	}
	if err := db.SetAgentCert(ctx, "build-1", "123", later); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetAgent(ctx, "build-1"); got.CertSerial != "123" {
		t.Errorf("serial = %q", got.CertSerial)
	}

	if err := db.RevokeAgent(ctx, "build-1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetAgent(ctx, "build-1"); got.State != AgentRevoked || got.CertSerial != "" {
		t.Errorf("after revoke = %+v", got)
	}
	// A revoked name can be added again.
	if err := db.AddAgent(ctx, "build-1", []string{"linux"}, "new", later, "cli:alice"); err != nil {
		t.Errorf("re-add after revoke: %v", err)
	}
	if list, _ := db.Agents(ctx); len(list) != 1 || list[0].State != AgentPending {
		t.Errorf("agents = %+v", list)
	}
}

func TestExpiredJoinToken(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	_ = db.AddAgent(ctx, "old", nil, "secret", time.Now().Add(-time.Minute).UnixMilli(), "")
	if _, err := db.JoinAgent(ctx, "old", "secret"); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired token: err = %v", err)
	}
}
