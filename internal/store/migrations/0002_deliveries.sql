-- Webhook deliveries that have been processed. Recording the ID in the same
-- transaction as the runs it creates makes processing idempotent: a
-- redelivery, or a replay from the inbox after a crash, creates nothing twice.
CREATE TABLE deliveries (
    id           TEXT    PRIMARY KEY,          -- X-GitHub-Delivery
    event        TEXT    NOT NULL,
    received_at  INTEGER NOT NULL,
    processed_at INTEGER NOT NULL,
    result       TEXT    NOT NULL DEFAULT ''   -- what heroci did, for humans
);
