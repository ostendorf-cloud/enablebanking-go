// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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
		noLimit   bool
	}{
		{name: "empty object", body: `{}`, noLimit: true},
		{name: "other as object", body: `{"account_id":{"other":{"identification":"12345","scheme_name":"BBAN"}}}`, wantOther: "12345", noLimit: true},
		{name: "other as string", body: `{"account_id":{"other":"12345"}}`, wantOther: "12345", noLimit: true},
		{name: "other of unknown shape", body: `{"account_id":{"iban":"X","other":[1]}}`, wantIBAN: "X", noLimit: true},
		{name: "null credit limit", body: `{"credit_limit":null}`, noLimit: true},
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

			if tt.noLimit && got.CreditLimit != nil {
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

func TestBalanceRawIsCopy(t *testing.T) {
	t.Parallel()

	src := []byte(`{"name":"Booked","balance_type":"CLBD"}`)
	want := string(src)

	var b Balance
	if err := b.UnmarshalJSON(src); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	for i := range src {
		src[i] = 'x'
	}

	if string(b.Raw) != want {
		t.Errorf("raw = %s, want %s", b.Raw, want)
	}
}

func TestAccountCallsEscapeUID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		uid  string
		want string
	}{
		{uid: "a b", want: "/accounts/a%20b/"},
		{uid: "a%2Fb", want: "/accounts/a%252Fb/"},
	}

	for _, tt := range tests {
		t.Run(tt.uid, func(t *testing.T) {
			t.Parallel()

			var (
				mu  sync.Mutex
				got []string
			)

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()

				got = append(got, r.RequestURI)

				_, _ = w.Write([]byte(`{"balances":[]}`))
			}))

			if _, err := c.GetBalances(context.Background(), tt.uid); err != nil {
				t.Fatalf("GetBalances: %v", err)
			}

			if _, err := c.GetAccountDetails(context.Background(), tt.uid); err != nil {
				t.Fatalf("GetAccountDetails: %v", err)
			}

			mu.Lock()
			defer mu.Unlock()

			want := []string{tt.want + "balances", tt.want + "details"}
			if !slices.Equal(got, want) {
				t.Errorf("request URIs = %q, want %q", got, want)
			}
		})
	}
}

func TestAccountCallsRejectBadUID(t *testing.T) {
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

			_, err1 := c.GetAccountDetails(context.Background(), tt.uid)
			_, err2 := c.GetBalances(context.Background(), tt.uid)

			if err1 == nil || err2 == nil {
				t.Fatalf("errors = %v, %v, want both", err1, err2)
			}

			if tt.uid == "" && (!errors.Is(err1, ErrInvalidRequest) || !errors.Is(err2, ErrInvalidRequest)) {
				t.Errorf("errors = %v, %v, want ErrInvalidRequest", err1, err2)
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

const balancesBody = `{"balances":[` +
	`{"name":"Booked","balance_amount":{"currency":"EUR","amount":"1234.50"},"balance_type":"CLBD",` +
	`"reference_date":"2026-03-01","last_change_date_time":"2026-03-01T10:20:30.123456+00:00","last_committed_transaction":"t1"},` +
	`{"name":"Available","balance_amount":{"currency":"EUR","amount":"-0.10"},"balance_type":"ITAV","credit_debit_indicator":"DBIT"}]}`

func TestGetBalances(t *testing.T) {
	t.Parallel()

	var gotURI, gotMethod string

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURI, gotMethod = r.RequestURI, r.Method

		_, _ = w.Write([]byte(balancesBody))
	}))

	got, err := c.GetBalances(context.Background(), testAccountUID)
	if err != nil {
		t.Fatalf("GetBalances: %v", err)
	}

	if gotURI != "/accounts/"+testAccountUID+"/balances" || gotMethod != http.MethodGet {
		t.Errorf("request = %s %s", gotMethod, gotURI)
	}

	if len(got) != 2 {
		t.Fatalf("got %d balances, want 2", len(got))
	}

	first := got[0]
	if first.Name != "Booked" || first.Type != BalanceClosingBooked || first.Amount.Currency != "EUR" || first.Amount.Value != "1234.50" {
		t.Errorf("first = %+v", first)
	}

	if want := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC); !first.ReferenceDate.Equal(want) {
		t.Errorf("reference date = %v, want %v", first.ReferenceDate, want)
	}

	if want := time.Date(2026, 3, 1, 10, 20, 30, 123456000, time.UTC); !first.LastChangeDateTime.Equal(want) {
		t.Errorf("last change = %v, want %v", first.LastChangeDateTime, want)
	}

	if !strings.Contains(string(first.Raw), `"last_committed_transaction":"t1"`) {
		t.Errorf("first raw = %s", first.Raw)
	}

	second := got[1]
	if second.Amount.Value != "-0.10" || second.CreditDebitIndicator != "DBIT" || !second.ReferenceDate.IsZero() || !second.LastChangeDateTime.IsZero() {
		t.Errorf("second = %+v", second)
	}

	if strings.Contains(string(second.Raw), "last_committed_transaction") || !strings.Contains(string(second.Raw), `"Available"`) {
		t.Errorf("second raw = %s", second.Raw)
	}
}

