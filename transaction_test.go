// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const fullTransaction = `{"entry_reference":"5561990681","merchant_category_code":"5511",` +
	`"transaction_amount":{"currency":"EUR","amount":"1.23"},` +
	`"creditor":{"name":"Alice","postal_address":{"country":"DE"}},` +
	`"creditor_account":{"iban":"` + testIBAN + `"},` +
	`"debtor":{"name":"Bob"},"debtor_account":{"other":{"identification":"12345678","scheme_name":"BBAN"}},` +
	`"bank_transaction_code":{"description":"Card payment","code":"12","sub_code":"32"},` +
	`"credit_debit_indicator":"DBIT","status":"BOOK",` +
	`"booking_date":"2020-01-03","value_date":"2020-01-02","transaction_date":"2020-01-01",` +
	`"balance_after_transaction":{"currency":"EUR","amount":"100.00"},` +
	`"reference_number":"RF07850352502356628678117","remittance_information":["RF07","Gift for Alex"],` +
	`"exchange_rate":{"unit_currency":"EUR","exchange_rate":"1.1","rate_type":"SPOT"},` +
	`"note":"a note","transaction_id":"tx-1"}`

func page(key string, items ...string) string {
	body := `{"transactions":[` + strings.Join(items, ",") + `]`
	if key != "" {
		body += `,"continuation_key":"` + key + `"`
	}

	return body + `}`
}

func TestGetTransactionsRequest(t *testing.T) {
	t.Parallel()

	from := time.Date(2026, 1, 5, 23, 30, 0, 0, time.FixedZone("x", -3*3600)) // 02:30 UTC on the 6th
	to := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name string
		req  TransactionsRequest
		want url.Values
	}{
		{name: "only uid", req: TransactionsRequest{AccountUID: testAccountUID}, want: url.Values{}},
		{
			name: "everything",
			req: TransactionsRequest{
				AccountUID: testAccountUID, DateFrom: from, DateTo: to, Status: TransactionStatusBooked,
				Strategy: StrategyLongest, ContinuationKey: "k1",
			},
			want: url.Values{
				"date_from": {"2026-01-06"}, "date_to": {"2026-02-01"}, "transaction_status": {"BOOK"},
				"strategy": {"longest"}, "continuation_key": {"k1"},
			},
		},
		{name: "date from only", req: TransactionsRequest{AccountUID: testAccountUID, DateFrom: to}, want: url.Values{"date_from": {"2026-02-01"}}},
		{name: "same day", req: TransactionsRequest{AccountUID: testAccountUID, DateFrom: from, DateTo: from.Add(time.Hour)}, want: url.Values{"date_from": {"2026-01-06"}, "date_to": {"2026-01-06"}}},
		{name: "status passes through", req: TransactionsRequest{AccountUID: testAccountUID, Status: "NEW"}, want: url.Values{"transaction_status": {"NEW"}}},
		{name: "default strategy", req: TransactionsRequest{AccountUID: testAccountUID, Strategy: StrategyDefault}, want: url.Values{"strategy": {"default"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var gotPath, gotMethod string

			var gotQuery url.Values

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotMethod, gotQuery = r.URL.Path, r.Method, r.URL.Query()

				_, _ = w.Write([]byte(page("")))
			}))

			if _, err := c.GetTransactions(context.Background(), tt.req); err != nil {
				t.Fatalf("GetTransactions: %v", err)
			}

			if gotPath != "/accounts/"+testAccountUID+"/transactions" || gotMethod != http.MethodGet {
				t.Errorf("request = %s %s", gotMethod, gotPath)
			}

			if !reflect.DeepEqual(gotQuery, tt.want) {
				t.Errorf("query = %v, want %v", gotQuery, tt.want)
			}
		})
	}
}

