package main

import (
	"errors"
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// holding — позиция из портфеля брокера: для сверки количества и стоимости с книгой.
type holding struct {
	InstrumentUID string
	Ticker        string
	Quantity      decimal.Decimal
	Price         decimal.Decimal
	NKD           decimal.Decimal
}

// Value — стоимость позиции у брокера: количество × (цена + НКД).
func (h holding) Value() decimal.Decimal {
	return h.Quantity.Mul(h.Price.Add(h.NKD))
}

// toHoldings — позиции портфеля брокера p.
func toHoldings(p *tinvest.Portfolio) ([]holding, error) {
	result := make([]holding, 0, len(p.Positions))
	for _, pos := range p.Positions {
		quantity, err := convert.ToDecimal(pos.Quantity.Units, pos.Quantity.Nano)
		if err != nil {
			return nil, fmt.Errorf("position %s: quantity: %w", pos.Ticker, err)
		}
		price, err := convert.ToDecimal(pos.CurrentPrice.Units, pos.CurrentPrice.Nano)
		if err != nil {
			return nil, fmt.Errorf("position %s: price: %w", pos.Ticker, err)
		}
		nkd, err := convert.ToDecimal(pos.CurrentNkd.Units, pos.CurrentNkd.Nano)
		if err != nil && !errors.Is(err, convert.ErrNoValue) {
			return nil, fmt.Errorf("position %s: nkd: %w", pos.Ticker, err)
		}
		result = append(result, holding{InstrumentUID: pos.InstrumentUID, Ticker: pos.Ticker, Quantity: quantity, Price: price, NKD: nkd})
	}
	return result, nil
}
