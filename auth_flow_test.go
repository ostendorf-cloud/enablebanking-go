// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const authResponse = `{"url":"https://bank.example/auth?x=1","authorization_id":"3f1c0a52-0000-4000-8000-000000000001",` +
	`"psu_id_hash":"abc","extra":true}`

func validAuthRequest() StartAuthRequest {
	return StartAuthRequest{
		ASPSP:       ASPSPRef{Name: "Mock ASPSP", Country: "FI"},
		State:       "state-secret-value",
		RedirectURL: "https://app.example/callback-secret",
		ValidUntil:  time.Date(2027, 1, 2, 3, 4, 5, 0, time.FixedZone("", 2*3600)),
	}
}

func TestStartAuthRequest(t *testing.T) {
	t.Parallel()

	var gotPath, gotMethod, gotContentType string

	var gotBody map[string]any

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod, gotContentType = r.URL.Path, r.Method, r.Header.Get("Content-Type")

		_ = json.NewDecoder(r.Body).Decode(&gotBody)

		_, _ = w.Write([]byte(authResponse))
	}))

	req := validAuthRequest()
	req.PSUType, req.AuthMethod, req.Language, req.PSUID = "personal", "redirect", "de", "psu-1"
	req.Balances, req.TransactionsExtendedHistory = Bool(false), Bool(true)

	got, err := c.StartAuth(context.Background(), req)
	if err != nil {
		t.Fatalf("StartAuth: %v", err)
	}

	if gotPath != "/auth" || gotMethod != http.MethodPost || gotContentType != "application/json" {
		t.Errorf("request = %s %s %s", gotMethod, gotPath, gotContentType)
	}

	access, _ := gotBody["access"].(map[string]any)
	want := map[string]any{
		"valid_until":                   "2027-01-02T03:04:05.000000+02:00",
		"balances":                      false,
		"transactions_extended_history": true,
	}

	if len(access) != len(want) {
		t.Errorf("access = %v, want %v", access, want)
	}

	for k, v := range want {
		if access[k] != v {
			t.Errorf("access[%s] = %v, want %v", k, access[k], v)
		}
	}

	for k, v := range map[string]string{
		"state": req.State, "redirect_url": req.RedirectURL, "psu_type": "personal",
		"auth_method": "redirect", "language": "de", "psu_id": "psu-1",
	} {
		if gotBody[k] != v {
			t.Errorf("body[%s] = %v, want %v", k, gotBody[k], v)
		}
	}

	aspsp, _ := gotBody["aspsp"].(map[string]any)
	if aspsp["name"] != "Mock ASPSP" || aspsp["country"] != "FI" {
		t.Errorf("aspsp = %v", aspsp)
	}

	if got.URL != "https://bank.example/auth?x=1" || got.AuthorizationID == "" || got.PSUIDHash != "abc" {
		t.Errorf("response = %+v", got)
	}

	if string(got.Raw) != authResponse {
		t.Errorf("raw = %s", got.Raw)
	}
}

func TestStartAuthOmitsUnsetFields(t *testing.T) {
	t.Parallel()

	var raw []byte

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ = io.ReadAll(r.Body)

		_, _ = w.Write([]byte(authResponse))
	}))

	if _, err := c.StartAuth(context.Background(), validAuthRequest()); err != nil {
		t.Fatalf("StartAuth: %v", err)
	}

	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}

	for _, k := range []string{"psu_type", "auth_method", "language", "psu_id"} {
		if _, ok := body[k]; ok {
			t.Errorf("body carries %s, want it left out", k)
		}
	}

	access, _ := body["access"].(map[string]any)
	if len(access) != 1 || access["valid_until"] == nil {
		t.Errorf("access = %v, want only valid_until", access)
	}
}

func TestStartAuthValidUntilInUTC(t *testing.T) {
	t.Parallel()

	var body struct {
		Access struct {
			ValidUntil string `json:"valid_until"`
		} `json:"access"`
	}

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)

		_, _ = w.Write([]byte(authResponse))
	}))

	req := validAuthRequest()
	req.ValidUntil = time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)

	if _, err := c.StartAuth(context.Background(), req); err != nil {
		t.Fatalf("StartAuth: %v", err)
	}

	if want := "2027-01-02T03:04:05.000000+00:00"; body.Access.ValidUntil != want {
		t.Errorf("valid_until = %s, want %s", body.Access.ValidUntil, want)
	}
}

