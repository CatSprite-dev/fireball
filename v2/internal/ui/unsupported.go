package ui

import (
	"slices"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
)

// UnsupportedType — операции одного типа, которые Fireball пока не умеет считать. Пока они есть,
// данных в окне нет: окно показывает список вместо расчётов.
type UnsupportedType struct {
	Type     string   `json:"type"`     // тип операции из API, "OPERATION_TYPE_INPUT_SECURITIES"
	Name     string   `json:"name"`     // название операции у брокера (первое непустое); пусто — нет
	Reason   string   `json:"reason"`   // load.Reason*: unknown_type, no_instrument, delivery
	Count    int      `json:"count"`    // сколько таких операций
	Accounts []string `json:"accounts"` // названия счетов, где они есть, в порядке первой встречи
}

// groupUnsupported — операции из ошибки load по типам, по возрастанию типа.
func groupUnsupported(e *load.UnsupportedError) []UnsupportedType {
	byType := make(map[string]*UnsupportedType)
	var types []string
	for _, op := range e.Operations {
		g, ok := byType[op.Type]
		if !ok {
			g = &UnsupportedType{Type: op.Type, Reason: op.Reason}
			byType[op.Type] = g
			types = append(types, op.Type)
		}
		g.Count++
		if g.Name == "" {
			g.Name = op.Name
		}
		if !slices.Contains(g.Accounts, op.Account) {
			g.Accounts = append(g.Accounts, op.Account)
		}
	}
	slices.Sort(types)
	result := make([]UnsupportedType, 0, len(types))
	for _, t := range types {
		result = append(result, *byType[t])
	}
	return result
}
