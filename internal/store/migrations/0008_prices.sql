-- +goose Up
-- Сто звёзд — примерно доллар, а по прошлой сетке большой разбор с PDF стоил
-- два с половиной. Цены пересчитаны от долларовой стоимости продукта:
-- короткий ответ ~3.5$, месячные разборы ~6$, большие с PDF 15-25$,
-- месяц ежедневных прогнозов ~10$ (дешевле разового разбора).
UPDATE products SET price_stars =  349 WHERE code = 'question';
UPDATE products SET price_stars =  599 WHERE code = 'forecast_month';
UPDATE products SET price_stars =  649 WHERE code = 'good_days';
UPDATE products SET price_stars =  990 WHERE code = 'sub_daily';
UPDATE products SET price_stars = 1490 WHERE code = 'natal';
UPDATE products SET price_stars = 1990 WHERE code = 'synastry';
UPDATE products SET price_stars = 2490 WHERE code = 'forecast_year';

-- +goose Down
UPDATE products SET price_stars =  99 WHERE code = 'question';
UPDATE products SET price_stars = 179 WHERE code = 'forecast_month';
UPDATE products SET price_stars = 199 WHERE code = 'good_days';
UPDATE products SET price_stars = 349 WHERE code = 'sub_daily';
UPDATE products SET price_stars = 249 WHERE code = 'natal';
UPDATE products SET price_stars = 299 WHERE code = 'synastry';
UPDATE products SET price_stars = 449 WHERE code = 'forecast_year';
