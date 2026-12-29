// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAPIErrorKinds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{name: "expired session", status: 401, body: `{"error":"EXPIRED_SESSION","message":"Session is expired"}`, want: ErrConsentExpired},
		{name: "revoked session", status: 401, body: `{"error":"REVOKED_SESSION"}`, want: ErrConsentRevoked},
		{name: "closed session", status: 401, body: `{"error":"CLOSED_SESSION"}`, want: ErrConsentRevoked},
		{name: "rate limit by code", status: 403, body: `{"error":"ASPSP_RATE_LIMIT_EXCEEDED"}`, want: ErrBankRateLimited},
		{name: "rate limit by status only", status: 429, body: `{}`, want: ErrRateLimited},
		{name: "unauthorized by code", status: 403, body: `{"error":"UNAUTHORIZED_ACCESS"}`, want: ErrUnauthorized},
		{name: "unauthorized by status", status: 401, body: `{}`, want: ErrUnauthorized},
		{name: "access denied", status: 403, body: `{"error":"ACCESS_DENIED","message":"PSU_HEADER_NOT_PROVIDED"}`, want: ErrUnauthorized},
		{name: "bank error", status: 500, body: `{"error":"ASPSP_ERROR"}`, want: ErrBankUnavailable},
		{name: "bank timeout", status: 408, body: `{"error":"ASPSP_TIMEOUT"}`, want: ErrBankUnavailable},
		{name: "bad gateway html", status: 502, body: `<html>bad gateway</html>`, want: ErrBankUnavailable},
		{name: "bare status", status: 422, body: `{}`},
		{name: "missing header", status: 422, body: `{"error":"PSU_HEADER_NOT_PROVIDED"}`, want: ErrPSUHeaderNotProvided},
		{name: "plain 500", status: 500, body: `{"error":"SOMETHING"}`, want: nil},
	}

	kinds := []error{ErrConsentExpired, ErrConsentRevoked, ErrBankRateLimited, ErrPSUHeaderNotProvided, ErrRateLimited, ErrUnauthorized, ErrBankUnavailable}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))

			_, err := c.GetBalances(context.Background(), "account")
			err = fmt.Errorf("fetch: %w", err)

			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("error = %v, want *APIError", err)
			}

			if apiErr.Status != tt.status || apiErr.Op != "get balances" {
				t.Errorf("status = %d, op = %q", apiErr.Status, apiErr.Op)
			}

			for _, kind := range kinds {
				want := errors.Is(kind, tt.want) || (errors.Is(tt.want, ErrBankRateLimited) && errors.Is(kind, ErrRateLimited))
				if got := errors.Is(err, kind); got != want {
					t.Errorf("errors.Is(err, %v) = %t, want %t", kind, got, want)
				}
			}
		})
	}
}

func TestAPIErrorIsNilReceiver(t *testing.T) {
	t.Parallel()

	var apiErr *APIError

	for _, kind := range []error{ErrConsentExpired, ErrRateLimited, ErrUnauthorized, nil} {
		if apiErr.Is(kind) {
			t.Errorf("nil receiver matches %v", kind)
		}
	}
}

func TestRateLimitWaitHint(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		header  string
		generic bool
		want    time.Duration
	}{
		{name: "no header", want: DefaultRateLimitWait},
		{name: "generic fallback", generic: true, want: DefaultRateLimitWait},
		{name: "generic explicit", generic: true, header: "60", want: time.Minute},
		{name: "seconds", header: "120", want: 2 * time.Minute},
		{name: "zero", header: "0", want: 0},
		{name: "unusable", header: "tomorrow", want: DefaultRateLimitWait},
		{name: "negative", header: "-5", want: DefaultRateLimitWait},
		{name: "over cap", header: "99999999999", want: maxRetryAfter},
		{name: "overflow", header: "999999999999999999999999999", want: maxRetryAfter},
		{name: "overflow with suffix", header: "999999999999999999999999999x", want: DefaultRateLimitWait},
		{name: "at cap", header: "86400", want: maxRetryAfter},
		{name: "http date ahead", header: now.Add(90 * time.Second).Format(http.TimeFormat), want: 90 * time.Second},
		{name: "http date far ahead", header: now.Add(72 * time.Hour).Format(http.TimeFormat), want: maxRetryAfter},
		{name: "http date now", header: now.Format(http.TimeFormat), want: DefaultRateLimitWait},
		{name: "http date past", header: now.Add(-time.Hour).Format(http.TimeFormat), want: DefaultRateLimitWait},
		{name: "http date other form", header: now.Add(time.Minute).Format(time.RFC850), want: time.Minute},
		{name: "date not in http form", header: now.Add(time.Minute).Format(time.RFC3339), want: DefaultRateLimitWait},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tt.header != "" {
					w.Header().Set("Retry-After", tt.header)
				}

				w.WriteHeader(http.StatusTooManyRequests)
				if tt.generic {
					return
				}
				_, _ = w.Write([]byte(`{"error":"ASPSP_RATE_LIMIT_EXCEEDED"}`))
			}))
			c.now = func() time.Time { return now }

			err := c.do(context.Background(), call{op: "test", method: http.MethodGet, segments: []string{"x"}}, nil)

			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("error = %v, want *APIError", err)
			}

			if apiErr.RetryAfter != tt.want {
				t.Errorf("RetryAfter = %s, want %s", apiErr.RetryAfter, tt.want)
			}
		})
	}
}

func TestAPIErrorTextCode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		code string
		want string
	}{
		{name: "code shape", code: "ASPSP_ERROR", want: "enablebanking: op: status 400 ASPSP_ERROR"},
		{name: "empty", code: "", want: "enablebanking: op: status 400"},
		{name: "text with newline", code: "BAD\nline two with text", want: "enablebanking: op: status 400"},
		{name: "lower case", code: "bad_code", want: "enablebanking: op: status 400"},
		{name: "leading digit", code: "1BAD", want: "enablebanking: op: status 400"},
		{name: "trailing newline", code: "BAD\n", want: "enablebanking: op: status 400"},
		{name: "longest", code: "A" + strings.Repeat("B", 63), want: "enablebanking: op: status 400 A" + strings.Repeat("B", 63)},
		{name: "too long", code: "A" + strings.Repeat("B", 64), want: "enablebanking: op: status 400"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := &APIError{Op: "op", Status: 400, Code: tt.code}

			if got := err.Error(); got != tt.want {
				t.Errorf("text = %q, want %q", got, tt.want)
			}

			if err.Code != tt.code {
				t.Errorf("Code = %q, want the raw value %q", err.Code, tt.code)
			}
		})
	}
}

func TestAPIErrorTextOmitsDetail(t *testing.T) {
	t.Parallel()

	err := &APIError{Op: "get balances", Status: 400, Code: "WRONG_REQUEST_PARAMETERS", Message: "message-marker", Detail: "iban DE00 secret"}

	const want = "enablebanking: get balances: status 400 WRONG_REQUEST_PARAMETERS"

	text := err.Error()
	if text != want {
		t.Errorf("text = %q, want %q", text, want)
	}

	for _, leak := range []string{"secret", "message-marker"} {
		if strings.Contains(text, leak) {
			t.Errorf("text leaks %q: %s", leak, text)
		}
	}
}
