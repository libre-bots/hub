-- +goose Up
CREATE TYPE tools_github_status AS ENUM ('waiting_for_ping', 'active', 'paused');
CREATE TYPE tools_github_target_kind AS ENUM ('repository', 'organization');
CREATE TYPE tools_github_problem_kind AS ENUM ('webhook_gone');

CREATE TABLE tools_github_connections (
    id               TEXT                      PRIMARY KEY,
    guild_id         BIGINT                    NOT NULL,
    channel_id       BIGINT                    NOT NULL,
    webhook_id       BIGINT                    NOT NULL,
    webhook_token    BYTEA                     NOT NULL,
    webhook_revision INTEGER                   NOT NULL DEFAULT 0,
    secret           BYTEA                     NOT NULL,
    target_kind      tools_github_target_kind,
    target           TEXT,
    filters          JSONB                     NOT NULL,
    status           tools_github_status       NOT NULL DEFAULT 'waiting_for_ping',
    pause_reason     tools_github_problem_kind,
    created_at       TIMESTAMPTZ               NOT NULL,
    updated_at       TIMESTAMPTZ               NOT NULL,
    last_delivery_at TIMESTAMPTZ,
    CHECK ((status = 'paused') = (pause_reason IS NOT NULL)),
    CHECK ((target IS NULL) = (target_kind IS NULL))
);

CREATE INDEX tools_github_connections_guild_id ON tools_github_connections (guild_id);

CREATE TABLE tools_github_deliveries (
    connection_id TEXT        NOT NULL REFERENCES tools_github_connections (id) ON DELETE CASCADE,
    delivery_id   TEXT        NOT NULL,
    received_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (connection_id, delivery_id)
);

CREATE INDEX tools_github_deliveries_received_at ON tools_github_deliveries (received_at);

CREATE TABLE tools_github_queue (
    id              BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    connection_id   TEXT        NOT NULL REFERENCES tools_github_connections (id) ON DELETE CASCADE,
    message         JSONB       NOT NULL,
    attempts        INTEGER     NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL,
    next_attempt_at TIMESTAMPTZ NOT NULL,
    claimed_until   TIMESTAMPTZ
);

CREATE INDEX tools_github_queue_connection_id ON tools_github_queue (connection_id, id);
CREATE INDEX tools_github_queue_next_attempt_at ON tools_github_queue (next_attempt_at, id);
CREATE INDEX tools_github_queue_created_at ON tools_github_queue (created_at);

CREATE TABLE tools_github_problems (
    id            BIGINT                    GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    connection_id TEXT                      NOT NULL REFERENCES tools_github_connections (id) ON DELETE CASCADE,
    channel_id    BIGINT                    NOT NULL,
    kind          tools_github_problem_kind NOT NULL,
    created_at    TIMESTAMPTZ               NOT NULL
);

CREATE INDEX tools_github_problems_connection_id ON tools_github_problems (connection_id);

-- +goose Down
DROP TABLE tools_github_problems;
DROP TABLE tools_github_queue;
DROP TABLE tools_github_deliveries;
DROP TABLE tools_github_connections;
DROP TYPE tools_github_problem_kind;
DROP TYPE tools_github_target_kind;
DROP TYPE tools_github_status;
