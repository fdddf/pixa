package pixabay

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	imageEndpoint = "https://pixabay.com/api/"
	videoEndpoint = "https://pixabay.com/api/videos/"

	// DefaultRateLimit is Pixabay's documented default: 100 requests / 60s,
	// counted per API key. The client stays just under it on its own.
	DefaultRateLimit  = 100
	DefaultRateWindow = time.Minute
)

// APIError is a non-2xx response from Pixabay. Pixabay returns a plain-text
// description, which is far more useful than the status code alone.
type APIError struct {
	StatusCode int
	Status     string
	Body       string
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	msg := strings.TrimSpace(e.Body)
	if msg == "" {
		msg = e.Status
	}
	switch e.StatusCode {
	case http.StatusBadRequest:
		return fmt.Sprintf("pixabay rejected the request: %s", msg)
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Sprintf("pixabay rejected the API key (%s): %s\nrun `pixa config set-key` with a key from https://pixabay.com/api/docs/", e.Status, msg)
	case http.StatusTooManyRequests:
		return fmt.Sprintf("rate limited by pixabay (%s): %s", e.Status, msg)
	}
	return fmt.Sprintf("pixabay returned %s: %s", e.Status, msg)
}

// RateLimit is the quota state reported by the last response.
type RateLimit struct {
	Limit     int
	Remaining int
	Reset     time.Duration
	At        time.Time
}

