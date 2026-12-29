// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeTokens is a TokenSource that counts its calls.
type fakeTokens struct {
	calls atomic.Int32
	err   error
}

func (f *fakeTokens) Token(time.Duration) (string, error) {
	n := f.calls.Add(1)
	if f.err != nil {
		return "", f.err
	}

	return "test-token-" + strconv.Itoa(int(n)), nil
}

func newTestClient(t *testing.T, handler http.Handler, opts ...Option) (*Client, *fakeTokens) {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	tokens := &fakeTokens{}

	c, err := New(tokens, append([]Option{WithBaseURL(srv.URL)}, opts...)...)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	return c, tokens
}

func TestNewValidatesOptions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		tokens TokenSource
		opt    Option
	}{
		{name: "nil tokens", tokens: nil},
		{name: "bad base url", tokens: &fakeTokens{}, opt: WithBaseURL("not a url")},
		{name: "nil http client", tokens: &fakeTokens{}, opt: WithHTTPClient(nil)},
		{name: "nil logger", tokens: &fakeTokens{}, opt: WithLogger(nil)},
		{name: "zero ttl", tokens: &fakeTokens{}, opt: WithTokenTTL(0)},
		{name: "ttl over maximum", tokens: &fakeTokens{}, opt: WithTokenTTL(MaxTokenTTL + time.Second)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var opts []Option
			if tt.opt != nil {
				opts = append(opts, tt.opt)
			}

			if _, err := New(tt.tokens, opts...); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestWithTokenTTL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		ttl     time.Duration
		wantErr bool
	}{
		{name: "one second", ttl: time.Second},
		{name: "maximum", ttl: MaxTokenTTL},
		{name: "zero", ttl: 0, wantErr: true},
		{name: "negative", ttl: -time.Minute, wantErr: true},
		{name: "below one second", ttl: 500 * time.Millisecond, wantErr: true},
		{name: "over maximum", ttl: MaxTokenTTL + time.Second, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := New(&fakeTokens{}, WithTokenTTL(tt.ttl))
			if tt.wantErr != errors.Is(err, ErrInvalidTTL) {
				t.Fatalf("error = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestWithBaseURL(t *testing.T) {
	t.Parallel()

	const marker = "url-marker"

	tests := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{name: "https", raw: "https://api.example.com"},
		{name: "https with path", raw: "https://api.example.com/v1"},
		{name: "http ipv4 loopback", raw: "http://127.0.0.1:8080"},
		{name: "http ipv6 loopback", raw: "http://[::1]:8080"},
		{name: "http localhost", raw: "http://localhost:8080"},
		{name: "http other host", raw: "http://" + marker + ".example.com", wantErr: true},
		{name: "http lookalike host", raw: "http://localhost.example.com/" + marker, wantErr: true},
		{name: "unknown scheme", raw: "ftp://" + marker + ".example.com", wantErr: true},
		{name: "no scheme", raw: marker + ".example.com", wantErr: true},
		{name: "no host", raw: "https:///" + marker, wantErr: true},
		{name: "userinfo", raw: "https://user:" + marker + "@api.example.com", wantErr: true},
		{name: "user without password", raw: "https://" + marker + "@api.example.com", wantErr: true},
		{name: "query", raw: "https://api.example.com/?k=" + marker, wantErr: true},
		{name: "empty query marker", raw: "https://api.example.com/?", wantErr: true},
		{name: "fragment", raw: "https://api.example.com/#" + marker, wantErr: true},
		{name: "empty fragment marker", raw: "https://api.example.com/#", wantErr: true},
		{name: "loopback with query", raw: "http://127.0.0.1:8080/?k=" + marker, wantErr: true},
		{name: "unparsable", raw: "https://[::1/" + marker, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := New(&fakeTokens{}, WithBaseURL(tt.raw))
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %t", err, tt.wantErr)
			}

			if err != nil && strings.Contains(err.Error(), marker) {
				t.Errorf("error text carries the URL: %s", err)
			}
		})
	}
}

func TestDoSendsAuthenticatedJSONRequest(t *testing.T) {
	t.Parallel()

	var gotAuth, gotType, gotBody, gotPath, gotQuery string

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotType = r.Header.Get("Content-Type")
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery

		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)

		_, _ = w.Write([]byte(`{"value":"ok"}`))
	}))

	var out struct {
		Value string `json:"value"`
	}

	err := c.do(context.Background(), call{
		op:       "test",
		method:   http.MethodPost,
		segments: []string{"things", "a b"},
		query:    map[string][]string{"q": {"1"}},
		body:     map[string]string{"k": "v"},
	}, &out)
	if err != nil {
		t.Fatalf("do: %v", err)
	}

	if out.Value != "ok" {
		t.Errorf("decoded value = %q", out.Value)
	}

	if gotAuth != "Bearer test-token-1" {
		t.Errorf("authorization = %q", gotAuth)
	}

	if gotType != "application/json" {
		t.Errorf("content type = %q", gotType)
	}

	if gotPath != "/things/a b" || gotQuery != "q=1" {
		t.Errorf("path = %q, query = %q", gotPath, gotQuery)
	}

	if gotBody != `{"k":"v"}` {
		t.Errorf("body = %q", gotBody)
	}
}

