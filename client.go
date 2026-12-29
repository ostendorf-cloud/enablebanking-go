// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ProductionURL is the base URL of the Enable Banking API. Whether sandbox applications use
// another host is not verified. Point WithBaseURL elsewhere for a test server.
const ProductionURL = "https://api.enablebanking.com"

// maxResponseBytes limits decoding. Read one extra byte to detect oversized successes.
const maxResponseBytes = 32 << 20

// TokenSource creates the bearer token for a request. *Signer implements it.
type TokenSource interface {
	Token(ttl time.Duration) (string, error)
}

// Client talks to the Enable Banking API. It holds no state beyond a cached token. It is safe
// for concurrent use. A zero Client is not usable, create one with New.
type Client struct {
	baseURL   *url.URL
	http      *http.Client
	tokens    TokenSource
	tokenTTL  time.Duration
	logger    *slog.Logger
	userAgent string
	now       func() time.Time

	mu           sync.Mutex
	token        string
	tokenRefresh time.Time
}

// Option configures a Client.
type Option func(*Client) error

// WithBaseURL sets the base URL, for example the URL of an httptest server. The scheme must be
// https. Plain http is accepted only for a loopback host: 127.0.0.1, ::1 or localhost. A URL
// with user information, a query or a fragment is rejected.
func WithBaseURL(raw string) Option {
	return func(c *Client) error {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil ||
			strings.ContainsAny(raw, "?#") {
			return errors.New("enablebanking: invalid base URL")
		}

		switch u.Scheme {
		case "https":
		case "http":
			if !isLoopbackHost(u.Hostname()) {
				return errors.New("enablebanking: invalid base URL: http is allowed for a loopback host only")
			}
		default:
			return errors.New("enablebanking: invalid base URL: scheme must be https")
		}

		c.baseURL = u

		return nil
	}
}

func isLoopbackHost(host string) bool {
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}

// WithHTTPClient sets the HTTP client. The default is a client with a 30 second timeout that
// does not follow redirects. A client passed here should not follow them either: set its
// CheckRedirect to return http.ErrUseLastResponse, so a 3xx response comes back as an APIError.
// Calls with PSU headers always stop redirects on a copy of the supplied client.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) error {
		if h == nil {
			return errors.New("enablebanking: nil HTTP client")
		}

		c.http = h

		return nil
	}
}

// WithLogger sets a logger. The client logs the operation, status and duration of each call
// and never a token, an identifier or a body. The default discards everything.
func WithLogger(l *slog.Logger) Option {
	return func(c *Client) error {
		if l == nil {
			return errors.New("enablebanking: nil logger")
		}

		c.logger = l

		return nil
	}
}

// WithTokenTTL sets the lifetime of the tokens the client asks for. It is at least one second and
// at most MaxTokenTTL.
func WithTokenTTL(ttl time.Duration) Option {
	return func(c *Client) error {
		if ttl < minTokenTTL || ttl > MaxTokenTTL {
			return fmt.Errorf("%w: %s", ErrInvalidTTL, ttl)
		}

		c.tokenTTL = ttl

		return nil
	}
}

// New returns a Client that authenticates with tokens from the source.
func New(tokens TokenSource, opts ...Option) (*Client, error) {
	if tokens == nil {
		return nil, errors.New("enablebanking: nil token source")
	}

	base, err := url.Parse(ProductionURL)
	if err != nil {
		return nil, fmt.Errorf("enablebanking: parse default base URL: %w", err)
	}

	c := &Client{
		baseURL: base,
		http: &http.Client{
			Timeout: 30 * time.Second,
			// A redirect is returned as it is, so it surfaces as an APIError.
			CheckRedirect: stopRedirect,
		},
		tokens:    tokens,
		tokenTTL:  DefaultTokenTTL,
		logger:    slog.New(slog.DiscardHandler),
		userAgent: "enablebanking-go",
		now:       time.Now,
	}

	for _, opt := range opts {
		if err := opt(c); err != nil {
			return nil, err
		}
	}

	return c, nil
}

// call describes one request.
type call struct {
	// op names the operation in errors and logs. It is a fixed text, never user data.
	op     string
	method string
	// segments is the path below the base URL, one element per segment.
	segments []string
	query    url.Values
	body     any
	psu      PSUHeaders
}

func stopRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// do sends the request and decodes a success response into out, when out is not nil.
func (c *Client) do(ctx context.Context, cl call, out any) error {
	started := c.now()

	status, err := c.send(ctx, cl, out)

	c.logger.LogAttrs(ctx, slog.LevelDebug, "enablebanking request",
		slog.String("op", cl.op),
		slog.Int("status", status),
		slog.Duration("duration", c.now().Sub(started)),
		slog.Bool("ok", err == nil),
	)

	return err
}

