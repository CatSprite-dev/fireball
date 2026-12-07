package metrics

import (
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

// CompareStart — день, с которого портфель сравнивается с индексом: начало периода from,
// а если индекс начинается позже — его первый день.
func CompareStart(index series.Series, from time.Time) time.Time {
	if len(index) > 0 && index[0].Date.After(from) {
		return index[0].Date
	}
	return from
}