func TestDoDoesNotFollowRedirects(t *testing.T) {
	t.Parallel()

	const marker = "location-marker"

	tests := []struct {
		name     string
		status   int
		location func(target string) string
		// wantTransportErr marks a header the HTTP stack itself refuses, before any redirect check.
		wantTransportErr bool
	}{
		{name: "found to other host", status: http.StatusFound, location: func(target string) string { return target + "/" + marker }},
		{name: "permanent redirect", status: http.StatusPermanentRedirect, location: func(target string) string { return target + "/" + marker }},
		{name: "see other", status: http.StatusSeeOther, location: func(target string) string { return target + "/" + marker }},
		{name: "malformed location", status: http.StatusFound, location: func(string) string { return "http://[::1/" + marker + "\x7f" }, wantTransportErr: true},
		{name: "unparsable location", status: http.StatusFound, location: func(string) string { return "http://[::1/" + marker }, wantTransportErr: true},
		{name: "relative location", status: http.StatusFound, location: func(string) string { return "/" + marker }},
		{name: "empty location", status: http.StatusFound, location: func(string) string { return "" }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var followed atomic.Int32

			target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				followed.Add(1)
			}))
			t.Cleanup(target.Close)

			c, tokens := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/things" {
					followed.Add(1)
				}

				if loc := tt.location(target.URL); loc != "" {
					w.Header().Set("Location", loc)
				}

				w.WriteHeader(tt.status)
			}))

			err := c.do(context.Background(), call{op: "test", method: http.MethodGet, segments: []string{"things"}}, nil)

			var apiErr *APIError
			if tt.wantTransportErr {
				if err == nil || errors.As(err, &apiErr) {
					t.Fatalf("error = %v, want a transport error", err)
				}
			} else if !errors.As(err, &apiErr) || apiErr.Status != tt.status {
				t.Fatalf("error = %v, want *APIError with status %d", err, tt.status)
			}

			if strings.Contains(err.Error(), marker) || strings.Contains(err.Error(), target.URL) {
				t.Errorf("error text carries the location: %s", err)
			}

			if got := followed.Load(); got != 0 {
				t.Errorf("%d follow up requests, want none", got)
			}

			if got := tokens.calls.Load(); got != 1 {
				t.Errorf("%d tokens created, want 1", got)
			}
		})
	}
}

func TestDoBodyReadFailure(t *testing.T) {
	t.Parallel()

	const marker = "body-marker"

	tests := []struct {
		name   string
		status int
	}{
		{name: "success status", status: http.StatusOK},
		{name: "error status", status: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Length", "1000")
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(marker))

				_ = http.NewResponseController(w).Flush()

				// Closes the connection before the announced length arrived.
				panic(http.ErrAbortHandler)
			}))

			var out map[string]any

			err := c.do(context.Background(), call{op: "test", method: http.MethodGet, segments: []string{"x"}}, &out)
			if !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("error = %v, want io.ErrUnexpectedEOF in the chain", err)
			}

			var apiErr *APIError
			if errors.As(err, &apiErr) {
				t.Errorf("error = %v, want no *APIError", err)
			}

			for _, leak := range []string{marker, "EOF"} {
				if strings.Contains(err.Error(), leak) {
					t.Errorf("error text carries %q: %s", leak, err)
				}
			}
		})
	}
}

func TestDoRejectsUnsafePathSegments(t *testing.T) {
	t.Parallel()

	c, _ := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("request must not be sent")
	}))

	for _, seg := range []string{"", ".", "..", "a/b", "a?b", "a#b"} {
		t.Run(seg, func(t *testing.T) {
			err := c.do(context.Background(), call{op: "test", method: http.MethodGet, segments: []string{"x", seg}}, nil)
			if err == nil {
				t.Errorf("segment %q accepted", seg)
			}
		})
	}
}

