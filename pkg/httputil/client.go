// Package httputil provides HTTP utilities including a retry client
// with exponential backoff, configurable timeouts, and standard headers.
package httputil

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
)

// DefaultClientTimeout is the default HTTP client timeout.
const DefaultClientTimeout = 30 * time.Second

// DefaultMaxRetries is the default number of retry attempts.
const DefaultMaxRetries = 3

// DefaultBaseDelay is the base delay for exponential backoff.
const DefaultBaseDelay = 1 * time.Second

// DefaultMaxDelay is the maximum delay for exponential backoff.
const DefaultMaxDelay = 30 * time.Second

// RequestOptions configures helper HTTP requests.
type RequestOptions struct {
	Headers         map[string]string
	Timeout         time.Duration
	MaxRetries      int
	RejectPrivateIP bool
}

// ValidateFetchURL rejects URL shapes that must never be fetched from untrusted input.
func ValidateFetchURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	if u.User != nil {
		return fmt.Errorf("URL must not contain userinfo")
	}
	if u.Host == "" {
		return fmt.Errorf("URL has no host")
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || net.ParseIP(host) != nil {
		return fmt.Errorf("URL host %q is not allowed", host)
	}
	for _, r := range raw {
		if (r < 0x20 || r == 0x7f) && r != '\t' {
			return fmt.Errorf("URL contains control character U+%04X", r)
		}
	}
	return nil
}

// NewRestyClientWithOptions creates a resty client with optional URL-shape rejection on redirects.
func NewRestyClientWithOptions(timeout time.Duration, maxRetries int, rejectPrivate bool) *resty.Client {
	if timeout <= 0 {
		timeout = DefaultClientTimeout
	}
	if maxRetries <= 0 {
		maxRetries = DefaultMaxRetries
	}

	client := resty.New().
		SetTimeout(timeout).
		SetRetryCount(maxRetries).
		SetRetryWaitTime(DefaultBaseDelay).
		SetRetryMaxWaitTime(DefaultMaxDelay).
		AddRetryCondition(func(r *resty.Response, err error) bool {
			if err != nil {
				return true
			}
			// Retry on 5xx
			return r.StatusCode() >= 500
		})
	if rejectPrivate {
		client.SetRedirectPolicy(func(req *http.Request, via []*http.Request) error {
			if err := ValidateFetchURL(req.URL.String()); err != nil {
				return err
			}
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			return nil
		})
	}
	return client
}

// NewRestyClient creates a resty client with retry and backoff configured.
func NewRestyClient(timeout time.Duration, maxRetries int) *resty.Client {
	return NewRestyClientWithOptions(timeout, maxRetries, false)
}

// GetBytes performs an HTTP GET and returns response bytes.
func GetBytes(ctx context.Context, rawURL string, opts RequestOptions) ([]byte, error) {
	if opts.RejectPrivateIP {
		if err := ValidateFetchURL(rawURL); err != nil {
			return nil, fmt.Errorf("refuse fetch %s: %w", rawURL, err)
		}
	}
	rc := NewRestyClientWithOptions(opts.Timeout, opts.MaxRetries, opts.RejectPrivateIP)
	req := rc.R().SetContext(ctx)
	for k, v := range opts.Headers {
		req.SetHeader(k, v)
	}

	resp, err := req.Get(rawURL)
	if err != nil {
		return nil, fmt.Errorf("get %s: %w", rawURL, err)
	}
	if resp.StatusCode() >= 400 {
		return nil, fmt.Errorf("GET %s: HTTP %d: %s", rawURL, resp.StatusCode(), string(resp.Body()))
	}

	return resp.Body(), nil
}

// PostJSONWithResult posts a JSON payload, optionally decoding a 2xx JSON response into result.
func PostJSONWithResult(ctx context.Context, rawURL string, payload, result any, opts RequestOptions) ([]byte, error) {
	rc := NewRestyClient(opts.Timeout, opts.MaxRetries)
	req := rc.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(payload)

	for k, v := range opts.Headers {
		req.SetHeader(k, v)
	}
	if result != nil {
		req.SetResult(result)
	}

	resp, err := req.Post(rawURL)
	if err != nil {
		return nil, fmt.Errorf("post %s: %w", rawURL, err)
	}
	if resp.StatusCode() >= 400 {
		return nil, fmt.Errorf("POST %s: HTTP %d: %s", rawURL, resp.StatusCode(), string(resp.Body()))
	}

	return resp.Body(), nil
}

// StdHTTPClient returns a plain *http.Client with the given timeout.
// For third-party libraries that require *http.Client (e.g. gofeed, go-github).
func StdHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = DefaultClientTimeout
	}

	return &http.Client{Timeout: timeout}
}
