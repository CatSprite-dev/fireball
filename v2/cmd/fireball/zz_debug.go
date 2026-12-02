package main

// Временный разбор ИИС-1 по свежим сырым операциям брокера. Удаляется после разбора.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

func init() {
	if os.Getenv("ZZ_DEBUG") == "" {
		return
	}
	if err := zzDebug(); err != nil {
		fmt.Println("ERROR:", err)
		os.Exit(1)
	}
	os.Exit(0)
}

type zzMoney struct {
	Currency string `json:"currency"`
	Units    string `json:"units"`
	Nano     int64  `json:"nano"`
}

func (m zzMoney) dec() decimal.Decimal {
	u, _ := decimal.NewFromString(m.Units)
	if m.Units == "" {
		u = decimal.Zero
	}
	return u.Add(decimal.New(m.Nano, -9))
}

func zzDebug() error {
	_ = godotenv.Load()
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := tinvest.New(os.Getenv("T_INVEST_TOKEN_ALL"), logger)
	msk := time.FixedZone("MSK", 3*60*60)

	accounts, err := client.GetAccounts(ctx, tinvest.AccountStatusAll)
	if err != nil {
		return err
	}
	var acc tinvest.Account
	for _, a := range accounts {
		fmt.Printf("счёт …%s %q тип=%s статус=%s открыт=%s закрыт=%s\n", a.ID[len(a.ID)-4:], a.Name, a.Type, a.Status, a.OpenedDate.Format(time.DateOnly), a.ClosedDate.Format(time.DateOnly))
		if a.Name == "ИИС" && a.Status == string(tinvest.AccountStatusClosed) {
			acc = a
		}
	}
	if acc.ID == "" {
		return fmt.Errorf("закрытый ИИС не найден")
	}
	fmt.Printf("\nИИС-1: …%s, открыт %s, закрыт %s\n", acc.ID[len(acc.ID)-4:], acc.OpenedDate.Format(time.DateOnly), acc.ClosedDate.Format(time.DateOnly))

	// 1. свежий запрос: все операции, без фильтров по статусу и виду, страницами по курсору
	from := time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Now()
	var raw []map[string]json.RawMessage
	cursor := ""
	for {
		req := map[string]any{"accountId": acc.ID, "from": from, "to": to, "limit": 1000}
		if cursor != "" {
			req["cursor"] = cursor
		}
		data, err := client.DoRequest(ctx, "OperationsService/GetOperationsByCursor", req)
		if err != nil {
			return err
		}
		var page struct {
			HasNext    bool                         `json:"hasNext"`
			NextCursor string                       `json:"nextCursor"`
			Items      []map[string]json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(data, &page); err != nil {
			return err
		}
		raw = append(raw, page.Items...)
		if !page.HasNext {
			break
		}
		cursor = page.NextCursor
	}

	type op struct {
		ID, ParentID, Type, State, Name, Description, Ticker, InstrumentKind string
		Date                                                                 time.Time
		Payment                                                              zzMoney
		Children                                                             []json.RawMessage
		Raw                                                                  map[string]json.RawMessage
	}
	str := func(m map[string]json.RawMessage, k string) string {
		var s string
		_ = json.Unmarshal(m[k], &s)
		return s
	}
	var ops []op
	fields := map[string]bool{}
	for _, m := range raw {
		for k := range m {
			fields[k] = true
		}
		o := op{ID: str(m, "id"), ParentID: str(m, "parentOperationId"), Type: str(m, "type"), State: str(m, "state"),
			Name: str(m, "name"), Description: str(m, "description"), Ticker: str(m, "ticker"), InstrumentKind: str(m, "instrumentKind"), Raw: m}
		_ = json.Unmarshal(m["date"], &o.Date)
		_ = json.Unmarshal(m["payment"], &o.Payment)
		_ = json.Unmarshal(m["childOperations"], &o.Children)
		ops = append(ops, o)
	}
	var fieldList []string
	for k := range fields {
		fieldList = append(fieldList, k)
	}
	slices.Sort(fieldList)
	fmt.Printf("поля в ответе: %s\n", strings.Join(fieldList, " "))

	// 2. статистика
	fmt.Printf("\nвсего операций: %d\n", len(ops))
	byState := map[string]int{}
	children := 0
	for _, o := range ops {
		byState[o.State]++
		children += len(o.Children)
	}
	fmt.Println("по статусам:", byState, " дочерних операций всего:", children)
	line := func(o op) string {
		return fmt.Sprintf("%s  %-40s %-26s %14s %s  id=%q parent=%q %s | %s | %s", o.Date.In(msk).Format("2006-01-02 15:04:05"), o.Type, o.State, o.Payment.dec().StringFixed(2), o.Payment.Currency, o.ID, o.ParentID, o.Ticker, o.Name, o.Description)
	}
	fmt.Println("\nбез ID:")
	for _, o := range ops {
		if o.ID == "" {
			fmt.Println(" ", line(o))
		}
	}
	type key struct{ typ, cur string }
	sums := map[key]decimal.Decimal{}
	counts := map[key]int{}
	for _, o := range ops {
		if o.State != "OPERATION_STATE_EXECUTED" {
			continue
		}
		k := key{o.Type, o.Payment.Currency}
		sums[k] = sums[k].Add(o.Payment.dec())
		counts[k]++
	}
	var keys []key
	for k := range sums {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b key) int { return strings.Compare(a.typ+a.cur, b.typ+b.cur) })
	fmt.Println("\nсумма payment по типам (только EXECUTED):")
	for _, k := range keys {
		fmt.Printf("  %-40s %-4s %4d шт. %14s\n", k.typ, k.cur, counts[k], sums[k].StringFixed(2))
	}
	total := map[string]decimal.Decimal{}
	totalAll := map[string]decimal.Decimal{}
	for _, o := range ops {
		totalAll[o.Payment.Currency] = totalAll[o.Payment.Currency].Add(o.Payment.dec())
		if o.State == "OPERATION_STATE_EXECUTED" {
			total[o.Payment.Currency] = total[o.Payment.Currency].Add(o.Payment.dec())
		}
	}
	fmt.Println("\nостаток по валютам, только EXECUTED (с ID и без):")
	for c, v := range total {
		fmt.Printf("  %s %s\n", c, v.StringFixed(2))
	}
	executedWithID := map[string]decimal.Decimal{}
	for _, o := range ops {
		if o.State == "OPERATION_STATE_EXECUTED" && o.ID != "" {
			executedWithID[o.Payment.Currency] = executedWithID[o.Payment.Currency].Add(o.Payment.dec())
		}
	}
	fmt.Println("остаток по валютам, EXECUTED с ID (то, что мы сохраняем):")
	for c, v := range executedWithID {
		fmt.Printf("  %s %s\n", c, v.StringFixed(2))
	}
	fmt.Println("остаток по валютам, все операции любого статуса:")
	for c, v := range totalAll {
		fmt.Printf("  %s %s\n", c, v.StringFixed(2))
	}
	fmt.Println("\nне EXECUTED:")
	for _, o := range ops {
		if o.State != "OPERATION_STATE_EXECUTED" {
			fmt.Println(" ", line(o))
		}
	}
	fmt.Println("\nс дочерними операциями:")
	for _, o := range ops {
		if len(o.Children) > 0 {
			fmt.Println(" ", line(o))
			for _, c := range o.Children {
				fmt.Println("     child:", string(c))
			}
		}
	}

	// 3. сравнение с базой
	st, err := store.Open(ctx, os.Getenv("FIREBALL_DB"), logger)
	if err != nil {
		return err
	}
	defer st.Close()
	rows, err := st.Operations(ctx, acc.ID)
	if err != nil {
		return err
	}
	inDB := map[string][]byte{}
	for _, r := range rows {
		inDB[r.ID] = r.Raw
	}
	fresh := map[string]bool{}
	withID := 0
	for _, o := range ops {
		if o.ID != "" {
			withID++
		}
	}
	fmt.Printf("\nв базе %d операций ИИС-1, у брокера %d (из них с ID %d)\n", len(rows), len(ops), withID)
	fmt.Println("у брокера есть, в базе нет:")
	for _, o := range ops {
		if o.ID == "" {
			continue
		}
		fresh[o.ID] = true
		if _, ok := inDB[o.ID]; !ok {
			fmt.Println(" ", line(o))
		}
	}
	fmt.Println("в базе есть, у брокера нет:")
	for id, r := range inDB {
		if !fresh[id] {
			fmt.Println(" ", id, string(r))
		}
	}
	fmt.Println("есть и там и там, но отличаются статус, сумма или дата:")
	for _, o := range ops {
		r, ok := inDB[o.ID]
		if o.ID == "" || !ok {
			continue
		}
		var db tinvest.Operation
		_ = json.Unmarshal(r, &db)
		dbPay := zzMoney{db.Payment.Currency, db.Payment.Units, int64(db.Payment.Nano)}
		if db.State != o.State || !dbPay.dec().Equal(o.Payment.dec()) || !db.Date.Equal(o.Date) {
			fmt.Printf("  %s | база: %s %s %s\n", line(o), db.State, dbPay.dec().StringFixed(2), db.Date.In(msk).Format(time.DateTime))
		}
	}

	// наша книга: рубли счёта на сегодня
	d, err := load.New(st, baseCurrency, logger).Read(ctx)
	if err != nil {
		return err
	}
	evs := ledger.Filter(d.Portfolio.Events, []string{acc.ID})
	cash := ledger.CashHistory(evs, baseCurrency)
	fmt.Printf("\nнаша книга: событий %d, рубли на сегодня %s; у брокера в BrokerCash %s\n", len(evs), cash.At(time.Now()).StringFixed(2), d.BrokerCash[acc.ID].StringFixed(2))

	// 4. январь 2025 целиком
	fmt.Println("\nвсе операции ИИС-1 за 01.01.2025–31.01.2025:")
	jan := slices.Clone(ops)
	slices.SortFunc(jan, func(a, b op) int { return a.Date.Compare(b.Date) })
	for _, o := range jan {
		if t := o.Date.In(msk); t.Year() == 2025 && t.Month() == time.January {
			fmt.Println(" ", line(o))
		}
	}
	return nil
}