func (c *Client) send(ctx context.Context, cl call, out any) (int, error) {
	req, err := c.newRequest(ctx, cl)
	if err != nil {
		return 0, err
	}

	client := c.http
	if cl.psu != (PSUHeaders{}) {
		local := *client
		local.CheckRedirect = stopRedirect
		client = &local
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, cl.transportError(err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusUnauthorized {
		c.dropToken(strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "))
	}

	success := resp.StatusCode >= 200 && resp.StatusCode <= 299
	limit := int64(maxResponseBytes)
	if success && out != nil {
		limit++
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return resp.StatusCode, cl.transportError(err)
	}

	if !success {
		return resp.StatusCode, cl.newAPIError(resp, body, c.now())
	}

	if len(body) > maxResponseBytes {
		return resp.StatusCode, fmt.Errorf("enablebanking: %s: response too large: %w", cl.op, ErrInvalidResponse)
	}

	// An empty success body, for example a 204, has nothing to decode.
	if out == nil || len(bytes.TrimSpace(body)) == 0 {
		return resp.StatusCode, nil
	}

	if err := decodeJSON(cl.op, body, out); err != nil {
		return resp.StatusCode, err
	}

	return resp.StatusCode, nil
}

// decodeJSON decodes data into out. A failure gives a fixed text and wraps ErrInvalidResponse.
func decodeJSON(op string, data []byte, out any) error {
	if err := json.Unmarshal(data, out); err != nil {
		return decodeError(op, err)
	}

	return nil
}

// decodeError maps an error of the JSON decoder to a text without any byte of the body. The
// decoder names the offending character in a syntax error, and a custom unmarshaller can name a
// value, so the cause is dropped and only the kind and the offset stay.
func decodeError(op string, err error) error {
	var (
		syntaxErr *json.SyntaxError
		typeErr   *json.UnmarshalTypeError
	)

	switch {
	case errors.As(err, &syntaxErr):
		return fmt.Errorf("%w: %s: decode response: malformed JSON at offset %d", ErrInvalidResponse, op, syntaxErr.Offset)
	case errors.As(err, &typeErr):
		return fmt.Errorf("%w: %s: decode response: unexpected value type at offset %d", ErrInvalidResponse, op, typeErr.Offset)
	default:
		return fmt.Errorf("%w: %s: decode response: unexpected shape", ErrInvalidResponse, op)
	}
}

// transportError drops the URL and hides protocol errors that may quote response bytes.
// Calls with PSU headers also hide context and network error text. The underlying
// cause stays available through errors.Is and errors.As.
func (cl call) transportError(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}

	var opErr *net.OpError

	if cl.psu == (PSUHeaders{}) && (errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded) || errors.As(err, &opErr)) {
		return fmt.Errorf("enablebanking: %s: %w", cl.op, err)
	}

	return &opaqueError{text: "enablebanking: " + cl.op + ": request failed", cause: err}
}

// opaqueError carries a fixed text and keeps its cause for errors.Is and errors.As.
type opaqueError struct {
	text  string
	cause error
}

func (e *opaqueError) Error() string { return e.text }

func (e *opaqueError) Unwrap() error { return e.cause }

func (c *Client) newRequest(ctx context.Context, cl call) (*http.Request, error) {
	for _, s := range cl.segments {
		if s == "" || s == "." || s == ".." || strings.ContainsAny(s, "/?#") {
			return nil, fmt.Errorf("enablebanking: %s: invalid path segment", cl.op)
		}
	}

	// JoinPath treats its elements as escaped. Escape each segment so it stays one literal
	// path element.
	escaped := make([]string, len(cl.segments))
	for i, s := range cl.segments {
		escaped[i] = url.PathEscape(s)
	}

	u := c.baseURL.JoinPath(escaped...)
	if len(cl.query) > 0 {
		u.RawQuery = cl.query.Encode()
	}

	var body io.Reader

	if cl.body != nil {
		data, err := json.Marshal(cl.body)
		if err != nil {
			return nil, fmt.Errorf("enablebanking: %s: encode request: %w", cl.op, err)
		}

		body = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, cl.method, u.String(), body)
	if err != nil {
		return nil, fmt.Errorf("enablebanking: %s: build request: %w", cl.op, err)
	}

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("enablebanking: %s: %w", cl.op, err)
	}

	token, err := c.bearer()
	if err != nil {
		return nil, fmt.Errorf("enablebanking: %s: create token: %w", cl.op, err)
	}

	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	cl.psu.apply(req.Header)

	if cl.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	return req, nil
}

// bearer returns a cached token and signs a new one once half of its lifetime has passed.
func (c *Client) bearer() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.token != "" && c.now().Before(c.tokenRefresh) {
		return c.token, nil
	}

	token, err := c.tokens.Token(c.tokenTTL)
	if err != nil {
		return "", err
	}

	c.token = token
	c.tokenRefresh = c.now().Add(c.tokenTTL / 2)

	return token, nil
}

// dropToken forgets the cached token, so the next call signs a new one. It does nothing when
// the cache already holds a newer token than the one the failed request used.
func (c *Client) dropToken(used string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.token == used {
		c.token = ""
	}
}

// errorBody is the JSON error body of the API. The API documents detail as any type.
type errorBody struct {
	Message string          `json:"message"`
	Error   string          `json:"error"`
	Detail  json.RawMessage `json:"detail"`
}

func (cl call) newAPIError(resp *http.Response, body []byte, now time.Time) *APIError {
	e := &APIError{Op: cl.op, Status: resp.StatusCode}

	var parsed errorBody
	if json.Unmarshal(body, &parsed) == nil {
		e.Code = parsed.Error
		e.Message = parsed.Message

		// Only a string detail is kept. An object or list detail is dropped.
		var detail string
		if json.Unmarshal(parsed.Detail, &detail) == nil {
			e.Detail = detail
		}
	}

	// Even a plausible code can echo a header. Keep only codes we recognize.
	if cl.psu != (PSUHeaders{}) {
		e.Message, e.Detail = "", ""
		if codeKind(e.Code) == nil {
			e.Code = ""
		}
	}

	if errors.Is(e, ErrRateLimited) {
		if wait, ok := retryAfter(resp.Header.Get("Retry-After"), now); ok {
			e.RetryAfter = wait
		} else {
			e.RetryAfter = DefaultRateLimitWait
		}
	}

	return e
}