func TestDoErrorDetailTypes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		body       string
		wantDetail string
	}{
		{name: "object detail", body: `{"error":"EXPIRED_SESSION","message":"x","detail":{"a":1}}`},
		{name: "list detail", body: `{"error":"EXPIRED_SESSION","message":"x","detail":["a"]}`},
		{name: "string detail", body: `{"error":"EXPIRED_SESSION","message":"x","detail":"why"}`, wantDetail: "why"},
		{name: "no detail", body: `{"error":"EXPIRED_SESSION","message":"x"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(tt.body))
			}))

			err := c.do(context.Background(), call{op: "test", method: http.MethodGet, segments: []string{"x"}}, nil)
			if !errors.Is(err, ErrConsentExpired) {
				t.Fatalf("error = %v, want ErrConsentExpired", err)
			}

			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("error = %v, want *APIError", err)
			}

			if apiErr.Code != "EXPIRED_SESSION" || apiErr.Message != "x" || apiErr.Detail != tt.wantDetail {
				t.Errorf("code = %q, message = %q, detail = %q", apiErr.Code, apiErr.Message, apiErr.Detail)
			}
		})
	}
}

func TestDoEscapesPathSegments(t *testing.T) {
	t.Parallel()

	tests := []struct {
		segment string
		want    string
	}{
		{segment: "%2e%2e", want: "/x/%252e%252e"},
		{segment: "a%2Fb", want: "/x/a%252Fb"},
		{segment: "100%", want: "/x/100%25"},
		{segment: "x%zz", want: "/x/x%25zz"},
		{segment: "a b", want: "/x/a%20b"},
	}

	for _, tt := range tests {
		t.Run(tt.segment, func(t *testing.T) {
			t.Parallel()

			var got []string

			var mu sync.Mutex

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()

				got = append(got, r.RequestURI)

				_, _ = w.Write([]byte(`{}`))
			}))

			err := c.do(context.Background(), call{op: "test", method: http.MethodGet, segments: []string{"x", tt.segment}}, nil)
			if err != nil {
				t.Fatalf("do: %v", err)
			}

			mu.Lock()
			defer mu.Unlock()

			if len(got) != 1 || got[0] != tt.want {
				t.Errorf("request URIs = %q, want [%q]", got, tt.want)
			}
		})
	}
}

func TestDoCachesTokenUntilHalfLife(t *testing.T) {
	t.Parallel()

	c, tokens := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}), WithTokenTTL(time.Hour))

	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }

	run := func() {
		t.Helper()

		if err := c.do(context.Background(), call{op: "test", method: http.MethodGet, segments: []string{"x"}}, nil); err != nil {
			t.Fatalf("do: %v", err)
		}
	}

	run()
	run()

	if got := tokens.calls.Load(); got != 1 {
		t.Fatalf("token calls before half life = %d, want 1", got)
	}

	now = now.Add(31 * time.Minute)
	run()

	if got := tokens.calls.Load(); got != 2 {
		t.Fatalf("token calls after half life = %d, want 2", got)
	}
}

func TestDoDropsTokenOnUnauthorized(t *testing.T) {
	t.Parallel()

	var requests atomic.Int32

	c, tokens := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) == 1 {
			w.WriteHeader(http.StatusUnauthorized)
		}

		_, _ = w.Write([]byte(`{}`))
	}), WithTokenTTL(time.Hour))

	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }

	cl := call{op: "test", method: http.MethodGet, segments: []string{"x"}}

	if err := c.do(context.Background(), cl, nil); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("first call error = %v, want ErrUnauthorized", err)
	}

	if err := c.do(context.Background(), cl, nil); err != nil {
		t.Fatalf("second call: %v", err)
	}

	if got := tokens.calls.Load(); got != 2 {
		t.Fatalf("token calls = %d, want 2", got)
	}
}

func TestDropTokenKeepsNewerToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		used      string
		wantToken string
	}{
		{name: "same token", used: "t1", wantToken: ""},
		{name: "refreshed meanwhile", used: "t0", wantToken: "t1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, err := New(&fakeTokens{})
			if err != nil {
				t.Fatalf("new client: %v", err)
			}

			c.token = "t1"
			c.dropToken(tt.used)

			if c.token != tt.wantToken {
				t.Errorf("cached token = %q, want %q", c.token, tt.wantToken)
			}
		})
	}
}

func TestDoTokenError(t *testing.T) {
	t.Parallel()

	c, tokens := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("request must not be sent")
	}))

	boom := errors.New("boom")
	tokens.err = boom

	err := c.do(context.Background(), call{op: "test", method: http.MethodGet, segments: []string{"x"}}, nil)
	if !errors.Is(err, boom) {
		t.Fatalf("error = %v, want wrapped boom", err)
	}
}

func TestDoHonorsContext(t *testing.T) {
	t.Parallel()

	c, _ := newTestClient(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := c.do(ctx, call{op: "test", method: http.MethodGet, segments: []string{"x"}}, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want deadline exceeded", err)
	}

	if strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("error names the URL: %v", err)
	}
}

func TestDoRejectsUndecodableSuccessBody(t *testing.T) {
	t.Parallel()

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<html>nope</html>`))
	}))

	var out map[string]any

	if err := c.do(context.Background(), call{op: "test", method: http.MethodGet, segments: []string{"x"}}, &out); err == nil {
		t.Fatal("expected a decode error")
	}
}

