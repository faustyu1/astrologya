package store

import (
	"context"
	"fmt"
)

// Product — строка справочника товаров. Заказы ссылаются на него внешним
// ключом, поэтому расхождение с каталогом в коде всплыло бы только в бою,
// на вставке заказа.
type Product struct {
	Code            string
	Title           string
	PriceStars      int
	RequiresPartner bool
	DeliversPDF     bool
	Active          bool
}

// Products возвращает справочник целиком, включая отключённые товары.
func (s *Store) Products(ctx context.Context) ([]Product, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT code, title, price_stars, requires_partner, delivers_pdf, active
		FROM products ORDER BY code`)
	if err != nil {
		return nil, fmt.Errorf("store: products: %w", err)
	}
	defer rows.Close()

	var out []Product
	for rows.Next() {
		var p Product
		if err := rows.Scan(&p.Code, &p.Title, &p.PriceStars,
			&p.RequiresPartner, &p.DeliversPDF, &p.Active); err != nil {
			return nil, fmt.Errorf("store: products: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
