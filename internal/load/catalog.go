package load

import "github.com/CatSprite-dev/fireball/v2/internal/ledger"

// catalog — как показывать позиции книги: ключ позиции → тикер, имя, логотип, цвет.
// Бумага — из справочника инструментов: инструмент, по которому была последняя операция
// (первый в uidsByKey); если его нет в справочнике — следующий. Валюта — из справочника валют
// по её биржевому инструменту, без логотипа. Базовая валюта — «Рубли».
// Логотип — имя файла у брокера, скачан он или нет; assemble оставляет только скачанные.
func (b *book) catalog(base string) map[string]CatalogEntry {
	byUID := make(map[string]string, len(b.currencies))
	for _, c := range b.currencies {
		byUID[c.UID] = c.Name
	}

	result := map[string]CatalogEntry{base: {Ticker: base, Name: "Рубли"}}
	byKey := uidsByKey(b.events, b.cur.ByAsset)
	for key, f := range ledger.ByInstrument(b.events, b.cur.ByAsset) {
		if key == base {
			continue
		}
		if f.Kind == ledger.InstrumentCurrency {
			entry := CatalogEntry{Ticker: key}
			if instrument, ok := b.cur.Exchange[key]; ok {
				entry.Name = byUID[instrument.UID]
			}
			result[key] = entry
			continue
		}
		for _, uid := range byKey[key] {
			if inst, ok := b.instruments[uid]; ok {
				result[key] = CatalogEntry{Ticker: inst.Ticker, Name: inst.Name, Logo: inst.Brand.LogoName, Color: inst.Brand.LogoBaseColor}
				break
			}
		}
	}
	return result
}

// operationNames — имена бумаг, которых нет в каталоге (брокер больше не находит инструмент): имя бумаги
// (поле name) в последней сделке по ней, а без сделок с именем — в последней операции с именем.
// Нет имени — нет и записи. events идут по дате.
func (b *book) operationNames(catalog map[string]CatalogEntry) map[string]string {
	result := make(map[string]string)
	traded := make(map[string]bool)
	for _, e := range b.events {
		key := ledger.PositionKey(e, b.cur.ByAsset)
		if key == "" {
			continue
		}
		if _, ok := catalog[key]; ok {
			continue
		}
		name := b.names[e.OperationID]
		if name == "" {
			name = b.names[e.ParentID]
		}
		trade := e.OperationKind == ledger.KindBuy || e.OperationKind == ledger.KindSell
		if name == "" || traded[key] && !trade {
			continue
		}
		result[key] = name
		traded[key] = traded[key] || trade
	}
	return result
}
