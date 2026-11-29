package load

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
)

func TestSyncExchange(t *testing.T) {
	// Облигации брокер не отдал; акции и фонды пришли. Ответы — сокращённые карточки с живого справочника.
	bondsFail := true
	transport := &fakeTransport{respond: func(r *http.Request) (*http.Response, error) {
		ok := func(body string) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/Shares"):
			return ok(`{"instruments":[
				{"uid":"e6123145","assetUid":"40d89385","ticker":"SBER","name":"Сбер Банк","lot":1,"currency":"rub",
				 "buyAvailableFlag":true,"brand":{"logoName":"sber.png","logoBaseColor":"#309c0b"}},
				{"uid":"c190ff1f","assetUid":"7d4c7f04","ticker":"SBERP","name":"Сбер Банк - привилегированные акции","lot":1,"currency":"rub",
				 "buyAvailableFlag":true,"brand":{"logoName":"sber.png","logoBaseColor":"#309c0b"}}]}`)
		case strings.HasSuffix(r.URL.Path, "/Etfs"):
			return ok(`{"instruments":[
				{"uid":"0f1fe4e5","assetUid":"bd6a6f4f","ticker":"TMON@","name":"Денежный рынок","lot":1,"currency":"rub",
				 "buyAvailableFlag":true,"forQualInvestorFlag":false,"brand":{"logoName":"tmon.png"}}]}`)
		case strings.HasSuffix(r.URL.Path, "/Bonds") && !bondsFail:
			return ok(`{"instruments":[]}`)
		}
		return &http.Response{StatusCode: http.StatusBadRequest, Header: http.Header{},
			Body: io.NopCloser(strings.NewReader(`{"code":3,"message":"invalid request","description":"30001"}`))}, nil
	}}
	saved := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = saved })

	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// Облигации от прошлой синхронизации: сбой списка их не стирает. Старые акции заменяются целиком.
	at := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	if err := st.ReplaceExchange(ctx, ExchangeBond, []store.ExchangeItem{{UID: "b1", Raw: []byte(`{"uid":"b1","ticker":"SU26238RMFS4","name":"ОФЗ 26238","buyAvailableFlag":true}`), FetchedAt: at}}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceExchange(ctx, ExchangeShare, []store.ExchangeItem{{UID: "delisted", Raw: []byte(`{"uid":"delisted"}`), FetchedAt: at}}); err != nil {
		t.Fatal(err)
	}

	l := New(st, "RUB", logger)
	l.UseToken("token")
	err = l.syncExchange(ctx)
	if err == nil || !strings.Contains(err.Error(), "exchange bond") {
		t.Fatalf("err = %v, want ошибку списка облигаций", err)
	}

	got, err := l.readExchange(ctx, map[string]bool{"sber.png": true})
	if err != nil {
		t.Fatal(err)
	}
	var tickers []string
	for _, e := range got {
		tickers = append(tickers, e.Kind+":"+e.Ticker)
	}
	if want := "share:SBERP share:SBER bond:SU26238RMFS4 etf:TMON@"; strings.Join(tickers, " ") != want {
		t.Errorf("справочник %v, want %s", tickers, want)
	}
	sber := got[1]
	if sber.UID != "e6123145" || sber.Key != "40d89385" || sber.Name != "Сбер Банк" || sber.Lot != 1 || sber.Currency != "rub" ||
		sber.Logo != "sber.png" || sber.Color != "#309c0b" || !sber.BuyAvailable || sber.ForQual {
		t.Errorf("SBER = %+v", sber)
	}
	// логотип фонда ещё не скачан — пусто.
	if got[3].Logo != "" {
		t.Errorf("TMON@ логотип = %q, want пусто", got[3].Logo)
	}

	// Повторный Sync в тот же день: акции и фонды уже скачаны сегодня, запрашиваются только облигации.
	bondsFail = false
	transport.methods = nil
	if err := l.syncExchange(ctx); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(transport.methods, " "); got != "Bonds" {
		t.Errorf("второй Sync: запросы %q, want Bonds", got)
	}
	transport.methods = nil
	if err := l.syncExchange(ctx); err != nil {
		t.Fatal(err)
	}
	if len(transport.methods) != 0 {
		t.Errorf("третий Sync: запросы %v, want ни одного", transport.methods)
	}

	// Акции скачаны вчера: на следующий день запрашиваются снова.
	yesterday := series.Day(time.Now()).AddDate(0, 0, -1).Format(time.DateOnly)
	if err := st.SaveSyncStates(ctx, []store.SyncState{{Source: exchangeSource, Key: ExchangeShare, SyncedTo: yesterday}}); err != nil {
		t.Fatal(err)
	}
	transport.methods = nil
	if err := l.syncExchange(ctx); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(transport.methods, " "); got != "Shares" {
		t.Errorf("на следующий день: запросы %q, want Shares", got)
	}
}
