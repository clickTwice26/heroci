package store

import (
	"context"
	"errors"
	"testing"
)

func startDeploy(t *testing.T, db *DB, env string) Deploy {
	t.Helper()
	runID := createRun(t, db)
	d, err := db.StartDeploy(context.Background(), NewDeploy{RunID: runID, Repo: "acme/app", Env: env, SHA: "abcdef123", Config: `{"provider":"script"}`})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDeployLock(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	first := startDeploy(t, db, "production")
	if first.State != DeployRunning || first.Release != "00000001-abcdef1" || first.Config != `{"provider":"script"}` {
		t.Errorf("deploy = %+v", first)
	}

	_, err := db.StartDeploy(ctx, NewDeploy{RunID: first.RunID, Repo: "acme/app", Env: "production", SHA: "x"})
	if !errors.Is(err, ErrDeployLocked) {
		t.Errorf("second deploy: %v, want ErrDeployLocked", err)
	}
	startDeploy(t, db, "staging") // other environments are not locked

	if err := db.FinishDeploy(ctx, first.ID, DeploySuccess, ""); err != nil {
		t.Fatal(err)
	}
	startDeploy(t, db, "production") // the lock is released
	if err := db.FinishDeploy(ctx, first.ID, DeployFailed, ""); !errors.Is(err, ErrConflict) {
		t.Errorf("finishing twice: %v", err)
	}
}

func TestDeployUpdatesEnvironment(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	steps := func(id int64, names ...string) {
		for _, s := range names {
			if err := db.DeployStep(ctx, id, s); err != nil {
				t.Fatal(err)
			}
		}
	}
	finish := func(id int64, state string) {
		if err := db.FinishDeploy(ctx, id, state, "why"); err != nil {
			t.Fatal(err)
		}
	}

	good := startDeploy(t, db, "prod")
	steps(good.ID, "prepare", "activate", "verify")
	finish(good.ID, DeploySuccess)

	failedEarly := startDeploy(t, db, "prod") // migration failed: nothing switched
	steps(failedEarly.ID, "prepare", "migrate")
	finish(failedEarly.ID, DeployFailed)
	env, _ := db.Environment(ctx, "acme/app", "prod")
	if env.CurrentRelease != good.Release || env.LastGoodRelease != good.Release || env.FailuresInRow != 1 {
		t.Errorf("after an early failure: %+v", env)
	}

	rolled := startDeploy(t, db, "prod")
	steps(rolled.ID, "prepare", "activate", "verify", "rollback")
	finish(rolled.ID, DeployRolledBack)
	env, _ = db.Environment(ctx, "acme/app", "prod")
	if env.CurrentRelease != good.Release || env.FailuresInRow != 2 {
		t.Errorf("after a rollback: %+v", env)
	}

	stuck := startDeploy(t, db, "prod") // went live, rollback impossible
	steps(stuck.ID, "prepare", "activate", "verify")
	finish(stuck.ID, DeployFailed)
	env, _ = db.Environment(ctx, "acme/app", "prod")
	if env.CurrentRelease != stuck.Release || env.LastGoodRelease != good.Release || env.FailuresInRow != 3 {
		t.Errorf("after a failed rollback: %+v", env)
	}

	if got, _ := db.DeploySteps(ctx, rolled.ID); len(got) != 4 || got[3] != "rollback" {
		t.Errorf("journal = %v", got)
	}
	list, _ := db.ListDeploys(ctx, DeployFilter{Env: "prod", State: DeployFailed})
	if len(list) != 2 || list[0].ID != stuck.ID {
		t.Errorf("failed deploys = %+v", list)
	}
}

func TestSkipDeploy(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	id, err := db.SkipDeploy(ctx, NewDeploy{RunID: createRun(t, db), Repo: "acme/app", Env: "prod", SHA: "abc"}, "frozen: release day")
	if err != nil {
		t.Fatal(err)
	}
	d, _ := db.Deploy(ctx, id)
	if d.State != DeploySkipped || d.Error != "frozen: release day" || d.FinishedAt == 0 {
		t.Errorf("skipped deploy = %+v", d)
	}
}

func TestFreeze(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	if env, err := db.Environment(ctx, "acme/app", "prod"); err != nil || env.Frozen || env.Env != "prod" {
		t.Fatalf("unknown environment = %+v, %v", env, err)
	}
	if err := db.Freeze(ctx, "acme/app", "prod", "incident 42"); err != nil {
		t.Fatal(err)
	}
	d := startDeploy(t, db, "prod")
	if err := db.FinishDeploy(ctx, d.ID, DeployFailed, ""); err != nil {
		t.Fatal(err)
	}
	env, _ := db.Environment(ctx, "acme/app", "prod")
	if !env.Frozen || env.FrozenReason != "incident 42" || env.FailuresInRow != 1 {
		t.Errorf("frozen = %+v", env)
	}
	if err := db.Unfreeze(ctx, "acme/app", "prod"); err != nil {
		t.Fatal(err)
	}
	all, _ := db.Environments(ctx)
	if len(all) != 1 || all[0].Frozen || all[0].FailuresInRow != 0 {
		t.Errorf("after unfreeze = %+v", all)
	}
}
