package ui

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// data — данные для тестов окна: события и рынок, деньги у брокера по счетам, сегодня.
func data(p *load.Portfolio, m *load.Market, cash map[string]decimal.Decimal, today time.Time) *load.Data {
	return &load.Data{Portfolio: p, Market: m, BrokerCash: cash, Today: today}
}

// Начало периода для строки под шапкой: 12М — год назад от сегодня, «Всё время» — день первой
// операции выбранных счетов (у второго счёта она позже, чем у первого).
func TestOverviewFrom(t *testing.T) {
	ctx := context.Background()
	msk := time.FixedZone("MSK", 3*60*60)
	today := time.Date(2026, time.December, 7, 0, 0, 0, 0, time.UTC)
	deposit := func(account string, day time.Time) ledger.Event {
		return ledger.Event{
			AccountID: account, Date: day, OperationKind: ledger.KindDeposit,
			Amount:     money.Money{Amount: decimal.NewFromInt(1000), Currency: "RUB"},
			BaseAmount: money.Money{Amount: decimal.NewFromInt(1000), Currency: "RUB"},
		}
	}
	p := &load.Portfolio{Events: []ledger.Event{
		deposit("acc-1", time.Date(2020, time.March, 16, 10, 0, 0, 0, msk)),
		// 01:30 по Москве 1 мая — ещё 30 апреля по UTC: день первой операции московский.
		deposit("acc-2", time.Date(2023, time.May, 1, 1, 30, 0, 0, msk)),
	}}
	s := NewPortfolioService(nil, nil, "RUB", slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.data.Store(data(p, &load.Market{}, nil, today))

	checks := []struct {
		period   string
		accounts []string
		from     string
	}{
		{"12m", []string{"acc-1", "acc-2"}, "2025-12-07"},
		{"all", []string{"acc-1", "acc-2"}, "2020-03-16"},
		{"all", []string{"acc-2"}, "2023-05-01"},
	}
	for _, c := range checks {
		got, err := s.Overview(ctx, c.accounts, c.period)
		if err != nil {
			t.Fatalf("%s %v: %v", c.period, c.accounts, err)
		}
		if got.From != c.from || got.AsOf != "2026-12-07" {
			t.Errorf("%s %v: с %s по %s, want с %s по 2026-12-07", c.period, c.accounts, got.From, got.AsOf, c.from)
		}
	}
}

func TestToAccounts(t *testing.T) {
	accounts := []load.Account{
		{Account: tinvest.Account{ID: "1", Name: "Брокерский", Status: "ACCOUNT_STATUS_OPEN"}},
		{Account: tinvest.Account{ID: "2", Name: "ИИС", Status: "ACCOUNT_STATUS_CLOSED"}, Closed: true},
	}

	got := toAccounts(accounts)

	want := []Account{
		{ID: "1", Name: "Брокерский", Closed: false},
		{ID: "2", Name: "ИИС", Closed: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestParseNumber(t *testing.T) {
	tests := []struct{ in, text, value string }{
		{" 33,33 ", "33.33", "33.33"},
		{"1 000 000,5", "1000000.5", "1000000.5"},
		{"", "", "0"},
		{"  ", "", "0"},
	}
	for _, tt := range tests {
		value, text, err := parseNumber(tt.in)
		if err != nil || text != tt.text || !value.Equal(decimal.RequireFromString(tt.value)) {
			t.Errorf("%q: %s %q %v, want %s %q", tt.in, value, text, err, tt.value, tt.text)
		}
	}
	if _, _, err := parseNumber("десять"); err == nil {
		t.Error("десять: нет ошибки")
	}
}

func TestLogoURL(t *testing.T) {
	if got := logoURL("sber.png"); got != "/logos/sber.png" {
		t.Errorf("logoURL = %q", got)
	}
	if got := logoURL(""); got != "" {
		t.Errorf("без логотипа: %q", got)
	}
}
