-- +goose Up
-- Кредит — обещание одного бесплатного товара. Раньше такое обещание умела
-- только рефералка и только про натальную карту; теперь это общий счётчик,
-- из которого одинаково черпают и приглашения, и промокоды.
CREATE TABLE product_credits (
    user_id      BIGINT  NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    product_code TEXT    NOT NULL REFERENCES products(code),
    amount       INTEGER NOT NULL DEFAULT 0 CHECK (amount >= 0),
    PRIMARY KEY (user_id, product_code)
);

INSERT INTO product_credits (user_id, product_code, amount)
SELECT id, 'natal', free_natal_credits FROM users WHERE free_natal_credits > 0;

ALTER TABLE users DROP COLUMN free_natal_credits;

CREATE TABLE promo_codes (
    code         TEXT PRIMARY KEY,
    product_code TEXT    NOT NULL REFERENCES products(code),
    -- Ноль означает раздачу без ограничения по числу активаций.
    max_uses     INTEGER NOT NULL DEFAULT 0 CHECK (max_uses >= 0),
    used         INTEGER NOT NULL DEFAULT 0,
    active       BOOLEAN NOT NULL DEFAULT true,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Один человек активирует код ровно один раз. Это гарантия базы, а не
-- проверка в коде: иначе двойной клик по ссылке печатает второй кредит.
CREATE TABLE promo_redemptions (
    code       TEXT   NOT NULL REFERENCES promo_codes(code) ON DELETE CASCADE,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (code, user_id)
);

-- Кто инициировал возврат. Telegram присылает служебное сообщение о возврате
-- и на наш собственный вызов refundStarPayment, а возврат по доброй воле
-- владельца закрывать покупателю доступ не должен.
ALTER TABLE payments ADD COLUMN refunded_by TEXT;

-- +goose Down
ALTER TABLE payments DROP COLUMN refunded_by;
DROP TABLE promo_redemptions;
DROP TABLE promo_codes;

ALTER TABLE users ADD COLUMN free_natal_credits INTEGER NOT NULL DEFAULT 0;
UPDATE users u SET free_natal_credits = c.amount
FROM product_credits c WHERE c.user_id = u.id AND c.product_code = 'natal';
DROP TABLE product_credits;
