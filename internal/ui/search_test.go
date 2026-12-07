package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
)

func TestSearch(t *testing.T) {
	// Имена и тикеры — как в живом справочнике брокера.
	entries := []load.ExchangeEntry{
		{UID: "u-sberp", Key: "k-sberp", Ticker: "SBERP", Name: "Сбер Банк - привилегированные акции", Kind: "share", BuyAvailable: true},
		{UID: "u-sber", Key: "k-sber", Ticker: "SBER", Name: "Сбер Банк", Kind: "share", BuyAvailable: true, Logo: "sber.png", Color: "#309c0b"},
		{UID: "u-bond", Key: "k-bond", Ticker: "RU000A10B4K3", Name: "Сбербанк выпуск 7", Kind: "bond", BuyAvailable: true},
		{UID: "u-sbmm", Key: "k-sbmm", Ticker: "SBMM", Name: "Первая - Сберегательный", Kind: "etf", BuyAvailable: true},
		{UID: "u-closed", Key: "k-closed", Ticker: "SBERX", Name: "Сбер без покупки", Kind: "share", BuyAvailable: false},
		{UID: "u-qual", Key: "k-qual", Ticker: "AAPL", Name: "Apple", Kind: "share", BuyAvailable: true, ForQual: true},
	}
	tickers := func(found []Found) string {
		var result []string
		for _, f := range found {
			result = append(result, f.Ticker)
		}
		return strings.Join(result, " ")
	}

	checks := []struct {
		query string
		mine  map[string]bool
		want  string
	}{
		// точное совпадение тикера, потом начало тикера; недоступная к покупке SBERX скрыта.
		{"sber", nil, "SBER SBERP"},
		// регистр и пробелы не важны.
		{"  SbEr ", nil, "SBER SBERP"},
		// кириллица в имени без учёта регистра; тикеры не совпали — по тикеру.
		{"СБЕР", nil, "RU000A10B4K3 SBER SBERP SBMM"},
		// своя облигация выше чужих при том же виде совпадения.
		{"сбер", map[string]bool{"k-sbmm": true}, "SBMM RU000A10B4K3 SBER SBERP"},
		// свои не обгоняют лучшее совпадение: тикер равен запросу — всегда первым.
		{"sber", map[string]bool{"k-sberp": true}, "SBER SBERP"},
		{"apple", nil, "AAPL"},
		{"", nil, ""},
		{"нет такой", nil, ""},
	}
	for _, c := range checks {
		if got := tickers(search(entries, c.mine, c.query)); got != c.want {
			t.Errorf("%q, свои %v: %q, want %q", c.query, c.mine, got, c.want)
		}
	}

	found := search(entries, map[string]bool{"k-sber": true}, "SBER")
	if sber := found[0]; sber != (Found{Key: "k-sber", UID: "u-sber", Ticker: "SBER", Name: "Сбер Банк", Kind: "share", Logo: "/logos/sber.png", Color: "#309c0b", Mine: true}) {
		t.Errorf("SBER = %+v", sber)
	}
	if found[1].Logo != "" || found[1].Mine {
		t.Errorf("SBERP = %+v, want без логотипа и не своя", found[1])
	}
	if qual := search(entries, nil, "AAPL")[0]; !qual.ForQual || qual.Currency != "" {
		t.Errorf("AAPL = %+v, want для квалов", qual)
	}
}

func TestSearchCurrencies(t *testing.T) {
	// ОФЗ 33 CNY: одна бумага (один assetUid), два инструмента — за рубли и за юани, uid из живого справочника.
	entries := []load.ExchangeEntry{
		{UID: "c5877306", Key: "31984131", Ticker: "RU000A10DQA8", Name: "ОФЗ 33 CNY", Kind: "bond", Currency: "cny", BuyAvailable: true},
		{UID: "cd616652", Key: "31984131", Ticker: "RU000A10DQA8", Name: "ОФЗ 33 CNY", Kind: "bond", Currency: "rub", BuyAvailable: true},
	}
	found := search(entries, nil, "офз 33")
	if len(found) != 2 {
		t.Fatalf("найдено %d, want 2", len(found))
	}
	if found[0].UID != "c5877306" || found[0].Currency != "CNY" || found[1].UID != "cd616652" || found[1].Currency != "RUB" {
		t.Errorf("строки %+v", found)
	}
	if found[0].Key != found[1].Key {
		t.Errorf("ключи позиции %q и %q, want один", found[0].Key, found[1].Key)
	}
}

func TestSearchLimit(t *testing.T) {
	var entries []load.ExchangeEntry
	for i := range 30 {
		entries = append(entries, load.ExchangeEntry{UID: fmt.Sprint(i), Key: fmt.Sprint("k", i), Ticker: fmt.Sprintf("SU%02d", i), Name: "ОФЗ", BuyAvailable: true})
	}
	found := search(entries, map[string]bool{"k29": true}, "офз")
	if len(found) != searchLimit {
		t.Fatalf("найдено %d, want %d", len(found), searchLimit)
	}
	// своя бумага с последним тикером попала в первые 20.
	if found[0].Ticker != "SU29" || found[1].Ticker != "SU00" || found[19].Ticker != "SU18" {
		t.Errorf("порядок: %s, %s … %s", found[0].Ticker, found[1].Ticker, found[19].Ticker)
	}
}
