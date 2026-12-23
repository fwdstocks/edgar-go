// Package edgar is a lightweight Go client for SEC EDGAR, built in
// production at FwdStocks (https://fwdstocks.com).
//
// It implements the quarterly form index, full filing submission parsing
// (primary XML document and attachments such as 13F information tables),
// XBRL parsing, ticker-to-CIK lookup, and the data.sec.gov JSON APIs
// (company submissions, companyfacts, frames). Every request carries the SEC's
// required User-Agent, goes through one process-wide 10 requests/second
// token bucket (shared by both hosts), and backs off on 429/503.
package edgar

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// BaseURL is the SEC host every EDGAR document lives on.
const BaseURL = "https://www.sec.gov"

// DataURL is the SEC host of the JSON APIs (submissions, companyfacts).
const DataURL = "https://data.sec.gov"

// SEC fair-access policy: at most 10 requests per second per client.
const requestsPerSecond = 10

// maxAttempts bounds retries of a throttled (429) or unavailable (503) request.
const maxAttempts = 5

// ErrNotFound is returned for a 404 (a filing or index that does not exist).
var ErrNotFound = errors.New("edgar: not found")

// StatusError is a non-2xx response that is not retried or not recovered.
type StatusError struct {
	URL    string
	Status int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("edgar: GET %s: HTTP %d", e.URL, e.Status)
}

// limiter is shared by every Client in the process: the SEC limit is per
// client machine, not per Client value.
var limiter = newTokenBucket(requestsPerSecond, time.Now)

// Client fetches EDGAR documents.
type Client struct {
	http      *http.Client
	userAgent string
	baseURL   string
	dataURL   string
	sleep     func(ctx context.Context, d time.Duration) error
	now       func() time.Time
}

// New returns a Client that identifies itself with identity (the contact the
// SEC requires in the User-Agent, EDGAR_IDENTITY).
func New(identity string) *Client {
	return &Client{
		http:      &http.Client{Timeout: 60 * time.Second},
		userAgent: identity,
		baseURL:   BaseURL,
		dataURL:   DataURL,
		sleep:     sleepCtx,
		now:       time.Now,
	}
}

// get fetches path on www.sec.gov; see fetch.
func (c *Client) get(ctx context.Context, path string) ([]byte, error) {
	return c.fetch(ctx, c.baseURL+path)
}

// getData fetches path on data.sec.gov; see fetch.
func (c *Client) getData(ctx context.Context, path string) ([]byte, error) {
	return c.fetch(ctx, c.dataURL+path)
}

// fetch GETs url and returns the body, retrying 429 and 503 with exponential
// backoff (Retry-After when the SEC sends one). Transport-level gzip is
// negotiated and decoded by net/http; a gzip file (the .gz indexes) is
// decompressed here.
func (c *Client) fetch(ctx context.Context, url string) ([]byte, error) {
	backoff := time.Second
	for attempt := 1; ; attempt++ {
		if err := limiter.wait(ctx); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", c.userAgent)
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, fmt.Errorf("edgar: GET %s: %w", url, err)
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()

		switch {
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable:
			if attempt >= maxAttempts {
				return nil, &StatusError{URL: url, Status: resp.StatusCode}
			}
			wait := backoff
			if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
				wait = time.Duration(s) * time.Second
			}
			if err := c.sleep(ctx, wait); err != nil {
				return nil, err
			}
			backoff *= 2
			continue
		case resp.StatusCode == http.StatusNotFound:
			return nil, fmt.Errorf("%w: %s", ErrNotFound, url)
		case resp.StatusCode < 200 || resp.StatusCode > 299:
			return nil, &StatusError{URL: url, Status: resp.StatusCode}
		}
		if readErr != nil {
			return nil, fmt.Errorf("edgar: read %s: %w", url, readErr)
		}
		return gunzipIfCompressed(body)
	}
}

func gunzipIfCompressed(body []byte) ([]byte, error) {
	if len(body) < 2 || body[0] != 0x1f || body[1] != 0x8b {
		return body, nil
	}
	zr, err := gzip.NewReader(bytesReader(body))
	if err != nil {
		return nil, fmt.Errorf("edgar: gzip: %w", err)
	}
	defer zr.Close()
	out, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("edgar: gunzip: %w", err)
	}
	return out, nil
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// tokenBucket admits `rate` requests per second with a burst of `rate`.
type tokenBucket struct {
	mu     sync.Mutex
	rate   float64
	tokens float64
	last   time.Time
	now    func() time.Time
}

func newTokenBucket(rate int, now func() time.Time) *tokenBucket {
	return &tokenBucket{rate: float64(rate), tokens: float64(rate), last: now(), now: now}
}

// reserve takes a token and returns how long the caller must wait for it.
func (b *tokenBucket) reserve() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	b.tokens += now.Sub(b.last).Seconds() * b.rate
	if b.tokens > b.rate {
		b.tokens = b.rate
	}
	b.last = now
	b.tokens--
	if b.tokens >= 0 {
		return 0
	}
	return time.Duration(-b.tokens / b.rate * float64(time.Second))
}

func (b *tokenBucket) wait(ctx context.Context) error {
	d := b.reserve()
	if d <= 0 {
		return nil
	}
	return sleepCtx(ctx, d)
}