// Client talks to the Pixabay REST API. It is safe for concurrent use.
type Client struct {
	key   string
	http  *http.Client
	cache *Cache
	agent string

	// Endpoint overrides, set only by tests.
	imageURL string
	videoURL string

	mu      sync.Mutex
	calls   []time.Time // request timestamps inside the current window
	limit   int
	window  time.Duration
	last    RateLimit
	blocked time.Time // do not send before this instant (set by 429)
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient overrides the underlying HTTP client.
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// WithCache sets the response cache. Pass nil to disable caching.
func WithCache(cache *Cache) Option { return func(c *Client) { c.cache = cache } }

// WithUserAgent sets the User-Agent header.
func WithUserAgent(ua string) Option { return func(c *Client) { c.agent = ua } }

// WithRateLimit overrides the self-imposed request budget.
func WithRateLimit(n int, window time.Duration) Option {
	return func(c *Client) { c.limit, c.window = n, window }
}

// New returns a Client for the given API key.
func New(key string, opts ...Option) *Client {
	c := &Client{
		key:      key,
		imageURL: imageEndpoint,
		videoURL: videoEndpoint,
		http:     &http.Client{Timeout: 30 * time.Second},
		cache:    NewCache(DefaultCacheDir(), CacheTTL),
		agent:    "pixa",
		limit:    DefaultRateLimit,
		window:   DefaultRateWindow,
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// RateLimit reports the quota state from the most recent live request.
func (c *Client) RateLimit() RateLimit {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// reserve blocks until sending another request stays within the budget.
func (c *Client) reserve(ctx context.Context) error {
	for {
		c.mu.Lock()
		now := time.Now()
		cutoff := now.Add(-c.window)
		kept := c.calls[:0]
		for _, t := range c.calls {
			if t.After(cutoff) {
				kept = append(kept, t)
			}
		}
		c.calls = kept

		var wait time.Duration
		if c.blocked.After(now) {
			wait = c.blocked.Sub(now)
		} else if len(c.calls) >= c.limit {
			wait = c.calls[0].Add(c.window).Sub(now) + 50*time.Millisecond
		}
		if wait <= 0 {
			c.calls = append(c.calls, now)
			c.mu.Unlock()
			return nil
		}
		c.mu.Unlock()

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (c *Client) noteHeaders(h http.Header) {
	atoi := func(s string) int { n, _ := strconv.Atoi(s); return n }
	c.mu.Lock()
	defer c.mu.Unlock()
	if v := h.Get("X-RateLimit-Limit"); v != "" {
		c.last.Limit = atoi(v)
	}
	if v := h.Get("X-RateLimit-Remaining"); v != "" {
		c.last.Remaining = atoi(v)
	}
	if v := h.Get("X-RateLimit-Reset"); v != "" {
		c.last.Reset = time.Duration(atoi(v)) * time.Second
	}
	c.last.At = time.Now()
}

// get performs a cached, rate-limited GET and returns the raw body.
func (c *Client) get(ctx context.Context, endpoint string, v url.Values) (body []byte, cached bool, err error) {
	if c.key == "" {
		return nil, false, ErrNoAPIKey
	}
	// The cache key includes the key so responses from a standard key are
	// never served to a full-access key (whose hits carry extra fields).
	cacheKey := endpoint + "?" + v.Encode() + "#" + c.key
	if b, ok := c.cache.Get(cacheKey); ok {
		return b, true, nil
	}

	full := v
	full.Set("key", c.key)
	reqURL := endpoint + "?" + full.Encode()

	const maxAttempts = 3
	for attempt := 1; ; attempt++ {
		if err := c.reserve(ctx); err != nil {
			return nil, false, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return nil, false, err
		}
		req.Header.Set("User-Agent", c.agent)
		req.Header.Set("Accept", "application/json")

		resp, err := c.http.Do(req)
		if err != nil {
			if attempt >= maxAttempts || ctx.Err() != nil {
				return nil, false, err
			}
			select {
			case <-ctx.Done():
				return nil, false, ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		c.noteHeaders(resp.Header)

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			retry := time.Duration(attempt*attempt) * 2 * time.Second
			if s := resp.Header.Get("Retry-After"); s != "" {
				if n, e := strconv.Atoi(s); e == nil {
					retry = time.Duration(n) * time.Second
				}
			} else if resp.StatusCode == http.StatusTooManyRequests && c.last.Reset > 0 {
				retry = c.last.Reset
			}
			if resp.StatusCode == http.StatusTooManyRequests {
				c.mu.Lock()
				c.blocked = time.Now().Add(retry)
				c.mu.Unlock()
			}
			if attempt >= maxAttempts {
				return nil, false, &APIError{StatusCode: resp.StatusCode, Status: resp.Status, Body: string(raw), RetryAfter: retry}
			}
			select {
			case <-ctx.Done():
				return nil, false, ctx.Err()
			case <-time.After(retry):
			}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return nil, false, &APIError{StatusCode: resp.StatusCode, Status: resp.Status, Body: string(raw)}
		}
		if readErr != nil {
			return nil, false, readErr
		}
		// Terms require caching responses for 24 hours; a failure to write
		// the cache should not fail an otherwise good search.
		_ = c.cache.Put(cacheKey, raw)
		return raw, false, nil
	}
}

// ErrNoAPIKey is returned when no key has been configured.
var ErrNoAPIKey = fmt.Errorf("no Pixabay API key configured\nget a free key at https://pixabay.com/api/docs/ then run: pixa config set-key <key>\n(or set PIXABAY_API_KEY)")

// Search runs one query against the endpoint matching q.Kind.
func (c *Client) Search(ctx context.Context, q Query) (*Result, error) {
	if err := q.Validate(); err != nil {
		return nil, err
	}
	endpoint := c.imageURL
	if q.Kind == KindVideo {
		endpoint = c.videoURL
	}
	raw, cached, err := c.get(ctx, endpoint, q.Values())
	if err != nil {
		return nil, err
	}
	return decodeResult(raw, q, cached)
}

// decodeResult turns a raw API body into a Result, applying the client-side
// filters that Pixabay has no parameters for.
func decodeResult(raw []byte, q Query, cached bool) (*Result, error) {
	page, perPage := q.Page, q.PerPage
	if page < 1 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 20
	}
	res := &Result{Kind: q.Kind, Page: page, PerPage: perPage, Cached: cached}

	if q.Kind == KindVideo {
		var vr videoResponse
		if err := json.Unmarshal(raw, &vr); err != nil {
			return nil, fmt.Errorf("decoding video response: %w", err)
		}
		res.Total, res.TotalHits, res.RawCount = vr.Total, vr.TotalHits, len(vr.Hits)
		for _, h := range vr.Hits {
			if it := h.Item(); q.Keep(it) {
				res.Items = append(res.Items, it)
			}
		}
		return res, nil
	}

	var ir imageResponse
	if err := json.Unmarshal(raw, &ir); err != nil {
		return nil, fmt.Errorf("decoding image response: %w", err)
	}
	res.Total, res.TotalHits, res.RawCount = ir.Total, ir.TotalHits, len(ir.Hits)
	for _, h := range ir.Hits {
		if it := h.Item(); q.Keep(it) {
			res.Items = append(res.Items, it)
		}
	}
	return res, nil
}

// SearchN collects at least n items by walking pages, stopping at the end of
// the result set (Pixabay caps any query at 500 reachable hits).
func (c *Client) SearchN(ctx context.Context, q Query, n int) (*Result, error) {
	if n <= 0 {
		return c.Search(ctx, q)
	}
	if q.PerPage <= 0 {
		q.PerPage = 200
		if n < 200 {
			q.PerPage = max(n, 3)
		}
	}
	if q.Page < 1 {
		q.Page = 1
	}

	out := &Result{Kind: q.Kind, Page: q.Page, PerPage: q.PerPage, Cached: true}
	seen := map[int]bool{}
	for len(out.Items) < n {
		page, err := c.Search(ctx, q)
		if err != nil {
			if len(out.Items) > 0 {
				break // keep what we already have rather than losing the run
			}
			return nil, err
		}
		out.Total, out.TotalHits = page.Total, page.TotalHits
		if !page.Cached {
			out.Cached = false
		}
		for _, it := range page.Items {
			if !seen[it.ID] {
				seen[it.ID] = true
				out.Items = append(out.Items, it)
			}
		}
		// Stop on a short raw page (result set exhausted) or once the next
		// page would run past the reachable ceiling. RawCount is used rather
		// than len(Items) so client-side filters cannot end the walk early.
		if page.RawCount < q.PerPage || q.Page*q.PerPage >= min(page.TotalHits, MaxTotalHits) {
			break
		}
		q.Page++
	}
	if len(out.Items) > n {
		out.Items = out.Items[:n]
	}
	return out, nil
}

// Lookup fetches a single item by ID from the given endpoint kind.
func (c *Client) Lookup(ctx context.Context, kind Kind, id int) (Item, error) {
	res, err := c.Search(ctx, Query{Kind: kind, ID: strconv.Itoa(id)})
	if err != nil {
		return Item{}, err
	}
	if len(res.Items) == 0 {
		return Item{}, fmt.Errorf("no %s found with id %d", kind, id)
	}
	return res.Items[0], nil
}
