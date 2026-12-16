-- Deploys: putting a run's commit into one environment of a repository.
CREATE TABLE deploys (
    id          INTEGER PRIMARY KEY,
    run_id      INTEGER NOT NULL REFERENCES runs (id),
    repo        TEXT    NOT NULL,
    env         TEXT    NOT NULL,              -- "production", "staging", ...
    sha         TEXT    NOT NULL,
    release     TEXT    NOT NULL DEFAULT '',   -- release ID, e.g. "00000042-abc1234"
    state       TEXT    NOT NULL,              -- running, success, failed, rolled_back, skipped
    step        TEXT    NOT NULL DEFAULT '',   -- last step started; see deploy_steps
    error       TEXT    NOT NULL DEFAULT '',   -- why it failed, rolled back or was skipped
    config      TEXT    NOT NULL DEFAULT '',   -- the deploy settings used (JSON), so recovery
                                               -- can roll back without the commit's checkout
    created_at  INTEGER NOT NULL,
    finished_at INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX deploys_by_env ON deploys (repo, env, id);

-- The deploy lock: at most one running deploy per environment. The database
-- refuses a second one, even across restarts.
CREATE UNIQUE INDEX deploys_one_running ON deploys (repo, env) WHERE state = 'running';

-- The journal: each step of a deploy, written before the step starts.
-- Recovery reads it to know whether users may already see the new release.
CREATE TABLE deploy_steps (
    id        INTEGER PRIMARY KEY,
    deploy_id INTEGER NOT NULL REFERENCES deploys (id),
    step      TEXT    NOT NULL,                -- prepare, migrate, activate, verify, rollback
    at        INTEGER NOT NULL
);

CREATE INDEX deploy_steps_by_deploy ON deploy_steps (deploy_id, id);

-- What is live in each environment, and the controls that protect it.
CREATE TABLE environments (
    repo              TEXT    NOT NULL,
    env               TEXT    NOT NULL,
    current_release   TEXT    NOT NULL DEFAULT '',  -- live now
    last_good_release TEXT    NOT NULL DEFAULT '',  -- last one that passed its health check
    last_good_sha     TEXT    NOT NULL DEFAULT '',
    frozen            INTEGER NOT NULL DEFAULT 0,   -- 1: no deploys at all
    frozen_reason     TEXT    NOT NULL DEFAULT '',
    failures_in_row   INTEGER NOT NULL DEFAULT 0,   -- for the circuit breaker
    PRIMARY KEY (repo, env)
);
