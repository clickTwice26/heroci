-- Secrets of a repository, sealed with the server's key (see package
-- secrets). The database never holds a value in the clear.
CREATE TABLE secrets (
    repo       TEXT    NOT NULL,
    name       TEXT    NOT NULL,
    sealed     BLOB    NOT NULL,
    updated_at INTEGER NOT NULL,
    updated_by TEXT    NOT NULL,
    PRIMARY KEY (repo, name)
);
