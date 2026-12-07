package ledger

import (
	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

// NetDeposits — чистые внешние потоки денег по московским дням в базовой валюте:
// пополнения и входящие переводы с плюсом, выводы и исходящие переводы с минусом.
// Любой налог — тоже внешний поток, как вывод (возврат налога — как пополнение): доходность
// считается до налогов, как у индекса полной доходности (MCFTR). Прибыль налоги по-прежнему уменьшают.
// Дни, где движения взаимно погасились, в ряд не входят.
func NetDeposits(events []Event) series.Series {
	var result series.Series
	for _, e := range byDate(events) {
		switch e.OperationKind {
		case KindDeposit, KindWithdrawal, KindTransferIn, KindTransferOut, KindTax:
			result = addToDay(result, e)
		}
	}
	return dropZeroDays(result)
}
