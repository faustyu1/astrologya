-- +goose Up
CREATE TABLE users (
    id               BIGSERIAL PRIMARY KEY,
    tg_id            BIGINT UNIQUE NOT NULL,
    username         TEXT,
    first_name       TEXT,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    is_banned        BOOLEAN NOT NULL DEFAULT false,
    ban_reason       TEXT,
    free_transit_used BOOLEAN NOT NULL DEFAULT false
);

CREATE TABLE birth_charts (
    id           BIGSERIAL PRIMARY KEY,
    user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    label        TEXT NOT NULL DEFAULT 'основная',
    birth_date   DATE NOT NULL,
    birth_time   TIME,
    time_unknown BOOLEAN NOT NULL DEFAULT true,
    place_name   TEXT NOT NULL,
    lat          DOUBLE PRECISION NOT NULL,
    lon          DOUBLE PRECISION NOT NULL,
    tz           TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE birth_charts;
DROP TABLE users;