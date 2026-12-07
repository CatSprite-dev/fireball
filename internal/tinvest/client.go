package tinvest

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	headerTrackingID     = "Grpc-Metadata-X-Tracking-Id"
	headerRateLimitReset = "X-Ratelimit-Reset"
	maxAttempts          = 5
	baseBackoff          = 500 * time.Millisecond
	maxBackoff           = 10 * time.Second

	// connectTimeout — сколько ждать соединения (DNS, TCP, TLS); maxConnectAttempts — сколько раз пробовать
	// соединиться: без сети запрос сдаётся за ~10 с, а не за maxAttempts попыток по 30 с.
	connectTimeout     = 5 * time.Second
	maxConnectAttempts = 2
)

type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
	limiter    *Limiter
	logger     *slog.Logger
	// semaphore — единственное ограничение одновременных запросов к брокеру (API и логотипы):
	// load запускает запросы шага Sync сразу все и опирается на него, своих лимитов не заводит.
	semaphore   chan struct{}
	backoffBase time.Duration
}

// Option — настройка клиента в New.
type Option func(*Client)

// WithTransport — ходить через rt вместо connectTransport (тесты подставляют брокера).
func WithTransport(rt http.RoundTripper) Option {
	return func(c *Client) { c.httpClient.Transport = rt }
}

func New(token string, logger *slog.Logger, opts ...Option) *Client {
	c := &Client{
		baseURL:     "https://invest-public-api.tbank.ru/rest/tinkoff.public.invest.api.contract.v1",
		token:       token,
		httpClient:  &http.Client{Timeout: 30 * time.Second, Transport: connectTransport},
		limiter:     NewLimiter(),
		logger:      logger.With("component", "tinvest"),
		semaphore:   make(chan struct{}, 10), // не больше 10 запросов одновременно
		backoffBase: baseBackoff,
	}
	for _, opt := range opts {
		opt(c)
	}
	if rootCAsErr != nil {
		rootCAsLogged.Do(func() { c.logger.Error("trusted certificates", "error", rootCAsErr) })
	}
	return c
}

// connectTransport — стандартный транспорт Go с connectTimeout на соединение и TLS, общий для всех
// клиентов (один пул соединений). Общий Timeout клиента (30 с) остаётся для больших ответов.
// Доверяет системным корням и встроенным сертификатам Минцифры (rootCAs); систему не трогает.
// rootCAsErr — что не удалось при сборке корней, New пишет это в лог один раз.
var (
	connectTransport, rootCAsErr = newConnectTransport()
	rootCAsLogged                sync.Once
)

func newConnectTransport() (*http.Transport, error) {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = (&net.Dialer{Timeout: connectTimeout}).DialContext
	t.TLSHandshakeTimeout = connectTimeout
	pool, err := rootCAs()
	if pool != nil {
		t.TLSClientConfig = &tls.Config{RootCAs: pool}
	}
	return t, err
}

func (c *Client) DoRequest(ctx context.Context, method string, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%s: marshal request: %w", method, err)
	}

	connectFails := 0
	for attempt := 1; ; attempt++ {
		data, retryAfter, err := c.doOnce(ctx, method, body)
		if err == nil {
			return data, nil
		}
		if isConnectError(err) {
			connectFails++
		}
		if attempt >= maxAttempts || connectFails >= maxConnectAttempts || !c.retryable(ctx, err) {
			return nil, err
		}

		wait := retryAfter
		if wait == 0 {
			wait = backoff(c.backoffBase, attempt)
		}
		c.logger.Warn("request failed, retrying",
			"method", method, "attempt", attempt, "wait", wait, "error", err)

		if err := sleep(ctx, wait); err != nil {
			return nil, fmt.Errorf("%s: wait before retry: %w", method, err)
		}
	}
}

func (c *Client) doOnce(ctx context.Context, method string, body []byte) ([]byte, time.Duration, error) {
	waitStart := time.Now()
	if err := c.limiter.Wait(ctx, method); err != nil {
		return nil, 0, fmt.Errorf("%s: rate limit: %w", method, err)
	}
	if waited := time.Since(waitStart); waited > 100*time.Millisecond {
		c.logger.Debug("rate limit wait", "method", method, "waited", waited)
	}

	release, err := c.acquire(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", method, err)
	}
	defer release()

	url := c.baseURL + "." + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("%s: create request: %w", method, err)
	}
	req.Header.Add("Content-Type", "application/json")
	req.Header.Add("Accept", "application/json")
	req.Header.Add("Authorization", "Bearer "+c.token)

	start := time.Now()
	res, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: send request: %w", method, err)
	}
	defer res.Body.Close()

	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: read response: %w", method, err)
	}

	c.logger.Debug("request",
		"method", method,
		"status", res.StatusCode,
		"duration", time.Since(start),
		"bytes", len(data),
		"tracking_id", res.Header.Get(headerTrackingID),
	)

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var retryAfter time.Duration
		if res.StatusCode == http.StatusTooManyRequests {
			retryAfter = parseResetSeconds(res.Header.Get(headerRateLimitReset))
		}
		return nil, retryAfter, fmt.Errorf("%s: %w", method, newAPIError(res, data))
	}

	return data, 0, nil
}

// acquire занимает место в semaphore; release его освобождает.
func (c *Client) acquire(ctx context.Context) (release func(), err error) {
	select {
	case c.semaphore <- struct{}{}:
		return func() { <-c.semaphore }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for slot: %w", ctx.Err())
	}
}

func (c *Client) retryable(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	if errors.Is(err, ErrUnknownMethod) || IsCertificateError(err) {
		return false
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == http.StatusTooManyRequests || apiErr.StatusCode >= 500
	}
	return true
}

// isConnectError — до брокера не достучались: DNS, соединение, TLS-рукопожатие.
// Таймаут рукопожатия в net/http — неэкспортируемый тип, узнаётся только по тексту.
func isConnectError(err error) bool {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return true
	}
	return strings.Contains(err.Error(), "TLS handshake timeout")
}

func backoff(base time.Duration, attempt int) time.Duration {
	d := base << (attempt - 1)
	if d > maxBackoff {
		d = maxBackoff
	}
	return rand.N(d)
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func parseResetSeconds(s string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(n) * time.Second
}
