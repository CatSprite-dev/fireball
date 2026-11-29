package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
)

// TargetInput — цель Пропорций из окна: бумага (ключ позиции), выбранный инструмент и доля в процентах
// строкой, как ввёл человек: "33.33" или "33,33"; пусто — долю ещё не ввели.
type TargetInput struct {
	Key    string `json:"key"`
	UID    string `json:"uid"`
	Weight string `json:"weight"`
}

// Target — цель Пропорций для окна.
type Target struct {
	Key      string `json:"key"`
	UID      string `json:"uid"`
	Weight   string `json:"weight"` // доля в процентах, как сохранена
	Ticker   string `json:"ticker"` // тикер из справочника биржи; инструмента там нет — из каталога или ключ
	Name     string `json:"name"`
	Logo     string `json:"logo"` // адрес картинки "/logos/…"; пусто — логотипа нет или он не скачан
	Color    string `json:"color"`
	Currency string `json:"currency"` // валюта инструмента: RUB, CNY, USD
	Kind     string `json:"kind"`     // share, bond, etf
}

// SetTargets сохраняет цели счёта accountID целиком, в их порядке, и в фоне докачивает то, чего им
// не хватает (свечи, курсы, логотипы), и собирает новые данные — окно получит data:updated.
// Каждая доля — от 0 до 100; сумма не проверяется: человек может быть в середине ввода.
// Ошибка — текстом для окна. Обычное обновление не ждёт и не мешает.
func (s *PortfolioService) SetTargets(ctx context.Context, accountID string, targets []TargetInput) error {
	list, err := checkTargets(targets)
	if err != nil {
		return err
	}
	if d := s.data.Load(); d != nil {
		if !slices.ContainsFunc(d.Portfolio.Accounts, func(a load.Account) bool { return a.Account.ID == accountID }) {
			return errors.New("Нет такого счёта")
		}
	}
	if err := s.source.SaveTargets(ctx, accountID, list); err != nil {
		s.logger.Error("save targets failed", "error", err)
		return errors.New("Не удалось сохранить цели")
	}
	go s.refreshTargets(s.background(), accountID)
	return nil
}

// checkTargets — цели для базы: доля числом от 0 до 100 с точкой, одна цель на бумагу.
func checkTargets(targets []TargetInput) ([]load.Target, error) {
	hundred := decimal.NewFromInt(100)
	list := make([]load.Target, 0, len(targets))
	for _, t := range targets {
		if t.Key == "" || t.UID == "" {
			return nil, errors.New("Не выбрана бумага")
		}
		if slices.ContainsFunc(list, func(l load.Target) bool { return l.Key == t.Key }) {
			return nil, errors.New("Бумага уже есть в целях")
		}
		weight := strings.ReplaceAll(strings.TrimSpace(t.Weight), ",", ".")
		if weight != "" {
			w, err := decimal.NewFromString(weight)
			if err != nil || w.IsNegative() || w.GreaterThan(hundred) {
				return nil, fmt.Errorf("Доля %q: нужно число от 0 до 100", t.Weight)
			}
		}
		list = append(list, load.Target{Key: t.Key, UID: t.UID, Weight: weight})
	}
	return list, nil
}

// refreshTargets докачивает недостающее для целей счёта и собирает новые данные.
// Без брокера или сети данные всё равно собираются: цели видны, цены появятся после Sync.
func (s *PortfolioService) refreshTargets(ctx context.Context, accountID string) {
	s.targeting.Lock()
	defer s.targeting.Unlock()
	if err := s.source.SyncTargets(ctx, accountID); err != nil && !errors.Is(err, load.ErrNoToken) {
		s.logger.Warn("targets sync failed, using stored data", "error", err)
	}
	if err := s.publish(ctx); err != nil {
		s.logger.Error("read failed, keeping previous data", "error", err)
	}
}

// Targets — цели счёта accountID в сохранённом порядке. После SetTargets новые цели видны,
// когда придёт data:updated.
func (s *PortfolioService) Targets(ctx context.Context, accountID string) ([]Target, error) {
	d, err := s.current()
	if err != nil {
		return nil, err
	}
	list := d.Targets[accountID]
	result := make([]Target, 0, len(list))
	for _, t := range list {
		e := describe(d, t)
		result = append(result, Target{Key: t.Key, UID: t.UID, Weight: t.Weight, Ticker: e.Ticker, Name: e.Name,
			Logo: e.Logo, Color: e.Color, Currency: e.Currency, Kind: e.Kind})
	}
	return result, nil
}

// described — как показывать инструмент цели.
type described struct {
	Entry    load.ExchangeEntry
	Found    bool // инструмент есть в справочнике биржи
	Ticker   string
	Name     string
	Logo     string // адрес "/logos/…" или пусто
	Color    string
	Currency string
	Kind     string
}

// describe — инструмент цели по справочнику биржи; если его там нет (сняли с торгов, справочник
// ещё не скачан) — тикер, имя и логотип бумаги из каталога, иначе ключ.
func describe(d *load.Data, t load.Target) described {
	i := slices.IndexFunc(d.Exchange, func(e load.ExchangeEntry) bool { return e.UID == t.UID })
	if i >= 0 {
		e := d.Exchange[i]
		r := described{Entry: e, Found: true, Ticker: e.Ticker, Name: e.Name, Color: e.Color, Currency: strings.ToUpper(e.Currency), Kind: e.Kind}
		if e.Logo != "" {
			r.Logo = "/logos/" + e.Logo
		}
		return r
	}
	r := described{Ticker: t.Key}
	if c, ok := d.Catalog[t.Key]; ok {
		r.Ticker, r.Name, r.Color = c.Ticker, c.Name, c.Color
		if c.Logo != "" {
			r.Logo = "/logos/" + c.Logo
		}
	}
	return r
}
