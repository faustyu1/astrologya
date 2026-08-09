-- +goose Up
CREATE TABLE products (
    code             TEXT PRIMARY KEY,
    title            TEXT NOT NULL,
    price_stars      INTEGER NOT NULL,
    requires_partner BOOLEAN NOT NULL DEFAULT false,
    delivers_pdf     BOOLEAN NOT NULL DEFAULT false,
    active           BOOLEAN NOT NULL DEFAULT true
);

-- Каталог из спеки §7. Цены в звёздах, ноль означает бесплатный товар.
INSERT INTO products (code, title, price_stars, requires_partner, delivers_pdf) VALUES
    ('transit_week',   'Транзиты на неделю',                     0, false, false),
    ('question',       'Разовый вопрос',                        75, false, false),
    ('forecast_month', 'Прогноз на месяц',                     100, false, false),
    ('natal',          'Натальная карта',                      150, false, true),
    ('synastry',       'Совместимость',                        200, true,  true),
    ('sub_daily',      'Личный гороскоп каждое утро, 30 дней', 250, false, false);

CREATE TABLE orders (
    id               BIGSERIAL PRIMARY KEY,
    user_id          BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    product_code     TEXT NOT NULL REFERENCES products(code),
    status           TEXT NOT NULL DEFAULT 'new',
    chart_id         BIGINT REFERENCES birth_charts(id) ON DELETE SET NULL,
    partner_chart_id BIGINT REFERENCES birth_charts(id) ON DELETE SET NULL,
    payload          TEXT,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    delivered_at     TIMESTAMPTZ,
    error            TEXT
);

-- Очередь исполнения читает оплаченные заказы по возрасту.
CREATE INDEX orders_queue_idx ON orders (status, created_at);

CREATE TABLE payments (
    id                         BIGSERIAL PRIMARY KEY,
    order_id                   BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    user_id                    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    telegram_payment_charge_id TEXT NOT NULL UNIQUE,
    stars_amount               INTEGER NOT NULL,
    status                     TEXT NOT NULL DEFAULT 'paid',
    paid_at                    TIMESTAMPTZ NOT NULL DEFAULT now(),
    refunded_at                TIMESTAMPTZ
);

-- +goose Down
DROP TABLE payments;
DROP TABLE orders;
DROP TABLE products;
