package tinvest

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

type Share struct {
	APITradeAvailableFlag bool       `json:"apiTradeAvailableFlag"`
	AssetUID              string     `json:"assetUid"`
	BlockedTcaFlag        bool       `json:"blockedTcaFlag"`
	Brand                 Brand      `json:"brand"`
	BuyAvailableFlag      bool       `json:"buyAvailableFlag"`
	ClassCode             string     `json:"classCode"`
	CountryOfRisk         string     `json:"countryOfRisk"`
	CountryOfRiskName     string     `json:"countryOfRiskName"`
	Currency              string     `json:"currency"`
	DivYieldFlag          bool       `json:"divYieldFlag"`
	Dlong                 Quotation  `json:"dlong"`
	DlongClient           Quotation  `json:"dlongClient"`
	DlongMin              Quotation  `json:"dlongMin"`
	Dshort                Quotation  `json:"dshort"`
	DshortClient          Quotation  `json:"dshortClient"`
	DshortMin             Quotation  `json:"dshortMin"`
	Exchange              string     `json:"exchange"`
	Figi                  string     `json:"figi"`
	First1DayCandleDate   time.Time  `json:"first1dayCandleDate"`
	First1MinCandleDate   time.Time  `json:"first1minCandleDate"`
	ForIisFlag            bool       `json:"forIisFlag"`
	ForQualInvestorFlag   bool       `json:"forQualInvestorFlag"`
	InstrumentExchange    string     `json:"instrumentExchange"`
	IpoDate               time.Time  `json:"ipoDate"`
	Isin                  string     `json:"isin"`
	IssueSize             string     `json:"issueSize"`
	IssueSizePlan         string     `json:"issueSizePlan"`
	LiquidityFlag         bool       `json:"liquidityFlag"`
	Lot                   int        `json:"lot"`
	MinPriceIncrement     Quotation  `json:"minPriceIncrement"`
	Name                  string     `json:"name"`
	Nominal               MoneyValue `json:"nominal"`
	OtcFlag               bool       `json:"otcFlag"`
	PositionUID           string     `json:"positionUid"`
	RealExchange          string     `json:"realExchange"`
	RequiredTests         []string   `json:"requiredTests"`
	Sector                string     `json:"sector"`
	SellAvailableFlag     bool       `json:"sellAvailableFlag"`
	ShareType             string     `json:"shareType"`
	ShortEnabledFlag      bool       `json:"shortEnabledFlag"`
	Ticker                string     `json:"ticker"`
	TradingStatus         string     `json:"tradingStatus"`
	UID                   string     `json:"uid"`
	WeekendFlag           bool       `json:"weekendFlag"`
}

type Bond struct {
	AciValue              MoneyValue   `json:"aciValue"`
	AmortizationFlag      bool         `json:"amortizationFlag"`
	APITradeAvailableFlag bool         `json:"apiTradeAvailableFlag"`
	AssetUID              string       `json:"assetUid"`
	BlockedTcaFlag        bool         `json:"blockedTcaFlag"`
	BondType              string       `json:"bondType"`
	Brand                 Brand        `json:"brand"`
	BuyAvailableFlag      bool         `json:"buyAvailableFlag"`
	CallDate              time.Time    `json:"callDate"`
	ClassCode             string       `json:"classCode"`
	CountryOfRisk         string       `json:"countryOfRisk"`
	CountryOfRiskName     string       `json:"countryOfRiskName"`
	CouponQuantityPerYear int          `json:"couponQuantityPerYear"`
	Currency              string       `json:"currency"`
	Dlong                 Quotation    `json:"dlong"`
	DlongClient           Quotation    `json:"dlongClient"`
	DlongMin              Quotation    `json:"dlongMin"`
	Dshort                Quotation    `json:"dshort"`
	DshortClient          Quotation    `json:"dshortClient"`
	DshortMin             Quotation    `json:"dshortMin"`
	Exchange              string       `json:"exchange"`
	Figi                  string       `json:"figi"`
	First1DayCandleDate   time.Time    `json:"first1dayCandleDate"`
	First1MinCandleDate   time.Time    `json:"first1minCandleDate"`
	FloatingCouponFlag    bool         `json:"floatingCouponFlag"`
	ForIisFlag            bool         `json:"forIisFlag"`
	ForQualInvestorFlag   bool         `json:"forQualInvestorFlag"`
	InitialNominal        MoneyValue   `json:"initialNominal"`
	Isin                  string       `json:"isin"`
	IssueKind             string       `json:"issueKind"`
	IssueSize             string       `json:"issueSize"`
	IssueSizePlan         string       `json:"issueSizePlan"`
	LiquidityFlag         bool         `json:"liquidityFlag"`
	Lot                   int          `json:"lot"`
	MaturityDate          time.Time    `json:"maturityDate"`
	MinPriceIncrement     Quotation    `json:"minPriceIncrement"`
	Name                  string       `json:"name"`
	Nominal               MoneyValue   `json:"nominal"`
	OtcFlag               bool         `json:"otcFlag"`
	PerpetualFlag         bool         `json:"perpetualFlag"`
	PlacementDate         time.Time    `json:"placementDate"`
	PlacementPrice        MoneyValue   `json:"placementPrice"`
	PositionUID           string       `json:"positionUid"`
	Ratings               []BondRating `json:"ratings"`
	RealExchange          string       `json:"realExchange"`
	RequiredTests         []string     `json:"requiredTests"`
	RiskLevel             string       `json:"riskLevel"`
	Sector                string       `json:"sector"`
	SellAvailableFlag     bool         `json:"sellAvailableFlag"`
	ShortEnabledFlag      bool         `json:"shortEnabledFlag"`
	StateRegDate          time.Time    `json:"stateRegDate"`
	SubordinatedFlag      bool         `json:"subordinatedFlag"`
	Ticker                string       `json:"ticker"`
	TradingStatus         string       `json:"tradingStatus"`
	UID                   string       `json:"uid"`
	WeekendFlag           bool         `json:"weekendFlag"`
}

