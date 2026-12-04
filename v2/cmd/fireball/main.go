package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/joho/godotenv"
	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
)

const baseCurrency = "RUB"

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	if err := run(logger); err != nil {
		logger.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	if _, err := os.Stat(".env"); err == nil {
		if err := godotenv.Load(); err != nil {
			return fmt.Errorf("load .env: %w", err)
		}
	}

	// Без токена Sync не сработает и напишет Warn, а цифры посчитаются по базе.
	token := os.Getenv("T_INVEST_TOKEN_ALL")
	if token == "" {
		logger.Warn("T_INVEST_TOKEN_ALL is not set, using stored data only")
	}
	dbPath := os.Getenv("FIREBALL_DB")
	if dbPath == "" {
		return errors.New("FIREBALL_DB environment variable is not set")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return fmt.Errorf("create db dir: %w", err)
	}
	st, err := store.Open(ctx, dbPath, logger)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()

	loader := load.New(st, baseCurrency, logger)
	if token != "" {
		loader.UseToken(token)
	}

	// Тот же путь, что у окна: брокер → база, потом данные из базы.
	if _, err := loader.Sync(ctx, nil); err != nil {
		logger.Warn("sync failed, using stored data", "error", err)
	}
	data, err := loader.Read(ctx)
	if err != nil {
		return err
	}
	return checkAccounts(data.Portfolio)
}

// checkAccounts — главная живая проверка: прибыль по каждому счёту против брокера (стоимость портфеля
// у брокера минус пополнения и выводы). Разница должна быть 0, кроме известных расхождений.
func checkAccounts(p *load.Portfolio) error {
	events, cur := p.Events, p.Currencies
	var sumRealized, sumPaper, sumPayout, sumClearing, sumAccount, sumOvernight, sumOther, sumBroker decimal.Decimal
	fmt.Printf("%-28s %12s %12s %12s %10s %10s %10s %10s %12s %12s %8s\n",
		"счёт", "зафикс.", "бумажная", "выплаты", "клиринг", "счёт", "овернайт", "прочее", "итого", "брокер", "разница")

	for _, d := range p.Accounts {
		evs := ledger.Filter(events, []string{d.Account.ID})
		book := ledger.ByInstrument(evs, cur.ByAsset)
		keys := ledger.PageKeys(evs, cur.ByAsset)

		value := make(map[string]decimal.Decimal)
		qty := make(map[string]decimal.Decimal)
		if d.Portfolio != nil {
			holdings, err := toHoldings(d.Portfolio)
			if err != nil {
				return fmt.Errorf("holdings %s: %w", d.Account.Name, err)
			}
			for _, h := range holdings {
				key, ok := bookKey(h.InstrumentUID, keys, cur)
				if !ok {
					continue
				}
				value[key] = value[key].Add(h.Value())
				qty[key] = qty[key].Add(h.Quantity)
			}
		}

		var trade, realized, paper, payout, clearing, account, overnight, other decimal.Decimal
		for key, f := range book {
			trade = trade.Add(value[key]).Add(f.Bought).Add(f.Sold).Add(f.Fees)
			realized = realized.Add(f.Realized).Add(f.Fees)
			paper = paper.Add(value[key]).Sub(f.Cost)
			payout = payout.Add(f.Income).Add(f.Taxes)
			clearing = clearing.Add(f.Clearing)
			if !f.Quantity.Equal(qty[key]) {
				fmt.Printf("  %s: книга %s, брокер %s\n", key, f.Quantity, qty[key])
			}
		}
		for key, q := range qty {
			if _, ok := book[key]; !ok {
				fmt.Printf("  %s: нет в книге, брокер %s\n", key, q)
			}
		}
		for _, e := range evs {
			noPaper := e.InstrumentUID == "" && e.AssetUID == ""
			if noPaper && (e.OperationKind == ledger.KindFee || e.OperationKind == ledger.KindTax) {
				account = account.Add(e.BaseAmount.Amount)
			}
			switch e.OperationKind {
			case ledger.KindOvernight:
				overnight = overnight.Add(e.BaseAmount.Amount)
			case ledger.KindOther:
				other = other.Add(e.BaseAmount.Amount)
			}
		}

		brokerValue := decimal.Zero
		if d.Portfolio != nil {
			mv := d.Portfolio.TotalAmountPortfolio
			v, err := convert.ToDecimal(mv.Units, mv.Nano)
			if err != nil {
				return fmt.Errorf("portfolio value %s: %w", d.Account.Name, err)
			}
			brokerValue = v
		}
		netIn := decimal.Zero
		for _, e := range evs {
			switch e.OperationKind {
			case ledger.KindDeposit, ledger.KindWithdrawal, ledger.KindTransferIn, ledger.KindTransferOut:
				netIn = netIn.Add(e.BaseAmount.Amount)
			}
		}
		broker := brokerValue.Sub(netIn)

		if !realized.Add(paper).Equal(trade) {
			fmt.Printf("  зафикс. + бумажная = %s, а сделки = %s\n", realized.Add(paper), trade)
		}
		sumRealized, sumPaper, sumPayout = sumRealized.Add(realized), sumPaper.Add(paper), sumPayout.Add(payout)
		sumClearing, sumAccount, sumOvernight = sumClearing.Add(clearing), sumAccount.Add(account), sumOvernight.Add(overnight)
		sumOther = sumOther.Add(other)
		sumBroker = sumBroker.Add(broker)
		printSplit(d.Account.Name, realized, paper, payout, clearing, account, overnight, other, broker)
	}
	printSplit("ИТОГО", sumRealized, sumPaper, sumPayout, sumClearing, sumAccount, sumOvernight, sumOther, sumBroker)
	return nil
}

// bookKey — ключ книги для позиции брокера с инструментом uid: валюта — её код, бумага — ключ из книги
// счёта (keys), если в книге её нет — сам uid. Деньги в базовой валюте — не позиция: false.
func bookKey(uid string, keys map[string]string, cur convert.Currencies) (string, bool) {
	if code, ok := cur.ByUID[uid]; ok {
		return code, code != baseCurrency
	}
	if key, ok := keys[uid]; ok {
		return key, true
	}
	return uid, true
}

func printSplit(name string, realized, paper, payout, clearing, account, overnight, other, broker decimal.Decimal) {
	total := realized.Add(paper).Add(payout).Add(clearing).Add(account).Add(overnight).Add(other)
	fmt.Printf("%-28s %12s %12s %12s %10s %10s %10s %10s %12s %12s %8s\n", name,
		realized.StringFixed(2), paper.StringFixed(2), payout.StringFixed(2), clearing.StringFixed(2), account.StringFixed(2),
		overnight.StringFixed(2), other.StringFixed(2), total.StringFixed(2), broker.StringFixed(2), total.Sub(broker).StringFixed(2))
}