func TestGetBalancesShapes(t *testing.T) {
	t.Parallel()

	item := `{"name":"n","balance_amount":{"currency":"EUR","amount":"1.00"},"balance_type":"CLBD"}`

	tests := []struct {
		name    string
		body    string
		want    int
		wantErr bool
	}{
		{name: "wrapper object", body: `{"balances":[` + item + `]}`, want: 1},
		{name: "top level array", body: `[` + item + `,` + item + `]`, want: 2},
		{name: "empty wrapper", body: `{"balances":[]}`, want: 0},
		{name: "null body", body: `null`, want: 0},
		{name: "null element in wrapper", body: `{"balances":[null]}`, want: 0},
		{name: "null element in array", body: `[null]`, want: 0},
		{name: "null between balances", body: `[` + item + `,null,` + item + `]`, want: 2},
		{name: "object without array", body: `{"other":1}`, wantErr: true},
		{name: "amount of wrong type", body: `{"balances":[{"balance_amount":{"amount":12.5}}]}`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))

			got, err := c.GetBalances(context.Background(), testAccountUID)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}

			if len(got) != tt.want {
				t.Errorf("got %d balances, want %d", len(got), tt.want)
			}
		})
	}
}

func TestBalanceTypes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		code string
		want BalanceType
	}{
		{code: "CLAV", want: BalanceClosingAvailable},
		{code: "CLBD", want: BalanceClosingBooked},
		{code: "FWAV", want: BalanceForwardAvailable},
		{code: "INFO", want: BalanceInformation},
		{code: "ITAV", want: BalanceInterimAvailable},
		{code: "ITBD", want: BalanceInterimBooked},
		{code: "OPAV", want: BalanceOpeningAvailable},
		{code: "OPBD", want: BalanceOpeningBooked},
		{code: "OTHR", want: BalanceOther},
		{code: "PRCD", want: BalancePreviouslyClosedBooked},
		{code: "VALU", want: BalanceValueDated},
		{code: "XPCD", want: BalanceExpected},
		{code: "NEWX", want: BalanceType("NEWX")},
	}

	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) {
			t.Parallel()

			if string(tt.want) != tt.code {
				t.Errorf("constant = %q, want %q", tt.want, tt.code)
			}

			var b Balance
			if err := b.UnmarshalJSON([]byte(`{"balance_type":"` + tt.code + `"}`)); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}

			if b.Type != tt.want {
				t.Errorf("type = %q, want %q", b.Type, tt.want)
			}
		})
	}
}

func TestBalanceTimeForms(t *testing.T) {
	t.Parallel()

	utc := func(h, m, s int) time.Time { return time.Date(2026, 3, 1, h, m, s, 0, time.UTC) }

	tests := []struct {
		name       string
		changed    string
		reference  string
		wantChange time.Time
		wantRef    time.Time
	}{
		{name: "rfc3339 with colon", changed: "2026-03-01T10:00:00+02:00", wantChange: utc(8, 0, 0)},
		{name: "zulu", changed: "2026-03-01T10:00:00Z", wantChange: utc(10, 0, 0)},
		{name: "offset without colon", changed: "2026-03-01T10:00:00+0200", wantChange: utc(8, 0, 0)},
		{name: "no offset is utc", changed: "2026-03-01T10:00:00", wantChange: utc(10, 0, 0)},
		{name: "unreadable", changed: "yesterday", reference: "soon"},
		{name: "reference as date time", reference: "2026-03-01T00:00:00Z", wantRef: utc(0, 0, 0)},
		{name: "date plain", reference: "2026-03-01", wantRef: utc(0, 0, 0)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := `{"last_change_date_time":"` + tt.changed + `","reference_date":"` + tt.reference + `"}`

			var b Balance
			if err := b.UnmarshalJSON([]byte(body)); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}

			if !b.LastChangeDateTime.Equal(tt.wantChange) {
				t.Errorf("last change = %v, want %v", b.LastChangeDateTime, tt.wantChange)
			}

			if !b.ReferenceDate.Equal(tt.wantRef) {
				t.Errorf("reference date = %v, want %v", b.ReferenceDate, tt.wantRef)
			}
		})
	}

	t.Run("non string time", func(t *testing.T) {
		t.Parallel()

		var b Balance
		if err := b.UnmarshalJSON([]byte(`{"last_change_date_time":12,"reference_date":{}}`)); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}

		if !b.LastChangeDateTime.IsZero() || !b.ReferenceDate.IsZero() {
			t.Errorf("times = %v, %v, want zero", b.LastChangeDateTime, b.ReferenceDate)
		}
	})
}