// BondRating — кредитный рейтинг облигации от одного агентства. В контракте его нет, брокер отдаёт.
type BondRating struct {
	AgencyName   string    `json:"agencyName"`
	Forecast     string    `json:"forecast"`
	IsUnderWatch bool      `json:"isUnderWatch"`
	RatingDate   time.Time `json:"ratingDate"`
	RatingLevel  string    `json:"ratingLevel"`
}

type Etf struct {
	APITradeAvailableFlag bool      `json:"apiTradeAvailableFlag"`
	AssetUID              string    `json:"assetUid"`
	BlockedTcaFlag        bool      `json:"blockedTcaFlag"`
	Brand                 Brand     `json:"brand"`
	BuyAvailableFlag      bool      `json:"buyAvailableFlag"`
	ClassCode             string    `json:"classCode"`
	CountryOfRisk         string    `json:"countryOfRisk"`
	CountryOfRiskName     string    `json:"countryOfRiskName"`
	Currency              string    `json:"currency"`
	Dlong                 Quotation `json:"dlong"`
	DlongClient           Quotation `json:"dlongClient"`
	DlongMin              Quotation `json:"dlongMin"`
	Dshort                Quotation `json:"dshort"`
	DshortClient          Quotation `json:"dshortClient"`
	DshortMin             Quotation `json:"dshortMin"`
	Exchange              string    `json:"exchange"`
	Figi                  string    `json:"figi"`
	First1DayCandleDate   time.Time `json:"first1dayCandleDate"`
	First1MinCandleDate   time.Time `json:"first1minCandleDate"`
	FixedCommission       Quotation `json:"fixedCommission"`
	FocusType             string    `json:"focusType"`
	ForIisFlag            bool      `json:"forIisFlag"`
	ForQualInvestorFlag   bool      `json:"forQualInvestorFlag"`
	InstrumentExchange    string    `json:"instrumentExchange"`
	Isin                  string    `json:"isin"`
	LiquidityFlag         bool      `json:"liquidityFlag"`
	Lot                   int       `json:"lot"`
	MinPriceIncrement     Quotation `json:"minPriceIncrement"`
	Name                  string    `json:"name"`
	NumShares             Quotation `json:"numShares"`
	OtcFlag               bool      `json:"otcFlag"`
	PositionUID           string    `json:"positionUid"`
	RealExchange          string    `json:"realExchange"`
	RebalancingFreq       string    `json:"rebalancingFreq"`
	ReleasedDate          time.Time `json:"releasedDate"`
	RequiredTests         []string  `json:"requiredTests"`
	Sector                string    `json:"sector"`
	SellAvailableFlag     bool      `json:"sellAvailableFlag"`
	ShortEnabledFlag      bool      `json:"shortEnabledFlag"`
	Ticker                string    `json:"ticker"`
	TradingStatus         string    `json:"tradingStatus"`
	UID                   string    `json:"uid"`
	WeekendFlag           bool      `json:"weekendFlag"`
}

type getSharesResponse struct {
	Instruments []Share `json:"instruments"`
}

type getBondsResponse struct {
	Instruments []Bond `json:"instruments"`
}

type getBondByResponse struct {
	Instrument Bond `json:"instrument"`
}

type getEtfsResponse struct {
	Instruments []Etf `json:"instruments"`
}

type instrumentsRequest struct {
	InstrumentStatus InstrumentStatus `json:"instrumentStatus"`
}

// GetShares — все акции, которыми можно торговать у брокера (status Base) или все вообще (All).
func (c *Client) GetShares(ctx context.Context, status InstrumentStatus) ([]Share, error) {
	const method = "InstrumentsService/Shares"

	data, err := c.DoRequest(ctx, method, instrumentsRequest{InstrumentStatus: status})
	if err != nil {
		return nil, err
	}

	var response getSharesResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("%s: unmarshal response: %w", method, err)
	}
	return response.Instruments, nil
}

// GetBonds — все облигации, как GetShares.
func (c *Client) GetBonds(ctx context.Context, status InstrumentStatus) ([]Bond, error) {
	const method = "InstrumentsService/Bonds"

	data, err := c.DoRequest(ctx, method, instrumentsRequest{InstrumentStatus: status})
	if err != nil {
		return nil, err
	}

	var response getBondsResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("%s: unmarshal response: %w", method, err)
	}
	return response.Instruments, nil
}

// GetEtfs — все фонды, как GetShares.
func (c *Client) GetEtfs(ctx context.Context, status InstrumentStatus) ([]Etf, error) {
	const method = "InstrumentsService/Etfs"

	data, err := c.DoRequest(ctx, method, instrumentsRequest{InstrumentStatus: status})
	if err != nil {
		return nil, err
	}

	var response getEtfsResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("%s: unmarshal response: %w", method, err)
	}
	return response.Instruments, nil
}

// GetBondBy — карточка одной облигации, в том числе погашенной или снятой с торгов.
func (c *Client) GetBondBy(ctx context.Context, idType InstrumentIDType, classCode, id string) (*Bond, error) {
	const method = "InstrumentsService/BondBy"

	type request struct {
		IDType    InstrumentIDType `json:"idType"`
		ClassCode string           `json:"classCode,omitempty"`
		ID        string           `json:"id"`
	}

	data, err := c.DoRequest(ctx, method, request{IDType: idType, ClassCode: classCode, ID: id})
	if err != nil {
		return nil, err
	}

	var response getBondByResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("%s: unmarshal response: %w", method, err)
	}
	return &response.Instrument, nil
}