func TestGetTransactionsValidation(t *testing.T) {
	t.Parallel()

	d1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name string
		req  TransactionsRequest
	}{
		{name: "empty uid", req: TransactionsRequest{}},
		{name: "uid with slash", req: TransactionsRequest{AccountUID: "a/b"}},
		{name: "uid with question mark", req: TransactionsRequest{AccountUID: "a?b"}},
		{name: "uid with hash", req: TransactionsRequest{AccountUID: "a#b"}},
		{name: "uid dot", req: TransactionsRequest{AccountUID: "."}},
		{name: "uid dot dot", req: TransactionsRequest{AccountUID: ".."}},
		{name: "date to without date from", req: TransactionsRequest{AccountUID: testAccountUID, DateTo: d1}},
		{name: "date from after date to", req: TransactionsRequest{AccountUID: testAccountUID, DateFrom: d2, DateTo: d1}},
		{name: "unknown strategy", req: TransactionsRequest{AccountUID: testAccountUID, Strategy: "SECRET-strategy"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var requests atomic.Int32

			c, tokens := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				requests.Add(1)
			}))

			_, err := c.GetTransactions(context.Background(), tt.req)
			if !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("error = %v, want ErrInvalidRequest", err)
			}

			if strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "2026") {
				t.Errorf("error carries a value: %v", err)
			}

			if got := requests.Load(); got != 0 {
				t.Errorf("%d requests sent, want none", got)
			}

			if got := tokens.calls.Load(); got != 0 {
				t.Errorf("%d tokens created, want none", got)
			}

			// The iterator refuses the same way and yields the error once.
			var errs int

			for tx, err := range c.Transactions(context.Background(), tt.req) {
				errs++

				if !errors.Is(err, ErrInvalidRequest) || !reflect.DeepEqual(tx, Transaction{}) {
					t.Errorf("iterator yielded %+v, %v", tx, err)
				}
			}

			if errs != 1 {
				t.Errorf("iterator yielded %d errors, want 1", errs)
			}
		})
	}
}

func TestGetTransactionsDecodesFields(t *testing.T) {
	t.Parallel()

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(page("next-key", fullTransaction)))
	}))

	got, err := c.GetTransactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID})
	if err != nil {
		t.Fatalf("GetTransactions: %v", err)
	}

	if got.ContinuationKey != "next-key" || len(got.Transactions) != 1 {
		t.Fatalf("page = %+v", got)
	}

	if string(got.Raw) != page("next-key", fullTransaction) {
		t.Errorf("page raw = %s", got.Raw)
	}

	tx := got.Transactions[0]

	if string(tx.Raw) != fullTransaction {
		t.Errorf("raw = %s", tx.Raw)
	}

	if string(tx.ExchangeRate) != `{"unit_currency":"EUR","exchange_rate":"1.1","rate_type":"SPOT"}` {
		t.Errorf("exchange rate = %s", tx.ExchangeRate)
	}

	tx.Raw, tx.ExchangeRate = nil, nil

	want := Transaction{
		EntryReference:          "5561990681",
		TransactionID:           "tx-1",
		Amount:                  Amount{Currency: "EUR", Value: "1.23"},
		CreditDebitIndicator:    CreditDebitDebit,
		Status:                  TransactionStatusBooked,
		BookingDate:             time.Date(2020, 1, 3, 0, 0, 0, 0, time.UTC),
		ValueDate:               time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC),
		TransactionDate:         time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		Creditor:                Party{Name: "Alice"},
		Debtor:                  Party{Name: "Bob"},
		CreditorAccount:         AccountIdentification{IBAN: testIBAN},
		DebtorAccount:           AccountIdentification{Other: &GenericIdentification{Identification: "12345678", SchemeName: "BBAN"}},
		RemittanceInformation:   []string{"RF07", "Gift for Alex"},
		BankTransactionCode:     BankTransactionCode{Description: "Card payment", Code: "12", SubCode: "32"},
		BalanceAfterTransaction: &Amount{Currency: "EUR", Value: "100.00"},
		ReferenceNumber:         "RF07850352502356628678117",
		MerchantCategoryCode:    "5511",
		Note:                    "a note",
	}

	if !reflect.DeepEqual(tx, want) {
		t.Errorf("got  %+v\nwant %+v", tx, want)
	}
}

func TestGetTransactionsContinuationKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
		want string
	}{
		{name: "key", body: `{"transactions":[],"continuation_key":"abc"}`, want: "abc"},
		{name: "null", body: `{"transactions":[],"continuation_key":null}`},
		{name: "missing", body: `{"transactions":[]}`},
		{name: "empty string", body: `{"transactions":[],"continuation_key":""}`},
		{name: "no transactions array", body: `{}`},
		{name: "null transactions", body: `{"transactions":null}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))

			got, err := c.GetTransactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID})
			if err != nil {
				t.Fatalf("GetTransactions: %v", err)
			}

			if got.ContinuationKey != tt.want || len(got.Transactions) != 0 {
				t.Errorf("page = %+v", got)
			}
		})
	}
}

func TestTransactionTolerantDecoding(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		item string
		want func(Transaction) bool
	}{
		{name: "empty object", item: `{}`, want: func(tx Transaction) bool {
			return tx.BookingDate.IsZero() && tx.BalanceAfterTransaction == nil && tx.ExchangeRate == nil
		}},
		{name: "date only", item: `{"booking_date":"2026-03-04"}`, want: func(tx Transaction) bool { return tx.BookingDate.Equal(time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)) }},
		{name: "rfc3339", item: `{"booking_date":"2026-03-04T10:11:12+01:00"}`, want: func(tx Transaction) bool { return tx.BookingDate.Equal(time.Date(2026, 3, 4, 9, 11, 12, 0, time.UTC)) }},
		{name: "rfc3339 fraction", item: `{"value_date":"2026-03-04T10:11:12.123456+00:00"}`, want: func(tx Transaction) bool {
			return tx.ValueDate.Equal(time.Date(2026, 3, 4, 10, 11, 12, 123456000, time.UTC))
		}},
		{name: "unreadable date", item: `{"booking_date":"yesterday","value_date":5,"transaction_date":{}}`, want: func(tx Transaction) bool {
			return tx.BookingDate.IsZero() && tx.ValueDate.IsZero() && tx.TransactionDate.IsZero()
		}},
		{name: "null date", item: `{"booking_date":null}`, want: func(tx Transaction) bool { return tx.BookingDate.IsZero() }},
		{name: "null nested", item: `{"creditor":null,"creditor_account":null,"balance_after_transaction":null,"exchange_rate":null}`, want: func(tx Transaction) bool {
			return tx.Creditor == Party{} && tx.CreditorAccount == AccountIdentification{} && tx.BalanceAfterTransaction == nil && tx.ExchangeRate == nil
		}},
		{name: "other as string keeps iban", item: `{"debtor_account":{"iban":"X1","other":"ABC"}}`, want: func(tx Transaction) bool {
			return tx.DebtorAccount.IBAN == "X1" && tx.DebtorAccount.Other == nil
		}},
		{name: "other object", item: `{"debtor_account":{"other":{"identification":"7","scheme_name":"BBAN","issuer":"I"}}}`, want: func(tx Transaction) bool {
			return reflect.DeepEqual(tx.DebtorAccount.Other, &GenericIdentification{Identification: "7", SchemeName: "BBAN", Issuer: "I"})
		}},
		{name: "unknown status", item: `{"status":"NEWSTATUS"}`, want: func(tx Transaction) bool { return tx.Status == "NEWSTATUS" && !tx.IsBooked() && !tx.IsPending() }},
		{name: "booked", item: `{"status":"BOOK"}`, want: func(tx Transaction) bool { return tx.IsBooked() && !tx.IsPending() }},
		{name: "pending", item: `{"status":"PDNG"}`, want: func(tx Transaction) bool { return tx.IsPending() && !tx.IsBooked() }},
		{name: "credit", item: `{"credit_debit_indicator":"CRDT"}`, want: func(tx Transaction) bool { return tx.CreditDebitIndicator == CreditDebitCredit }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(page("", tt.item)))
			}))

			got, err := c.GetTransactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID})
			if err != nil || len(got.Transactions) != 1 {
				t.Fatalf("GetTransactions = %+v, %v", got, err)
			}

			if !tt.want(got.Transactions[0]) {
				t.Errorf("unexpected transaction %+v", got.Transactions[0])
			}
		})
	}
}

func TestGetTransactionsRawPerTransaction(t *testing.T) {
	t.Parallel()

	const first, second = `{"entry_reference":"A","extra":1}`, `{"entry_reference":"B","extra":2}`

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(page("", first, second)))
	}))

	got, err := c.GetTransactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID})
	if err != nil {
		t.Fatalf("GetTransactions: %v", err)
	}

	if len(got.Transactions) != 2 || string(got.Transactions[0].Raw) != first || string(got.Transactions[1].Raw) != second {
		t.Errorf("raw = %+v", got.Transactions)
	}
}

func TestGetTransactionsDecodeErrorNamesNoValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
	}{
		{name: "transactions of wrong type", body: `{"transactions":"` + testIBAN + `"}`},
		{name: "transactions item not an object", body: `{"transactions":["` + testIBAN + `"]}`},
		{name: "continuation key of wrong type", body: `{"transactions":[],"continuation_key":["` + testIBAN + `"]}`},
		{name: "page not an object", body: `["` + testIBAN + `"]`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))

			_, err := c.GetTransactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID})
			if err == nil {
				t.Fatal("expected a decode error")
			}

			if strings.Contains(err.Error(), testIBAN) {
				t.Errorf("error carries a value: %v", err)
			}
		})
	}
}

func TestTransactionAmount(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		item string
		want Amount
	}{
		{"quoted", `{"transaction_amount":{"currency":"EUR","amount":"2.50"}}`, Amount{Currency: "EUR", Value: "2.50"}},
		{"escaped", `{"transaction_amount":{"currency":"EUR","amount":"2\u002e50"}}`, Amount{Currency: "EUR", Value: "2.50"}},
		{"zero", `{"transaction_amount":{"currency":"EUR","amount":0}}`, Amount{Currency: "EUR", Value: "0"}},
		{"negative zero", `{"transaction_amount":{"currency":"EUR","amount":-0}}`, Amount{Currency: "EUR", Value: "-0"}},
		{"decimal", `{"transaction_amount":{"currency":"EUR","amount":2.5}}`, Amount{Currency: "EUR", Value: "2.5"}},
		{"trailing zeros", `{"transaction_amount":{"currency":"EUR","amount":-12.500}}`, Amount{Currency: "EUR", Value: "-12.500"}},
		{"precision", `{"transaction_amount":{"currency":"EUR","amount":9007199254740993.01}}`, Amount{Currency: "EUR", Value: "9007199254740993.01"}},
		{"negative exponent", `{"transaction_amount":{"currency":"EUR","amount":1e-07}}`, Amount{Currency: "EUR", Value: "1e-07"}},
		{"positive exponent", `{"transaction_amount":{"currency":"EUR","amount":-1.2300E+04}}`, Amount{Currency: "EUR", Value: "-1.2300E+04"}},
		{"missing", `{}`, Amount{}},
		{"null", `{"transaction_amount":null}`, Amount{}},
		{"string", `{"transaction_amount":"5"}`, Amount{}},
		{"missing value", `{"transaction_amount":{"currency":"EUR"}}`, Amount{Currency: "EUR"}},
		{"null value", `{"transaction_amount":{"currency":"EUR","amount":null}}`, Amount{Currency: "EUR"}},
		{"boolean", `{"transaction_amount":{"currency":"EUR","amount":true}}`, Amount{Currency: "EUR"}},
		{"array", `{"transaction_amount":{"currency":"EUR","amount":[]}}`, Amount{Currency: "EUR"}},
		{"object", `{"transaction_amount":{"currency":"EUR","amount":{}}}`, Amount{Currency: "EUR"}},
		{"missing currency", `{"transaction_amount":{"amount":2.5}}`, Amount{Value: "2.5"}},
		{"null currency", `{"transaction_amount":{"currency":null,"amount":2.5}}`, Amount{Value: "2.5"}},
		{"bad currency", `{"transaction_amount":{"currency":5,"amount":2.5}}`, Amount{Value: "2.5"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data := []byte(tt.item)
			var tx Transaction
			if err := tx.UnmarshalJSON(data); err != nil {
				t.Fatalf("UnmarshalJSON: %v", err)
			}

			clear(data)
			if tx.Amount != tt.want {
				t.Errorf("amount = %+v, want %+v", tx.Amount, tt.want)
			}
			if string(tx.Raw) != tt.item {
				t.Errorf("raw = %s, want %s", tx.Raw, tt.item)
			}
		})
	}
}

func TestGetTransactionsMixedAmounts(t *testing.T) {
	t.Parallel()

	items := []string{
		`{"transaction_amount":{"currency":"EUR","amount":"2.50"}}`,
		`{"transaction_amount":{"currency":"EUR","amount":-1.2300E+04}}`,
		`{"transaction_amount":{"currency":"USD","amount":false}}`,
		`{"transaction_amount":{"currency":"USD","amount":3}}`,
	}
	want := []Amount{
		{Currency: "EUR", Value: "2.50"},
		{Currency: "EUR", Value: "-1.2300E+04"},
		{Currency: "USD"},
		{Currency: "USD", Value: "3"},
	}

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(page("next", items...)))
	}))

	got, err := c.GetTransactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID})
	if err != nil {
		t.Fatalf("GetTransactions: %v", err)
	}
	if got.ContinuationKey != "next" || len(got.Transactions) != len(items) {
		t.Fatalf("unexpected page: %+v", got)
	}

	for i, tx := range got.Transactions {
		if tx.Amount != want[i] {
			t.Errorf("item %d amount = %+v, want %+v", i, tx.Amount, want[i])
		}
		if string(tx.Raw) != items[i] {
			t.Errorf("item %d raw = %s, want %s", i, tx.Raw, items[i])
		}
	}
}

func TestGetTransactionsFieldOfWrongType(t *testing.T) {
	t.Parallel()

	const good = `"transaction_amount":{"currency":"EUR","amount":"2.50"}`

	tests := []struct {
		name  string
		field string
		want  func(Transaction) bool
	}{
		{name: "note number", field: `"note":5`, want: func(tx Transaction) bool { return tx.Note == "" }},
		{name: "entry reference number", field: `"entry_reference":12`, want: func(tx Transaction) bool { return tx.EntryReference == "" }},
		{name: "transaction id object", field: `"transaction_id":{}`, want: func(tx Transaction) bool { return tx.TransactionID == "" }},
		{name: "status number", field: `"status":1`, want: func(tx Transaction) bool { return tx.Status == "" }},
		{name: "indicator number", field: `"credit_debit_indicator":1`, want: func(tx Transaction) bool { return tx.CreditDebitIndicator == "" }},
		{name: "remittance text", field: `"remittance_information":"text"`, want: func(tx Transaction) bool { return tx.RemittanceInformation == nil }},
		{name: "remittance mixed list", field: `"remittance_information":["a",5]`, want: func(tx Transaction) bool { return tx.RemittanceInformation == nil }},
		{name: "balance string", field: `"balance_after_transaction":"5"`, want: func(tx Transaction) bool { return tx.BalanceAfterTransaction == nil }},
		{name: "creditor string", field: `"creditor":"Alice"`, want: func(tx Transaction) bool { return tx.Creditor == Party{} }},
		{name: "debtor name number", field: `"debtor":{"name":5}`, want: func(tx Transaction) bool { return tx.Debtor == Party{} }},
		{name: "bank code string", field: `"bank_transaction_code":"x"`, want: func(tx Transaction) bool { return tx.BankTransactionCode == BankTransactionCode{} }},
		{name: "bank code member", field: `"bank_transaction_code":{"code":7,"description":"d"}`, want: func(tx Transaction) bool {
			return tx.BankTransactionCode.Description == "d" && tx.BankTransactionCode.Code == ""
		}},
		{name: "creditor account string", field: `"creditor_account":"DE00"`, want: func(tx Transaction) bool { return tx.CreditorAccount == AccountIdentification{} }},
		{name: "reference number list", field: `"reference_number":[]`, want: func(tx Transaction) bool { return tx.ReferenceNumber == "" }},
		{name: "category code number", field: `"merchant_category_code":5511`, want: func(tx Transaction) bool { return tx.MerchantCategoryCode == "" }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			item := `{` + good + `,` + tt.field + `}`

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(page("next", item, `{"entry_reference":"after"}`)))
			}))

			got, err := c.GetTransactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID})
			if err != nil {
				t.Fatalf("GetTransactions: %v", err)
			}

			if got.ContinuationKey != "next" || len(got.Transactions) != 2 || got.Transactions[1].EntryReference != "after" {
				t.Fatalf("page lost: %+v", got)
			}

			tx := got.Transactions[0]

			if string(tx.Raw) != item {
				t.Errorf("raw = %s, want %s", tx.Raw, item)
			}

			if !tt.want(tx) {
				t.Errorf("unexpected transaction %+v", tx)
			}

			if tx.Amount != (Amount{Currency: "EUR", Value: "2.50"}) {
				t.Errorf("amount = %+v", tx.Amount)
			}
		})
	}
}

func TestGetTransactionsAPIErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"error":"UNAUTHORIZED_ACCESS","message":"` + testIBAN + `"}`, want: ErrUnauthorized},
		{name: "rate limit", status: http.StatusTooManyRequests, body: `{"error":"ASPSP_RATE_LIMIT_EXCEEDED","message":"` + testIBAN + `"}`, want: ErrRateLimited},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))

			_, err := c.GetTransactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID, ContinuationKey: "secret-key"})
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}

			for _, leak := range []string{testAccountUID, "secret-key", testIBAN} {
				if strings.Contains(err.Error(), leak) {
					t.Errorf("error carries %q: %v", leak, err)
				}
			}
		})
	}
}

