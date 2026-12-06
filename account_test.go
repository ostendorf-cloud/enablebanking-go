// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	testAccountUID  = "11111111-2222-3333-4444-555555555555"
	testAccountIBAN = "DE89370400440532013000"
)

const accountBody = `{"uid":"` + testAccountUID + `","account_id":{"iban":"` + testAccountIBAN + `"},` +
	`"account_servicer":{"bic_fi":"COBADEFFXXX","name":"Example Bank"},` +
	`"name":"Everyday","details":"Main account","usage":"PRIV","cash_account_type":"CACC",` +
	`"product":"Giro","currency":"EUR","credit_limit":{"currency":"EUR","amount":"500.00"},` +
	`"identification_hash":"abc","extra":{"k":1}}`

func TestGetAccountDetails(t *testing.T) {
	t.Parallel()

	var gotURI, gotMethod, gotAuth string

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURI, gotMethod, gotAuth = r.RequestURI, r.Method, r.Header.Get("Authorization")

		_, _ = w.Write([]byte(accountBody))
	}))

	got, err := c.GetAccountDetails(context.Background(), testAccountUID)
	if err != nil {
		t.Fatalf("GetAccountDetails: %v", err)
	}

	if gotURI != "/accounts/"+testAccountUID+"/details" || gotMethod != http.MethodGet {
		t.Errorf("request = %s %s", gotMethod, gotURI)
	}

	if !strings.HasPrefix(gotAuth, "Bearer test-token-") {
		t.Errorf("authorization header = %q", gotAuth)
	}

	if got.UID != testAccountUID || got.IBAN != testAccountIBAN || got.Name != "Everyday" ||
		got.Currency != "EUR" || got.CashAccountType != "CACC" || got.Usage != "PRIV" ||
		got.Product != "Giro" || got.Details != "Main account" ||
		got.ServicerName != "Example Bank" || got.ServicerBIC != "COBADEFFXXX" {
		t.Errorf("details = %+v", got)
	}

	if got.CreditLimit == nil || got.CreditLimit.Value != "500.00" || got.CreditLimit.Currency != "EUR" {
		t.Errorf("credit limit = %+v", got.CreditLimit)
	}

	if !strings.Contains(string(got.Raw), `"extra":{"k":1}`) {
		t.Errorf("raw = %s", got.Raw)
	}
}

func TestGetAccountDetailsTolerance(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		body      string
		wantOther string
		wantIBAN  string
	}{
		{name: "empty object", body: `{}`},
		{name: "other as object", body: `{"account_id":{"other":{"identification":"12345","scheme_name":"BBAN"}}}`, wantOther: "12345"},
		{name: "other as string", body: `{"account_id":{"other":"12345"}}`, wantOther: "12345"},
		{name: "other of unknown shape", body: `{"account_id":{"iban":"X","other":[1]}}`, wantIBAN: "X"},
		{name: "null credit limit", body: `{"credit_limit":null}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))

			got, err := c.GetAccountDetails(context.Background(), testAccountUID)
			if err != nil {
				t.Fatalf("GetAccountDetails: %v", err)
			}

			if got.OtherID != tt.wantOther || got.IBAN != tt.wantIBAN {
				t.Errorf("other = %q, iban = %q", got.OtherID, got.IBAN)
			}

			if got.CreditLimit != nil {
				t.Errorf("credit limit = %+v, want nil", got.CreditLimit)
			}
		})
	}
}

func TestGetAccountDetailsEmptyResponse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		body    string
		wantErr bool
	}{
		{name: "empty body", body: "", wantErr: true},
		{name: "whitespace body", body: " \n", wantErr: true},
		{name: "null", body: "null", wantErr: true},
		{name: "empty object", body: "{}"},
		{name: "unknown fields only", body: `{"other_field":1}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))

			got, err := c.GetAccountDetails(context.Background(), testAccountUID)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidResponse) {
					t.Fatalf("error = %v, want ErrInvalidResponse", err)
				}

				if got != nil {
					t.Errorf("details = %+v, want nil", got)
				}

				return
			}

			if err != nil || got == nil {
				t.Fatalf("details = %+v, error = %v, want a value", got, err)
			}
		})
	}
}

