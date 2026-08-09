-- +goose Up
ALTER TABLE users
    ADD COLUMN referred_by        BIGINT REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN free_natal_credits INTEGER NOT NULL DEFAULT 0;

CREATE TABLE referrals (
    id         BIGSERIAL PRIMARY KEY,
    inviter_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    -- Один приглашённый принадлежит одному пригласившему навсегда:
    -- повторная привязка через новую ссылку отклоняется.
    invitee_id BIGINT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    rewarded   BOOLEAN NOT NULL DEFAULT false,
    CHECK (inviter_id <> invitee_id)
);

CREATE INDEX referrals_inviter_idx ON referrals (inviter_id, rewarded);

-- +goose Down
DROP TABLE referrals;
ALTER TABLE users DROP COLUMN free_natal_credits, DROP COLUMN referred_by;
