-- +goose Up
CREATE TABLE astro_snapshots (
    date        DATE PRIMARY KEY,
    payload     JSONB NOT NULL,
    computed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE generations (
    id         BIGSERIAL PRIMARY KEY,
    cache_key  TEXT NOT NULL UNIQUE,
    kind       TEXT NOT NULL,
    model      TEXT NOT NULL,
    content    JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE posts (
    id            BIGSERIAL PRIMARY KEY,
    kind          TEXT NOT NULL,
    scheduled_for TIMESTAMPTZ NOT NULL,
    published_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    tg_message_id INTEGER NOT NULL,
    generation_id BIGINT REFERENCES generations(id)
);

CREATE TABLE jobs (
    key        TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    run_at     TIMESTAMPTZ NOT NULL,
    status     TEXT NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0,
    last_error TEXT,
    locked_at  TIMESTAMPTZ
);

CREATE TABLE llm_daily (
    day      DATE PRIMARY KEY,
    requests INTEGER NOT NULL DEFAULT 0,
    ok       INTEGER NOT NULL DEFAULT 0,
    failed   INTEGER NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE llm_daily, jobs, posts, generations, astro_snapshots;