func TestAccountDetailsRawIsCopy(t *testing.T) {
	t.Parallel()

	src := []byte(`{"uid":"abc","name":"Everyday"}`)
	want := string(src)

	var a AccountDetails
	if err := a.UnmarshalJSON(src); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	for i := range src {
		src[i] = 'x'
	}

	if string(a.Raw) != want {
		t.Errorf("raw = %s, want %s", a.Raw, want)
	}
}

func TestGetAccountDetailsRejectsBadUID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		uid  string
	}{
		{name: "empty", uid: ""},
		{name: "slash", uid: "a/b"},
		{name: "dot dot", uid: ".."},
		{name: "query", uid: "a?b"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var requests atomic.Int32

			c, tokens := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				requests.Add(1)
			}))

			_, err := c.GetAccountDetails(context.Background(), tt.uid)
			if err == nil {
				t.Fatal("error = nil, want one")
			}

			if tt.uid == "" && !errors.Is(err, ErrInvalidRequest) {
				t.Errorf("error = %v, want ErrInvalidRequest", err)
			}

			if requests.Load() != 0 {
				t.Errorf("requests = %d, want 0", requests.Load())
			}

			if tt.uid == "" && tokens.calls.Load() != 0 {
				t.Errorf("tokens signed = %d, want 0", tokens.calls.Load())
			}
		})
	}
}

func TestGetAccountDetailsEscapesUID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		uid  string
		want string
	}{
		{uid: "a b", want: "/accounts/a%20b/details"},
		{uid: "a%2Fb", want: "/accounts/a%252Fb/details"},
	}

	for _, tt := range tests {
		t.Run(tt.uid, func(t *testing.T) {
			t.Parallel()

			got := make(chan string, 1)

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got <- r.RequestURI

				_, _ = w.Write([]byte(`{}`))
			}))

			if _, err := c.GetAccountDetails(context.Background(), tt.uid); err != nil {
				t.Fatalf("GetAccountDetails: %v", err)
			}

			if uri := <-got; uri != tt.want {
				t.Errorf("request URI = %q, want %q", uri, tt.want)
			}
		})
	}
}

func TestGetAccountDetailsMapsUnauthorized(t *testing.T) {
	t.Parallel()

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)

		_, _ = w.Write([]byte(`{"message":"bad token"}`))
	}))

	_, err := c.GetAccountDetails(context.Background(), testAccountUID)
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("error = %v, want ErrUnauthorized", err)
	}
}

func TestGetAccountDetailsErrorsHoldNoIdentifiers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "api error", status: http.StatusNotFound, body: `{"message":"not found"}`},
		{name: "undecodable details", status: http.StatusOK, body: `{"uid":"` + testAccountUID + `","name":{"iban":"` + testAccountIBAN + `"}}`},
		{name: "syntax error", status: http.StatusOK, body: `{"uid":"` + testAccountUID + `",`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)

				_, _ = w.Write([]byte(tt.body))
			}))

			_, err := c.GetAccountDetails(context.Background(), testAccountUID)
			if err == nil {
				t.Fatal("error = nil, want one")
			}

			if strings.Contains(err.Error(), testAccountUID) || strings.Contains(err.Error(), testAccountIBAN) {
				t.Errorf("error holds an identifier: %v", err)
			}
		})
	}
}

func TestGetAccountDetailsHonoursContext(t *testing.T) {
	t.Parallel()

	var requests atomic.Int32

	c, _ := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := c.GetAccountDetails(ctx, testAccountUID)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}

	if err != nil && strings.Contains(err.Error(), testAccountUID) {
		t.Errorf("error holds the uid: %v", err)
	}

	if requests.Load() != 0 {
		t.Errorf("requests = %d, want 0", requests.Load())
	}
}