func TestStartAuthIncompleteResponse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
	}{
		{name: "empty body", body: ``},
		{name: "null", body: `null`},
		{name: "empty object", body: `{}`},
		{name: "empty url", body: `{"url":"","authorization_id":"a"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))

			got, err := c.StartAuth(context.Background(), validAuthRequest())
			if !errors.Is(err, ErrInvalidResponse) {
				t.Fatalf("error = %v, want ErrInvalidResponse", err)
			}

			if got != nil {
				t.Errorf("response = %+v, want nil", got)
			}
		})
	}
}

func TestStartAuthValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mutate  func(*StartAuthRequest)
		wantErr error
	}{
		{name: "missing aspsp name", mutate: func(r *StartAuthRequest) { r.ASPSP.Name = "" }, wantErr: ErrInvalidRequest},
		{name: "missing country", mutate: func(r *StartAuthRequest) { r.ASPSP.Country = "" }, wantErr: ErrInvalidRequest},
		{name: "lower case country", mutate: func(r *StartAuthRequest) { r.ASPSP.Country = "fi" }, wantErr: ErrInvalidCountry},
		{name: "long country", mutate: func(r *StartAuthRequest) { r.ASPSP.Country = "FIN" }, wantErr: ErrInvalidCountry},
		{name: "missing state", mutate: func(r *StartAuthRequest) { r.State = "" }, wantErr: ErrInvalidRequest},
		{name: "missing redirect url", mutate: func(r *StartAuthRequest) { r.RedirectURL = "" }, wantErr: ErrInvalidRequest},
		{name: "zero valid until", mutate: func(r *StartAuthRequest) { r.ValidUntil = time.Time{} }, wantErr: ErrInvalidRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var requests atomic.Int32

			c, tokens := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				requests.Add(1)
			}))

			req := validAuthRequest()
			tt.mutate(&req)

			got, err := c.StartAuth(context.Background(), req)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			if errors.Is(tt.wantErr, ErrInvalidCountry) && !errors.Is(err, ErrInvalidRequest) {
				t.Errorf("error = %v, want ErrInvalidRequest too", err)
			}

			if got != nil {
				t.Errorf("response = %+v, want nil", got)
			}

			if requests.Load() != 0 || tokens.calls.Load() != 0 {
				t.Errorf("%d requests, %d tokens, want none", requests.Load(), tokens.calls.Load())
			}

			valid := validAuthRequest()
			for _, secret := range []string{valid.State, valid.RedirectURL} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("error carries a request value: %v", err)
				}
			}
		})
	}
}

func TestStartAuthErrorCarriesNoValues(t *testing.T) {
	t.Parallel()

	req := validAuthRequest()

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)

		_, _ = w.Write([]byte(`{"code":422,"error":"REDIRECT_URI_NOT_ALLOWED","message":"` + req.RedirectURL +
			`","detail":"` + req.State + `"}`))
	}))

	_, err := c.StartAuth(context.Background(), req)
	if err == nil {
		t.Fatal("want an error")
	}

	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "REDIRECT_URI_NOT_ALLOWED" {
		t.Fatalf("error = %v, want *APIError with the code", err)
	}

	for _, secret := range []string{req.State, req.RedirectURL} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error carries a request value: %v", err)
		}
	}
}

func TestStartAuthAPIError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"code":401,"error":"UNAUTHORIZED_ACCESS"}`, want: ErrUnauthorized},
		{name: "expired session code", status: http.StatusForbidden, body: `{"code":403,"error":"EXPIRED_SESSION"}`, want: ErrConsentExpired},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))

			if _, err := c.StartAuth(context.Background(), validAuthRequest()); !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestStartAuthCancelledContext(t *testing.T) {
	t.Parallel()

	c, _ := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("request must not be sent")
	}))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := c.StartAuth(ctx, validAuthRequest()); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
