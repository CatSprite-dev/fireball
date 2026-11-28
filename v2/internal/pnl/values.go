package pnl

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
)

// Values — строки позиций и стоимость счетов accountIDs на каждый день с from по today.
// К стоимости прибавлено необъяснённое расхождение каждого счёта с дня его последней операции:
// раньше брокер не мог списать то, чего мы не видим. От этого ряда считаются TWR, MWR и тени,
// поэтому несуществующие деньги не вкладываются в индекс и не дают доходности.
// Строки — без поправки: она про деньги счёта, а не про позиции. Нет цены у позиции — ошибка.
func Values(in Input, accountIDs []string, from, today time.Time) ([]snapshot.Row, series.Series, error) {
	events := ledger.Filter(in.Events, accountIDs)
	flows := ledger.ByInstrument(events, in.ByAsset)
	cash := ledger.CashHistory(events, in.Base)
	rows, gaps := snapshot.Build(flows, in.Prices, in.Bonds, cash, in.Base, from, today)
	if len(gaps) > 0 {
		return nil, nil, fmt.Errorf("values from %s: no price for %d positions, first %s on %s",
			from.Format(time.DateOnly), len(gaps), gaps[0].Key, gaps[0].From.Format(time.DateOnly))
	}

	values := snapshot.Total(rows, from, today)
	for _, f := range corrections(in, accountIDs, today) {
		for i, pt := range values {
			if !pt.Date.Before(f.since) {
				values[i].Value = values[i].Value.Add(f.amount)
			}
		}
	}
	return rows, values, nil
}

// correction — необъяснённое расхождение одного счёта и день, с которого оно входит в стоимость.
type correction struct {
	since  time.Time
	amount decimal.Decimal
}

// corrections — поправки счетов accountIDs: расхождение счёта с дня его последней операции
// (у закрытого счёта — день закрытия). Счета без расхождения не попадают.
func corrections(in Input, accountIDs []string, today time.Time) []correction {
	var result []correction
	for _, id := range accountIDs {
		gap := Unexplained(in, []string{id}, today)
		if gap.IsZero() {
			continue
		}
		var since time.Time
		for _, e := range ledger.Filter(in.Events, []string{id}) {
			if d := series.Day(e.Date); d.After(since) {
				since = d
			}
		}
		result = append(result, correction{since: since, amount: gap})
	}
	return result
}
