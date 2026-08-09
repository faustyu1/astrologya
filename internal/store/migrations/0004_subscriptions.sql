-- +goose Up
CREATE TABLE subscriptions (
    id         BIGSERIAL PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    chart_id   BIGINT REFERENCES birth_charts(id) ON DELETE SET NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    active     BOOLEAN NOT NULL DEFAULT true
);

-- Утренняя рассылка читает активные подписки по сроку.
CREATE INDEX subscriptions_active_idx ON subscriptions (active, expires_at);

-- Одна активная подписка на человека: продление сдвигает срок существующей.
CREATE UNIQUE INDEX subscriptions_one_active_idx ON subscriptions (user_id) WHERE active;

-- +goose Down
DROP TABLE subscriptions;
