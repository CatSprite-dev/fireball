package tinvest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// ErrLogoNotFound — у брокера нет такого логотипа. CDN отвечает на это 403 или 404.
var ErrLogoNotFound = errors.New("tinvest: logo not found")

const (
	logoBaseURL  = "https://invest-brands.cdn-tinkoff.ru/"
	maxLogoBytes = 1 << 20
)

// GetLogo скачивает логотип name из brand.logoName ("RU0009024277.png") размером 160 px
// с CDN брокера. Токен на CDN не отправляется.
func (c *Client) GetLogo(ctx context.Context, name string) ([]byte, error) {
	address := logoBaseURL + url.PathEscape(strings.TrimSuffix(name, ".png")+"x160.png")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, fmt.Errorf("logo %s: create request: %w", name, err)
	}
	release, err := c.acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("logo %s: %w", name, err)
	}
	defer release()
	res, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("logo %s: send request: %w", name, err)
	}
	defer res.Body.Close()

	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("logo %s: %w", name, ErrLogoNotFound)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("logo %s: HTTP %d", name, res.StatusCode)
	}
	image, err := io.ReadAll(io.LimitReader(res.Body, maxLogoBytes))
	if err != nil {
		return nil, fmt.Errorf("logo %s: read response: %w", name, err)
	}
	return image, nil
}
