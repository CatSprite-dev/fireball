package ledger

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

func TestDepositsAndWithdrawals(t *testing.T) {
	at := func(kind OperationKind, amount string, hour int) Event {
		e := ev("", "", kind, "", amount, "")
		e.Date = time.Date(2026, time.March, 2, hour, 0, 0, 0, moscow)
		return e
	}
	events := []Event{
		at(KindDeposit, "23000", 10),
		at(KindWithdrawal, "-22541", 15),
		at(KindBuy, "-400", 11),
	}

	in, out := DepositsAndWithdrawals(events)

	day := time.Date(2026, time.March, 2, 0, 0, 0, 0, time.UTC)
	if len(in) != 1 || !in[0].Date.Equal(day) || !in[0].Value.Equal(decimal.RequireFromString("23000")) {
		t.Errorf("in = %+v, want one point 23000 on %s", in, day.Format(time.DateOnly))
	}
	if len(out) != 1 || !out[0].Date.Equal(day) || !out[0].Value.Equal(decimal.RequireFromString("-22541")) {
		t.Errorf("out = %+v, want one point -22541 on %s", out, day.Format(time.DateOnly))
	}
}

func TestDepositsAndWithdrawalsInternalTransfer(t *testing.T) {
	at := func(account string, kind OperationKind, amount string, hour int) Event {
		e := ev("", "", kind, "", amount, "")
		e.AccountID = account
		e.Date = time.Date(2026, time.July, 24, hour, 0, 0, 0, moscow)
		return e
	}
	// перевод 150000 с брокерского на робота и обычное пополнение робота на 300 в тот же день.
	events := []Event{
		at("broker", KindTransferOut, "-150000", 11),
		at("robot", KindTransferIn, "150000", 11),
		at("robot", KindDeposit, "300", 12),
	}
	day := time.Date(2026, time.July, 24, 0, 0, 0, 0, time.UTC)

	t.Run("оба счёта выбраны — перевод гасится", func(t *testing.T) {
		in, out := DepositsAndWithdrawals(events)
		if len(in) != 1 || !in[0].Date.Equal(day) || !in[0].Value.Equal(decimal.RequireFromString("300")) {
			t.Errorf("in = %+v, want one point 300", in)
		}
		if len(out) != 0 {
			t.Errorf("out = %+v, want empty", out)
		}
	})

	t.Run("выбран только робот — перевод это приход", func(t *testing.T) {
		in, out := DepositsAndWithdrawals(Filter(events, []string{"robot"}))
		if len(in) != 1 || !in[0].Value.Equal(decimal.RequireFromString("150300")) {
			t.Errorf("in = %+v, want one point 150300", in)
		}
		if len(out) != 0 {
			t.Errorf("out = %+v, want empty", out)
		}
	})

	t.Run("выбран только брокерский — перевод это уход", func(t *testing.T) {
		in, out := DepositsAndWithdrawals(Filter(events, []string{"broker"}))
		if len(in) != 0 {
			t.Errorf("in = %+v, want empty", in)
		}
		if len(out) != 1 || !out[0].Value.Equal(decimal.RequireFromString("-150000")) {
			t.Errorf("out = %+v, want one point -150000", out)
		}
	})
}

// Налог — внешний поток, как вывод: доходность до налогов. Пример — «Инвесткопилка»: корректировка
// налога 67 ₽ в 00:00:01 по Москве 13.01.2025 и пополнение 85,02 в тот же день; 14.01 — возврат налога 10.
func TestDepositsAndWithdrawalsTaxes(t *testing.T) {
	at := func(kind OperationKind, amount string, day, hour int) Event {
		e := ev("", "", kind, "", amount, "")
		e.Date = time.Date(2025, time.January, day, hour, 0, 1, 0, moscow)
		return e
	}
	events := []Event{
		at(KindTax, "-67", 13, 0),
		at(KindDeposit, "85.02", 13, 20),
		at(KindTax, "10", 14, 9),
		// налог с дивиденда (с бумагой) — тоже уход.
		at(KindDividend, "100", 15, 10),
		at(KindTax, "-13", 15, 10),
	}
	day := func(d int) time.Time { return time.Date(2025, time.January, d, 0, 0, 0, 0, time.UTC) }
	point := func(s series.Series, d int) string {
		for _, p := range s {
			if p.Date.Equal(day(d)) {
				return p.Value.String()
			}
		}
		return "нет"
	}

	in, out := DepositsAndWithdrawals(events)
	if point(in, 13) != "85.02" || point(out, 13) != "-67" || point(in, 14) != "10" || point(out, 15) != "-13" || point(in, 15) != "нет" {
		t.Errorf("in = %+v, out = %+v", in, out)
	}
	net := NetDeposits(events)
	if point(net, 13) != "18.02" || point(net, 14) != "10" || point(net, 15) != "-13" {
		t.Errorf("net = %+v", net)
	}
}