// pagedServer serves the pages by continuation key. The first page has no key in the request.
// It records the keys of the requests.
type pagedServer struct {
	pages map[string]string
	mu    sync.Mutex
	keys  []string
}

func (s *pagedServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("continuation_key")

	s.mu.Lock()
	s.keys = append(s.keys, key)
	s.mu.Unlock()

	body, ok := s.pages[key]
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"WRONG_CONTINUATION_KEY","message":"x"}`))

		return
	}

	_, _ = w.Write([]byte(body))
}

func (s *pagedServer) requested() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.keys...)
}

func entries(t *testing.T, seq func(func(Transaction, error) bool)) (refs []string, err error) {
	t.Helper()

	var yieldedAfterError bool

	for tx, e := range seq {
		if err != nil {
			yieldedAfterError = true
		}

		if e != nil {
			err = e

			if !reflect.DeepEqual(tx, Transaction{}) {
				t.Errorf("error yielded with transaction %+v", tx)
			}

			continue
		}

		refs = append(refs, tx.EntryReference)
	}

	if yieldedAfterError {
		t.Error("iterator yielded after its error")
	}

	return refs, err
}

func TestTransactionsFollowsContinuationKey(t *testing.T) {
	t.Parallel()

	srv := &pagedServer{pages: map[string]string{
		"":   page("k1", `{"entry_reference":"a"}`, `{"entry_reference":"b"}`),
		"k1": page("k2", `{"entry_reference":"c"}`),
		"k2": page("", `{"entry_reference":"d"}`),
	}}

	c, _ := newTestClient(t, srv)

	refs, err := entries(t, c.Transactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID}))
	if err != nil {
		t.Fatalf("Transactions: %v", err)
	}

	if want := []string{"a", "b", "c", "d"}; !reflect.DeepEqual(refs, want) {
		t.Errorf("refs = %v, want %v", refs, want)
	}

	if want := []string{"", "k1", "k2"}; !reflect.DeepEqual(srv.requested(), want) {
		t.Errorf("keys requested = %q, want %q", srv.requested(), want)
	}
}

func TestTransactionsSinglePageAndEmpty(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
		want []string
	}{
		{name: "single page", body: page("", `{"entry_reference":"a"}`), want: []string{"a"}},
		{name: "null key", body: `{"transactions":[{"entry_reference":"a"}],"continuation_key":null}`, want: []string{"a"}},
		{name: "no transactions", body: page(""), want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := &pagedServer{pages: map[string]string{"": tt.body}}
			c, _ := newTestClient(t, srv)

			refs, err := entries(t, c.Transactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID}))
			if err != nil || !reflect.DeepEqual(refs, tt.want) {
				t.Errorf("refs = %v, err = %v", refs, err)
			}

			if got := len(srv.requested()); got != 1 {
				t.Errorf("%d requests, want 1", got)
			}
		})
	}
}

func TestTransactionsStartsAtGivenKey(t *testing.T) {
	t.Parallel()

	srv := &pagedServer{pages: map[string]string{"start": page("", `{"entry_reference":"z"}`)}}
	c, _ := newTestClient(t, srv)

	refs, err := entries(t, c.Transactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID, ContinuationKey: "start"}))
	if err != nil || !reflect.DeepEqual(refs, []string{"z"}) {
		t.Errorf("refs = %v, err = %v", refs, err)
	}
}

func TestTransactionsFollowsEmptyPageWithKey(t *testing.T) {
	t.Parallel()

	srv := &pagedServer{pages: map[string]string{
		"":   page("k1"),
		"k1": page("", `{"entry_reference":"a"}`),
	}}

	c, _ := newTestClient(t, srv)

	refs, err := entries(t, c.Transactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID}))
	if err != nil || !reflect.DeepEqual(refs, []string{"a"}) {
		t.Errorf("refs = %v, err = %v", refs, err)
	}
}

func TestTransactionsStopsWhenCallerBreaks(t *testing.T) {
	t.Parallel()

	srv := &pagedServer{pages: map[string]string{
		"":   page("k1", `{"entry_reference":"a"}`, `{"entry_reference":"b"}`),
		"k1": page("", `{"entry_reference":"c"}`),
	}}

	c, _ := newTestClient(t, srv)

	var got []string

	for tx, err := range c.Transactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID}) {
		if err != nil {
			t.Fatalf("Transactions: %v", err)
		}

		got = append(got, tx.EntryReference)

		break
	}

	if !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("got %v", got)
	}

	if keys := srv.requested(); len(keys) != 1 {
		t.Errorf("keys requested = %q, want one request", keys)
	}
}

func TestTransactionsSurvivesFieldOfWrongType(t *testing.T) {
	t.Parallel()

	srv := &pagedServer{pages: map[string]string{
		"":   page("k1", `{"entry_reference":"a","note":5}`),
		"k1": page("", `{"entry_reference":"b","remittance_information":"x"}`),
	}}

	c, _ := newTestClient(t, srv)

	refs, err := entries(t, c.Transactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID}))
	if err != nil || !reflect.DeepEqual(refs, []string{"a", "b"}) {
		t.Errorf("refs = %v, err = %v", refs, err)
	}
}

func TestTransactionsErrorOnSecondPage(t *testing.T) {
	t.Parallel()

	srv := &pagedServer{pages: map[string]string{
		"": page("missing", `{"entry_reference":"a"}`),
	}}

	c, _ := newTestClient(t, srv)

	refs, err := entries(t, c.Transactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID}))

	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "WRONG_CONTINUATION_KEY" {
		t.Fatalf("error = %v, want APIError WRONG_CONTINUATION_KEY", err)
	}

	if !reflect.DeepEqual(refs, []string{"a"}) {
		t.Errorf("refs = %v", refs)
	}

	if strings.Contains(err.Error(), "missing") || strings.Contains(err.Error(), testAccountUID) {
		t.Errorf("error carries a value: %v", err)
	}
}

func TestTransactionsMapsErrorsToSentinels(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"error":"UNAUTHORIZED_ACCESS"}`, want: ErrUnauthorized},
		{name: "rate limit", status: http.StatusTooManyRequests, body: `{}`, want: ErrRateLimited},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))

			_, err := entries(t, c.Transactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID}))
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestTransactionsRepeatedKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		pages map[string]string
		start string
		want  []string
	}{
		{
			name:  "same key again",
			pages: map[string]string{"": page("k1", `{"entry_reference":"a"}`), "k1": page("k1", `{"entry_reference":"b"}`)},
			want:  []string{"a", "b"},
		},
		{
			name:  "cycle over two keys",
			pages: map[string]string{"": page("k1", `{"entry_reference":"a"}`), "k1": page("k2"), "k2": page("k1")},
			want:  []string{"a"},
		},
		{
			name:  "start key comes back",
			pages: map[string]string{"s": page("s", `{"entry_reference":"a"}`)},
			start: "s",
			want:  []string{"a"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, &pagedServer{pages: tt.pages})

			refs, err := entries(t, c.Transactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID, ContinuationKey: tt.start}))
			if !errors.Is(err, ErrContinuationLoop) {
				t.Fatalf("error = %v, want ErrContinuationLoop", err)
			}

			if !reflect.DeepEqual(refs, tt.want) {
				t.Errorf("refs = %v, want %v", refs, tt.want)
			}

			if strings.Contains(err.Error(), "k1") || strings.Contains(err.Error(), testAccountUID) {
				t.Errorf("error carries a value: %v", err)
			}
		})
	}
}