func TestDecodeErrorsCarryNoBody(t *testing.T) {
	t.Parallel()

	const marker = "Ωmarker"

	tests := []struct {
		name string
		body string
		call func(c *Client) error
	}{
		{
			name: "shared path syntax error",
			body: `{"a": ` + marker + `}`,
			call: func(c *Client) error {
				var out map[string]any

				return c.do(context.Background(), call{op: "test", method: http.MethodGet, segments: []string{"x"}}, &out)
			},
		},
		{
			name: "shared path type error",
			body: `{"n": "` + marker + `"}`,
			call: func(c *Client) error {
				var out struct {
					N int `json:"n"`
				}

				return c.do(context.Background(), call{op: "test", method: http.MethodGet, segments: []string{"x"}}, &out)
			},
		},
		{
			name: "html body",
			body: `<html>` + marker + `</html>`,
			call: func(c *Client) error {
				var out map[string]any

				return c.do(context.Background(), call{op: "test", method: http.MethodGet, segments: []string{"x"}}, &out)
			},
		},
		{
			name: "aspsps wrong element type",
			body: `["` + marker + `"]`,
			call: func(c *Client) error {
				_, err := c.ListASPSPs(context.Background(), ListASPSPsOptions{})

				return err
			},
		},
		{
			name: "aspsps wrapper of wrong type",
			body: `{"aspsps": "` + marker + `"}`,
			call: func(c *Client) error {
				_, err := c.ListASPSPs(context.Background(), ListASPSPsOptions{})

				return err
			},
		},
		{
			name: "account details of wrong type",
			body: `"` + marker + `"`,
			call: func(c *Client) error {
				_, err := c.GetAccountDetails(context.Background(), "uid")

				return err
			},
		},
		{
			name: "balances wrapper of wrong type",
			body: `{"balances": "` + marker + `"}`,
			call: func(c *Client) error {
				_, err := c.GetBalances(context.Background(), "uid")

				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))

			err := tt.call(c)
			if !errors.Is(err, ErrInvalidResponse) {
				t.Fatalf("error = %v, want ErrInvalidResponse", err)
			}

			for _, leak := range []string{"Ω", "marker", "invalid character", "cannot unmarshal"} {
				if strings.Contains(err.Error(), leak) {
					t.Errorf("error text carries %q: %s", leak, err)
				}
			}
		})
	}
}

func TestDecodeErrorText(t *testing.T) {
	t.Parallel()

	var syntaxOut map[string]any

	syntaxErr := json.Unmarshal([]byte(`{"a": x}`), &syntaxOut)

	var typeOut struct {
		N int `json:"n"`
	}

	typeErr := json.Unmarshal([]byte(`{"n": "x"}`), &typeOut)

	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "syntax error", err: syntaxErr, want: "enablebanking: invalid response: op: decode response: malformed JSON at offset 7"},
		{name: "type error", err: typeErr, want: "enablebanking: invalid response: op: decode response: unexpected value type at offset 9"},
		{name: "other error", err: errors.New("value-marker"), want: "enablebanking: invalid response: op: decode response: unexpected shape"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := decodeError("op", tt.err)
			if !errors.Is(err, ErrInvalidResponse) {
				t.Fatalf("error = %v, want ErrInvalidResponse", err)
			}

			if got := err.Error(); got != tt.want {
				t.Errorf("text = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDoEmptySuccessBody(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "no content", status: http.StatusNoContent},
		{name: "blank body", status: http.StatusOK, body: " \n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))

			var out map[string]any

			if err := c.do(context.Background(), call{op: "test", method: http.MethodDelete, segments: []string{"x"}}, &out); err != nil {
				t.Fatalf("do: %v", err)
			}
		})
	}
}

