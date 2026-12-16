package store

import (
	"context"
	"testing"
)

func TestSecrets(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	if err := db.SetSecret(ctx, "acme/app", "DB", []byte("sealed-1"), "cli"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSecret(ctx, "acme/app", "DB", []byte("sealed-2"), "cli/mcp (x)"); err != nil {
		t.Fatal(err)
	}
	_ = db.SetSecret(ctx, "acme/other", "KEY", []byte("k"), "cli")

	list, err := db.Secrets(ctx, "acme/app")
	if err != nil || len(list) != 1 || list[0].Name != "DB" || list[0].UpdatedBy != "cli/mcp (x)" {
		t.Fatalf("Secrets = %+v, %v", list, err)
	}
	if all, _ := db.Secrets(ctx, ""); len(all) != 2 {
		t.Errorf("all secrets = %+v", all)
	}
	sealed, err := db.SealedSecrets(ctx, "acme/app", []string{"DB", "MISSING"})
	if err != nil || string(sealed["DB"]) != "sealed-2" || len(sealed) != 1 {
		t.Errorf("SealedSecrets = %q, %v", sealed, err)
	}
	if ok, err := db.DeleteSecret(ctx, "acme/app", "DB"); !ok || err != nil {
		t.Errorf("delete = %v, %v", ok, err)
	}
	if ok, _ := db.DeleteSecret(ctx, "acme/app", "DB"); ok {
		t.Error("deleted twice")
	}
}
