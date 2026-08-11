-- +goose Up
-- Пересмотр каталога: цены приведены к объёму работы (большие разборы с PDF
-- и месячная подписка стоили как разовый вопрос), плюс два товара на уже
-- существующих расчётах — календарь удачных дат и годовой прогноз.
UPDATE products SET price_stars =  99 WHERE code = 'question';
UPDATE products SET price_stars = 179 WHERE code = 'forecast_month';
UPDATE products SET price_stars = 249 WHERE code = 'natal';
UPDATE products SET price_stars = 299 WHERE code = 'synastry';
UPDATE products SET price_stars = 349 WHERE code = 'sub_daily';

INSERT INTO products (code, title, price_stars, requires_partner, delivers_pdf) VALUES
    ('good_days',     'Удачные даты', 199, false, false),
    ('forecast_year', 'Год впереди',  449, false, true)
ON CONFLICT (code) DO NOTHING;

-- +goose Down
-- Товары не удаляем: на них уже могут ссылаться заказы и промокоды.
UPDATE products SET price_stars =  75 WHERE code = 'question';
UPDATE products SET price_stars = 100 WHERE code = 'forecast_month';
UPDATE products SET price_stars = 150 WHERE code = 'natal';
UPDATE products SET price_stars = 200 WHERE code = 'synastry';
UPDATE products SET price_stars = 250 WHERE code = 'sub_daily';
UPDATE products SET active = false WHERE code IN ('good_days', 'forecast_year');
