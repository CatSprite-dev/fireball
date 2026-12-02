package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// data — данные для тестов окна: события и рынок, деньги у брокера по счетам, сегодня.
func data(p *load.Portfolio, m *load.Market, cash map[string]decimal.Decimal, today time.Time) *load.Data {
	return &load.Data{Portfolio: p, Market: m, BrokerCash: cash, Today: today}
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