func TestTransactionsPageCap(t *testing.T) {
	t.Parallel()

	var requests atomic.Int32

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := requests.Add(1)

		_, _ = w.Write([]byte(page(fmt.Sprintf("key-%d", n), `{"entry_reference":"x"}`)))
	}))

	refs, err := entries(t, c.Transactions(context.Background(), TransactionsRequest{AccountUID: testAccountUID}))
	if !errors.Is(err, ErrContinuationLoop) {
		t.Fatalf("error = %v, want ErrContinuationLoop", err)
	}

	if got := requests.Load(); got != maxTransactionPages {
		t.Errorf("%d requests, want %d", got, maxTransactionPages)
	}

	if len(refs) != maxTransactionPages {
		t.Errorf("%d transactions, want %d", len(refs), maxTransactionPages)
	}
}

func TestTransactionsContextCancelBetweenPages(t *testing.T) {
	t.Parallel()

	srv := &pagedServer{pages: map[string]string{
		"":   page("k1", `{"entry_reference":"a"}`),
		"k1": page("", `{"entry_reference":"b"}`),
	}}

	c, _ := newTestClient(t, srv)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var refs []string

	var gotErr error

	for tx, err := range c.Transactions(ctx, TransactionsRequest{AccountUID: testAccountUID}) {
		if err != nil {
			gotErr = err

			continue
		}

		refs = append(refs, tx.EntryReference)

		cancel()
	}

	if !errors.Is(gotErr, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", gotErr)
	}

	if !reflect.DeepEqual(refs, []string{"a"}) {
		t.Errorf("refs = %v", refs)
	}

	if keys := srv.requested(); len(keys) != 1 {
		t.Errorf("keys requested = %q, want one request", keys)
	}
}

