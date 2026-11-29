package tinvest

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestExchangeLists(t *testing.T) {
	var methods, statuses []string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var got struct {
			InstrumentStatus string `json:"instrumentStatus"`
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		methods = append(methods, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
		statuses = append(statuses, got.InstrumentStatus)
		// Сокращённые карточки из живых ответов брокера.
		switch {
		case strings.HasSuffix(r.URL.Path, "/Shares"):
			w.Write([]byte(`{"instruments":[{"uid":"e6123145","assetUid":"40d89385","ticker":"SBER","lot":1,
				"issueSize":"21586948000","ipoDate":null,"buyAvailableFlag":true,"brand":{"logoName":"sber.png"}}]}`))
		case strings.HasSuffix(r.URL.Path, "/Bonds"):
			w.Write([]byte(`{"instruments":[{"uid":"b1","assetUid":"a1","ticker":"SU26238RMFS4","callDate":null,
				"maturityDate":"2041-05-15T00:00:00Z","ratings":[{"agencyName":"АКРА","ratingLevel":"AAA"}]}]}`))
		default:
			w.Write([]byte(`{"instruments":[{"uid":"e1","assetUid":"a2","ticker":"TMON@","numShares":null,"forQualInvestorFlag":true}]}`))
		}
	})
	ctx := context.Background()

	shares, err := c.GetShares(ctx, InstrumentStatusBase)
	if err != nil {
		t.Fatal(err)
	}
	bonds, err := c.GetBonds(ctx, InstrumentStatusBase)
	if err != nil {
		t.Fatal(err)
	}
	etfs, err := c.GetEtfs(ctx, InstrumentStatusBase)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Join(methods, " ") != "Shares Bonds Etfs" || strings.Join(statuses, " ") != strings.Repeat(string(InstrumentStatusBase)+" ", 2)+string(InstrumentStatusBase) {
		t.Errorf("запросы %v со статусами %v", methods, statuses)
	}
	if len(shares) != 1 || shares[0].AssetUID != "40d89385" || shares[0].IssueSize != "21586948000" || !shares[0].BuyAvailableFlag || shares[0].Brand.LogoName != "sber.png" {
		t.Errorf("shares = %+v", shares)
	}
	if len(bonds) != 1 || bonds[0].MaturityDate.Year() != 2041 || !bonds[0].CallDate.IsZero() || len(bonds[0].Ratings) != 1 || bonds[0].Ratings[0].RatingLevel != "AAA" {
		t.Errorf("bonds = %+v", bonds)
	}
	if len(etfs) != 1 || etfs[0].AssetUID != "a2" || !etfs[0].ForQualInvestorFlag {
		t.Errorf("etfs = %+v", etfs)
	}
}