func TestDoLogsNoSecrets(t *testing.T) {
	t.Parallel()

	const secretBody = "DE89370400440532013000"

	var logs bytes.Buffer

	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"` + secretBody + `","error":"WRONG_REQUEST_PARAMETERS"}`))
	}), WithLogger(logger))

	_ = c.do(context.Background(), call{op: "test op", method: http.MethodGet, segments: []string{"sessions", "session-id-123"}}, nil)

	out := logs.String()
	if !strings.Contains(out, "test op") || !strings.Contains(out, "status=400") {
		t.Errorf("log lacks operation or status: %s", out)
	}

	for _, secret := range []string{"test-token", "session-id-123", secretBody} {
		if strings.Contains(out, secret) {
			t.Errorf("log leaks %q: %s", secret, out)
		}
	}
}

type psuCase struct {
	name string
	psu  *PSUHeaders
	want map[string]string
}

func psuCases() []psuCase {
	return []psuCase{
		{"background", nil, nil},
		{"empty", &PSUHeaders{}, nil},
		{"partial", &PSUHeaders{Accept: "text/plain"}, map[string]string{"Psu-Accept": "text/plain"}},
		{"all", &PSUHeaders{
			IPAddress: "192.0.2.1", UserAgent: "Example/1", Referer: "https://example.com/",
			Accept: "text/html, text/plain", AcceptCharset: "utf-8", AcceptEncoding: "gzip",
			AcceptLanguage: "de, en", GeoLocation: "1.25,-2.5",
		}, map[string]string{
			"Psu-Ip-Address": "192.0.2.1", "Psu-User-Agent": "Example/1", "Psu-Referer": "https://example.com/",
			"Psu-Accept": "text/html, text/plain", "Psu-Accept-Charset": "utf-8", "Psu-Accept-Encoding": "gzip",
			"Psu-Accept-Language": "de, en", "Psu-Geo-Location": "1.25,-2.5",
		}},
	}
}

func checkPSU(t *testing.T, r *http.Request, want map[string]string) {
	t.Helper()
	count := 0
	for k, v := range r.Header {
		if strings.HasPrefix(k, "Psu-") {
			count++
			if expected, ok := want[k]; !ok || len(v) != 1 || v[0] != expected {
				t.Error("wrong PSU header")
			}
		}
	}
	if count != len(want) {
		t.Error("wrong number of PSU headers")
	}
}

func TestConcurrentPSU(t *testing.T) {
	t.Parallel()
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sessions/background":
			checkPSU(t, r, nil)
		case "/sessions/first":
			checkPSU(t, r, map[string]string{"Psu-User-Agent": "one"})
		case "/sessions/second":
			checkPSU(t, r, map[string]string{"Psu-User-Agent": "two"})
		default:
			t.Error("unexpected request")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	var wg sync.WaitGroup
	for id, agent := range map[string]string{"first": "one", "second": "two", "background": ""} {
		wg.Go(func() {
			if c.DeleteSessionWithPSU(context.Background(), id, PSUHeaders{UserAgent: agent}) != nil {
				t.Error("delete failed")
			}
		})
	}
	wg.Wait()
}

func TestPSURedirect(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		checkPSU(t, r, nil)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(target.Close)
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}), WithHTTPClient(&http.Client{}))
	ctx := context.Background()
	err := c.DeleteSessionWithPSU(ctx, "s", PSUHeaders{Accept: "text/plain"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 307 || hits.Load() != 0 {
		t.Fatal("PSU redirect was not stopped")
	}
	if c.DeleteSession(ctx, "s") != nil || hits.Load() != 1 {
		t.Error("ordinary redirect changed")
	}
}

type echoTransport struct{}

func (echoTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, &net.OpError{Op: r.Header.Get("Psu-User-Agent"), Err: context.Canceled}
}

func TestPSUErrors(t *testing.T) {
	t.Parallel()
	const marker = "ECHO_MARKER"
	for _, tc := range []struct {
		name, code string
		transport  bool
	}{
		{"unknown", marker, false}, {"bank", "ASPSP_RATE_LIMIT_EXCEEDED", false}, {"transport", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			h := &http.Client{}
			if tc.transport {
				h.Transport = echoTransport{}
			}
			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				value := r.Header.Get("Psu-User-Agent")
				w.Header().Set("Retry-After", "30")
				w.WriteHeader(http.StatusTooManyRequests)
				_ = json.NewEncoder(w).Encode(errorBody{Error: tc.code, Message: value, Detail: json.RawMessage(strconv.Quote(value))})
			}), WithHTTPClient(h), WithLogger(logger))
			_, err := c.GetBalancesWithPSU(context.Background(), "a", PSUHeaders{UserAgent: marker})
			if err == nil || logs.Len() == 0 || strings.Contains(logs.String()+err.Error(), marker) {
				t.Fatal("missing or unsafe diagnostics")
			}
			if tc.transport {
				var op *net.OpError
				if !errors.Is(err, context.Canceled) || !errors.As(err, &op) {
					t.Error("lost transport cause")
				}
				return
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Status != 429 || apiErr.Op != "get balances" ||
				apiErr.Message != "" || apiErr.Detail != "" || apiErr.RetryAfter != 30*time.Second ||
				!errors.Is(err, ErrRateLimited) {
				t.Fatal("unexpected API error fields")
			}
			if tc.code == marker {
				if apiErr.Code != "" || errors.Is(err, ErrBankRateLimited) {
					t.Error("unknown code retained or misclassified")
				}
			} else if apiErr.Code != tc.code || !errors.Is(err, ErrBankRateLimited) {
				t.Error("lost bank code")
			}
		})
	}
}

func TestResponseSizeLimit(t *testing.T) {
	t.Parallel()

	payload := page("", `{"entry_reference":"first"}`)
	for _, tt := range []struct {
		name    string
		status  int
		padding int
		want    error
	}{
		{"oversized success", http.StatusOK, maxResponseBytes, ErrInvalidResponse},
		{"exact limit", http.StatusOK, maxResponseBytes - len(payload), nil},
		{"oversized error", http.StatusBadGateway, maxResponseBytes, ErrBankUnavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				chunk := strings.Repeat(" ", 32<<10)
				for left := tt.padding; left > 0; left -= len(chunk) {
					if _, err := io.WriteString(w, chunk[:min(left, len(chunk))]); err != nil {
						return
					}
				}
				_, _ = io.WriteString(w, payload)
			}))
			got, err := c.GetTransactions(t.Context(), TransactionsRequest{AccountUID: testAccountUID})
			if !errors.Is(err, tt.want) {
				t.Fatalf("GetTransactions error = %v, want %v", err, tt.want)
			}
			if tt.want == nil && (len(got.Transactions) != 1 || got.Transactions[0].EntryReference != "first") {
				t.Error("expected one transaction at the limit")
			}
		})
	}
}

func TestInterruptedUnauthorized(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	c, tokens := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) == 1 {
			w.Header().Set("Content-Length", "10")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, "short")
			return
		}
		_, _ = io.WriteString(w, "{}")
	}))
	if _, err := c.GetAccountDetails(t.Context(), testAccountUID); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected unexpected EOF, got %v", err)
	}
	if _, err := c.GetAccountDetails(t.Context(), testAccountUID); err != nil {
		t.Fatalf("second request: %v", err)
	}
	if tokens.calls.Load() != 2 || requests.Load() != 2 {
		t.Errorf("got %d signings and %d requests, want two each", tokens.calls.Load(), requests.Load())
	}
}

func TestContextBeforeSigning(t *testing.T) {
	t.Parallel()
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, stop := context.WithDeadline(t.Context(), time.Unix(1, 0))
	t.Cleanup(stop)
	for _, tt := range []struct {
		name    string
		ctx     context.Context
		account string
		want    error
	}{
		{"canceled", canceled, testAccountUID, context.Canceled},
		{"expired", expired, testAccountUID, context.DeadlineExceeded},
		{"invalid account", canceled, "", ErrInvalidRequest},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, tokens := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") }))
			tokens.err = errors.New("signing failed")
			_, err := c.GetAccountDetails(tt.ctx, tt.account)
			if !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
			if got := tokens.calls.Load(); got != 0 {
				t.Errorf("got %d signing calls, want zero", got)
			}
		})
	}
}