func TestGetTransactionsCanceledContext(t *testing.T) {
	t.Parallel()

	c, _ := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("request must not be sent")
	}))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := c.GetTransactions(ctx, TransactionsRequest{AccountUID: testAccountUID}); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestTransactionPSU(t *testing.T) {
	t.Parallel()
	for _, tc := range psuCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkPSU(t, r, tc.want)
				if r.URL.Path != "/accounts/a/transactions" {
					t.Error("unexpected transaction path")
				}
				switch calls.Add(1) {
				case 1, 2:
					if r.URL.RawQuery != "" {
						t.Error("unexpected first page query")
					}
					_, _ = w.Write([]byte(page("next")))
				case 3:
					if r.URL.RawQuery != "continuation_key=next" {
						t.Error("wrong continuation")
					}
					_, _ = w.Write([]byte(page("")))
				default:
					t.Error("unexpected page")
				}
			}))
			ctx := context.Background()
			req := TransactionsRequest{AccountUID: "a", PSU: tc.psu}
			if _, err := c.GetTransactions(ctx, req); err != nil {
				t.Fatal("page failed")
			}
			seq := c.Transactions(ctx, req)
			if req.PSU != nil {
				req.PSU.UserAgent = "changed"
			}
			for _, err := range seq {
				if err != nil {
					t.Fatal("iterator failed")
				}
				t.Error("expected empty pages without errors")
			}
			if calls.Load() != 3 {
				t.Error("missing page")
			}
		})
	}
}

func TestTransactionsRepeatedWalk(t *testing.T) {
	t.Parallel()
	for _, start := range []string{"", "start"} {
		t.Run("from "+start, func(t *testing.T) {
			t.Parallel()
			srv := &pagedServer{pages: map[string]string{
				start:  page("next", `{"entry_reference":"first"}`),
				"next": page("", `{"entry_reference":"second"}`),
			}}
			c, _ := newTestClient(t, srv)
			seq := c.Transactions(t.Context(), TransactionsRequest{AccountUID: testAccountUID, ContinuationKey: start})
			for walk := range 2 {
				refs, err := entries(t, seq)
				if err != nil || !reflect.DeepEqual(refs, []string{"first", "second"}) {
					t.Errorf("walk %d: got %v, error %v", walk+1, refs, err)
				}
			}
			if !reflect.DeepEqual(srv.requested(), []string{start, "next", start, "next"}) {
				t.Error("unexpected continuation key sequence")
			}
		})
	}
}