func TestPickBalance(t *testing.T) {
	t.Parallel()

	bs := []Balance{
		{Name: "a", Type: BalanceInterimAvailable},
		{Name: "b", Type: BalanceClosingBooked},
		{Name: "c", Type: BalanceClosingBooked},
		{Name: "d", Type: BalanceExpected},
	}

	tests := []struct {
		name     string
		in       []Balance
		types    []BalanceType
		wantName string
		wantOK   bool
	}{
		{name: "first preference wins over list order", in: bs, types: []BalanceType{BalanceClosingBooked, BalanceInterimAvailable}, wantName: "b", wantOK: true},
		{name: "falls back to second preference", in: bs, types: []BalanceType{BalanceOpeningBooked, BalanceExpected}, wantName: "d", wantOK: true},
		{name: "first of duplicates", in: bs, types: []BalanceType{BalanceClosingBooked}, wantName: "b", wantOK: true},
		{name: "no match", in: bs, types: []BalanceType{BalanceOther}},
		{name: "no types", in: bs},
		{name: "no balances", types: []BalanceType{BalanceClosingBooked}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := PickBalance(tt.in, tt.types...)
			if ok != tt.wantOK || got.Name != tt.wantName {
				t.Errorf("PickBalance = %q, %v, want %q, %v", got.Name, ok, tt.wantName, tt.wantOK)
			}
		})
	}
}

func TestAccountCallsMapUnauthorized(t *testing.T) {
	t.Parallel()

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)

		_, _ = w.Write([]byte(`{"message":"bad token"}`))
	}))

	_, err1 := c.GetAccountDetails(context.Background(), testAccountUID)
	_, err2 := c.GetBalances(context.Background(), testAccountUID)

	for _, err := range []error{err1, err2} {
		if !errors.Is(err, ErrUnauthorized) {
			t.Errorf("error = %v, want ErrUnauthorized", err)
		}
	}
}

func TestAccountErrorsHoldNoIdentifiers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "api error", status: http.StatusNotFound, body: `{"message":"not found"}`},
		{name: "undecodable details", status: http.StatusOK, body: `{"uid":"` + testAccountUID + `","name":{"iban":"` + testAccountIBAN + `"}}`},
		{name: "undecodable balances", status: http.StatusOK, body: `{"balances":[{"name":"` + testAccountIBAN + `","balance_amount":"` + testAccountUID + `"}]}`},
		{name: "syntax error", status: http.StatusOK, body: `{"uid":"` + testAccountUID + `",`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)

				_, _ = w.Write([]byte(tt.body))
			}))

			_, err1 := c.GetAccountDetails(context.Background(), testAccountUID)
			_, err2 := c.GetBalances(context.Background(), testAccountUID)

			for _, err := range []error{err1, err2} {
				if err == nil {
					continue
				}

				if strings.Contains(err.Error(), testAccountUID) || strings.Contains(err.Error(), testAccountIBAN) {
					t.Errorf("error holds an identifier: %v", err)
				}
			}

			if err1 == nil && err2 == nil {
				t.Fatal("both calls succeeded, want at least one error")
			}
		})
	}
}

func TestAccountCallsHonorContext(t *testing.T) {
	t.Parallel()

	var requests atomic.Int32

	c, _ := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err1 := c.GetAccountDetails(ctx, testAccountUID)
	_, err2 := c.GetBalances(ctx, testAccountUID)

	for _, err := range []error{err1, err2} {
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v, want context.Canceled", err)
		}

		if err != nil && strings.Contains(err.Error(), testAccountUID) {
			t.Errorf("error holds the uid: %v", err)
		}
	}

	if requests.Load() != 0 {
		t.Errorf("requests = %d, want 0", requests.Load())
	}
}

func TestAccountPSU(t *testing.T) {
	t.Parallel()
	for _, tc := range psuCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkPSU(t, r, tc.want)
				switch r.URL.Path {
				case "/accounts/a/details":
					_, _ = w.Write([]byte(`{}`))
				case "/accounts/a/balances":
					_, _ = w.Write([]byte(`{"balances":[]}`))
				default:
					t.Error("unexpected account path")
				}
			}))
			ctx := context.Background()
			var detailsErr, balancesErr error
			if tc.psu == nil {
				_, detailsErr = c.GetAccountDetails(ctx, "a")
				_, balancesErr = c.GetBalances(ctx, "a")
			} else {
				_, detailsErr = c.GetAccountDetailsWithPSU(ctx, "a", *tc.psu)
				_, balancesErr = c.GetBalancesWithPSU(ctx, "a", *tc.psu)
			}
			if detailsErr != nil || balancesErr != nil {
				t.Error("account fetch failed")
			}
		})
	}
}
