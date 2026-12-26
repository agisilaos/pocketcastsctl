package pocketcasts

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"pocketcastsctl/internal/retryafter"
	"pocketcastsctl/internal/upnextcache"
)

var ErrNotImplemented = errors.New("not implemented (capture Pocket Casts web endpoints first)")

type Options struct {
	BaseURL     string
	Headers     map[string]string
	HTTP        *http.Client
	TokenSource TokenSource
}

// TokenSource supplies API access tokens and can refresh a rejected token.
// Implementations own persistence; Client never logs or stores token material.
type TokenSource interface {
	AccessToken(context.Context) (string, error)
	ForceRefresh(context.Context) (string, error)
}

type Client struct {
	baseURL     string
	headers     map[string]string
	http        *http.Client
	tokenSource TokenSource
}

func New(opts Options) *Client {
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://play.pocketcasts.com"
	}
	hc := opts.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{
		baseURL:     baseURL,
		headers:     cloneHeaderMap(opts.Headers),
		http:        hc,
		tokenSource: opts.TokenSource,
	}
}

func (c *Client) Queue(ctx context.Context) ([]QueueItem, error) {
	_ = ctx
	return nil, ErrNotImplemented
}

func (c *Client) baseRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	// Appending the endpoint inside a query or fragment can misroute a POST.
	if strings.ContainsAny(c.baseURL, "?#") {
		return nil, errors.New("API base URL must not contain a query or fragment")
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	applyDefaultAPIHeaders(req.Header, c.headers)
	return req, nil
}

func (c *Client) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := c.baseRequest(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	if c.tokenSource != nil {
		token, err := c.tokenSource.AccessToken(ctx)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req, nil
}

// Reject redirects before net/http can replay a list POST at a mutation
// endpoint or expose the Location in an error. Keep the caller's client intact.
type directTransport struct{ http.RoundTripper }

func (t directTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.RoundTripper.RoundTrip(req)
	if err == nil && resp != nil && (resp.StatusCode < 200 || resp.StatusCode >= 300 && resp.StatusCode < 400) {
		if resp.Body != nil {
			resp.Body.Close()
		}
		return nil, retryafter.Wrap(fmt.Errorf("unexpected queue response (HTTP %d)", resp.StatusCode), resp.Header)
	}
	return resp, err
}

func (c *Client) send(req *http.Request) (*http.Response, error) {
	client := *c.http
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	client.Transport = directTransport{transport}
	resp, err := client.Do(req)
	if err == nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
		upnextcache.Invalidate()
	}
	return resp, err
}

// Preserve the underlying status and cause without letting the list retry
// policy repeat a credential exchange or its single authenticated replay.
type terminalError struct{ error }

func (e terminalError) Unwrap() error       { return e.error }
func (terminalError) StopUpNextRetry() bool { return true }

type requestPath uint8

const (
	initialRequest requestPath = iota
	// Entering the refresh path consumes the one replay opportunity even
	// if the token exchange or construction of the replay fails.
	refreshAttempted
)

func (c *Client) do(req *http.Request) (*http.Response, requestPath, error) {
	// Keep the body factory private. Even with an Idempotency-Key header,
	// the transport must not be able to rewind a possibly applied mutation.
	body := req.GetBody
	req.GetBody = nil
	resp, err := c.send(req)
	if err != nil || resp.StatusCode != http.StatusUnauthorized || c.tokenSource == nil || len(resp.Header.Values("Retry-After")) != 0 {
		return resp, initialRequest, err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if err := req.Context().Err(); err != nil {
		return nil, refreshAttempted, err
	}
	token, err := c.tokenSource.ForceRefresh(req.Context())
	if err != nil {
		if errors.Is(err, ErrTokenNotRefreshable) {
			return nil, refreshAttempted, NewHTTPError(http.StatusUnauthorized, "configured API credential was rejected and cannot be refreshed")
		}
		return nil, refreshAttempted, fmt.Errorf("refresh API session after 401: %w", err)
	}
	if err := req.Context().Err(); err != nil {
		return nil, refreshAttempted, err
	}
	retry := req.Clone(req.Context())
	if req.Body != nil {
		if body == nil {
			return nil, refreshAttempted, errors.New("request body cannot be replayed")
		}
		retry.Body, err = body()
		if err != nil {
			return nil, refreshAttempted, fmt.Errorf("replay request after token refresh: %w", err)
		}
	}
	retry.Header.Set("Authorization", "Bearer "+token)
	resp, err = c.send(retry)
	return resp, refreshAttempted, err
}

func cloneHeaderMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		out[k] = v
	}
	return out
}

func (c *Client) debugString() string {
	var keys []string
	for k := range c.headers {
		keys = append(keys, k)
	}
	return fmt.Sprintf("baseURL=%s headers=%v", c.baseURL, keys)
}

func applyDefaultAPIHeaders(h http.Header, user map[string]string) {
	// Mimic the Pocket Casts Web Player requests closely enough to avoid CORS/authorization surprises.
	defaults := map[string]string{
		"Accept":          "*/*",
		"Accept-Language": "en-US,en;q=0.9",
		"Content-Type":    "application/json",
		"Origin":          "https://pocketcasts.com",
		"Referer":         "https://pocketcasts.com/",
		"DNT":             "1",
		"User-Agent":      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36",
		"X-App-Language":  "en",
		"X-User-Region":   "us",
	}
	for k, v := range defaults {
		if h.Get(k) == "" {
			h.Set(k, v)
		}
	}
	for k, v := range user {
		if strings.TrimSpace(k) == "" || strings.TrimSpace(v) == "" {
			continue
		}
		h.Set(k, v)
	}
}
