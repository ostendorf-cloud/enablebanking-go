// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrContinuationLoop means the API kept offering a next page without end. Either it returned a
// continuation key it had returned before, or the iteration passed maxTransactionPages pages.
var ErrContinuationLoop = errors.New("enablebanking: transactions continuation does not end")

// maxTransactionPages bounds the pages Transactions follows.
const maxTransactionPages = 1000

// dateLayout is the date format of the API.
const dateLayout = "2006-01-02"

// TransactionStatus is the status of a transaction. A value the API adds later passes through
// unchanged.
type TransactionStatus string

// Statuses the API documents.
const (
	// TransactionStatusBooked is an accounted transaction.
	TransactionStatusBooked TransactionStatus = "BOOK"

	// The transaction is canceled.
	TransactionStatusCancelled TransactionStatus = "CNCL" // spelling-ok: exported name, a rename breaks consumers

	// TransactionStatusHold is an account hold.
	TransactionStatusHold TransactionStatus = "HOLD"

	// TransactionStatusOther is a transaction with an unknown status.
	TransactionStatusOther TransactionStatus = "OTHR"

	// TransactionStatusPending is an expected transaction that is not booked yet.
	TransactionStatusPending TransactionStatus = "PDNG"

	// TransactionStatusRejected is a rejected transaction.
	TransactionStatusRejected TransactionStatus = "RJCT"

	// TransactionStatusScheduled is a scheduled transaction.
	TransactionStatusScheduled TransactionStatus = "SCHD"
)

// CreditDebitIndicator tells whether a transaction adds to or takes from the account.
type CreditDebitIndicator string

// Indicators the API documents.
const (
	// CreditDebitCredit is money received.
	CreditDebitCredit CreditDebitIndicator = "CRDT"

	// CreditDebitDebit is money spent.
	CreditDebitDebit CreditDebitIndicator = "DBIT"
)

// Transaction fetch strategies.
const (
	// StrategyDefault fetches the dates in DateFrom and DateTo, or the bank's default.
	StrategyDefault = "default"

	// StrategyLongest asks for the longest period the bank allows. The API ignores DateTo then.
	StrategyLongest = "longest"
)

// Party is the creditor or the debtor of a transaction.
type Party struct {
	Name string `json:"name"`
}

// BankTransactionCode is the bank's own classification of a transaction.
type BankTransactionCode struct {
	Description string `json:"description"`
	Code        string `json:"code"`
	SubCode     string `json:"sub_code"`
}

// Transaction is one entry of an account. Every field is optional, a missing or unreadable
// value leaves the zero value. It is decode only and has no MarshalJSON.
//
// The counterparty fields, the remittance information and the amounts are personal data.
type Transaction struct {
	EntryReference string
	TransactionID  string

	// Amount is the amount of the transaction as the API sends it.
	// CreditDebitIndicator gives the direction (CRDT incoming, DBIT outgoing).
	Amount               Amount
	CreditDebitIndicator CreditDebitIndicator
	Status               TransactionStatus

	// The dates are zero when the API names none or names one that is not readable. Zero means
	// unknown. A date without a time is midnight UTC.
	BookingDate     time.Time
	ValueDate       time.Time
	TransactionDate time.Time

	Creditor        Party
	Debtor          Party
	CreditorAccount AccountIdentification
	DebtorAccount   AccountIdentification

	RemittanceInformation []string
	BankTransactionCode   BankTransactionCode

	// BalanceAfterTransaction is nil when the API names no balance.
	BalanceAfterTransaction *Amount

	ReferenceNumber      string
	MerchantCategoryCode string
	Note                 string

	// ExchangeRate is the raw JSON of the exchange rate object, empty when the API names none.
	ExchangeRate json.RawMessage

	// Raw is the JSON of the transaction as the API sent it, for fields this type does not
	// cover.
	Raw json.RawMessage `json:"-"`
}

// IsBooked reports whether the bank booked the transaction.
func (t Transaction) IsBooked() bool { return t.Status == TransactionStatusBooked }

// IsPending reports whether the transaction is expected but not booked yet.
func (t Transaction) IsPending() bool { return t.Status == TransactionStatusPending }

// transactionWire is the JSON shape of one transaction. Every field stays raw and is decoded
// on its own, so a value of the wrong type costs that field and not the page.
type transactionWire struct {
	EntryReference          json.RawMessage `json:"entry_reference"`
	TransactionID           json.RawMessage `json:"transaction_id"`
	Amount                  json.RawMessage `json:"transaction_amount"`
	CreditDebitIndicator    json.RawMessage `json:"credit_debit_indicator"`
	Status                  json.RawMessage `json:"status"`
	BookingDate             json.RawMessage `json:"booking_date"`
	ValueDate               json.RawMessage `json:"value_date"`
	TransactionDate         json.RawMessage `json:"transaction_date"`
	Creditor                json.RawMessage `json:"creditor"`
	Debtor                  json.RawMessage `json:"debtor"`
	CreditorAccount         json.RawMessage `json:"creditor_account"`
	DebtorAccount           json.RawMessage `json:"debtor_account"`
	RemittanceInformation   json.RawMessage `json:"remittance_information"`
	BankTransactionCode     json.RawMessage `json:"bank_transaction_code"`
	BalanceAfterTransaction json.RawMessage `json:"balance_after_transaction"`
	ReferenceNumber         json.RawMessage `json:"reference_number"`
	MerchantCategoryCode    json.RawMessage `json:"merchant_category_code"`
	Note                    json.RawMessage `json:"note"`
	ExchangeRate            json.RawMessage `json:"exchange_rate"`
}

// lenient decodes one field. A value of the wrong type gives the zero value. The error is
// dropped on purpose, since it could only say what the field held.
func lenient[T any](raw json.RawMessage) T {
	var v T

	if json.Unmarshal(raw, &v) != nil {
		var zero T

		return zero
	}

	return v
}

// partial decodes one object field and keeps the members that decoded, so a member of the wrong
// type costs only itself.
func partial[T any](raw json.RawMessage) T {
	var v T

	// The decoder fills every member it can and reports the first mismatch. Keep what it
	// filled. The error is dropped on purpose, since it could only say what the field held.
	_ = json.Unmarshal(raw, &v)

	return v
}

func transactionAmount(raw json.RawMessage) Amount {
	w := partial[struct {
		Currency string          `json:"currency"`
		Value    json.RawMessage `json:"amount"`
	}](raw)

	a := Amount{Currency: w.Currency}
	if len(w.Value) == 0 {
		return a
	}

	// The enclosing decoder already checked the JSON syntax. Keep each number
	// exactly as written, including trailing zeros and any exponent.
	switch first := w.Value[0]; {
	case first == '"':
		a.Value = lenient[string](w.Value)
	case first == '-' || (first >= '0' && first <= '9'):
		a.Value = string(w.Value)
	}

	return a
}

// accountField decodes an account of a counterparty. An other identification of the wrong type
// leaves Other nil. The decoder would leave an empty one behind, so drop an empty one.
func accountField(raw json.RawMessage) AccountIdentification {
	a := partial[AccountIdentification](raw)

	if a.Other != nil && *a.Other == (GenericIdentification{}) {
		a.Other = nil
	}

	return a
}

// UnmarshalJSON decodes one API item and keeps its raw JSON. Only an item that is not a JSON
// object is an error. A field of the wrong type is left at its zero value.
func (t *Transaction) UnmarshalJSON(data []byte) error {
	var w transactionWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}

	*t = Transaction{
		EntryReference:          lenient[string](w.EntryReference),
		TransactionID:           lenient[string](w.TransactionID),
		Amount:                  transactionAmount(w.Amount),
		CreditDebitIndicator:    lenient[CreditDebitIndicator](w.CreditDebitIndicator),
		Status:                  lenient[TransactionStatus](w.Status),
		BookingDate:             parseAPIDate(w.BookingDate),
		ValueDate:               parseAPIDate(w.ValueDate),
		TransactionDate:         parseAPIDate(w.TransactionDate),
		Creditor:                partial[Party](w.Creditor),
		Debtor:                  partial[Party](w.Debtor),
		CreditorAccount:         accountField(w.CreditorAccount),
		DebtorAccount:           accountField(w.DebtorAccount),
		RemittanceInformation:   lenient[[]string](w.RemittanceInformation),
		BankTransactionCode:     partial[BankTransactionCode](w.BankTransactionCode),
		BalanceAfterTransaction: lenient[*Amount](w.BalanceAfterTransaction),
		ReferenceNumber:         lenient[string](w.ReferenceNumber),
		MerchantCategoryCode:    lenient[string](w.MerchantCategoryCode),
		Note:                    lenient[string](w.Note),
		// The decoder reuses data after the call, so keep copies.
		Raw: append(json.RawMessage(nil), data...),
	}

	if raw := bytes.TrimSpace(w.ExchangeRate); len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
		t.ExchangeRate = append(json.RawMessage(nil), raw...)
	}

	return nil
}

// parseAPIDate reads a date as YYYY-MM-DD or as an RFC 3339 timestamp. It returns the zero time
// for a missing, null or unreadable value.
func parseAPIDate(raw json.RawMessage) time.Time {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return time.Time{}
	}

	if d, err := time.Parse(dateLayout, text); err == nil {
		return d
	}

	if d, err := time.Parse(time.RFC3339, text); err == nil {
		return d.UTC()
	}

	return time.Time{}
}

// TransactionsRequest selects the transactions of one account.
//
// The bank decides what it honors. Filtering does not work on every ASPSP and not on every
// sandbox: some banks and sandboxes ignore filters. Never assume that the transactions lie in the
// date range or carry the requested status. Check the dates and the status of each transaction.
type TransactionsRequest struct {
	// AccountUID is the account identifier from the session. It is required.
	AccountUID string

	// DateFrom and DateTo bound the booking dates, both inclusive. The client sends the UTC
	// date and no time. A zero value leaves the bound out. DateTo needs DateFrom.
	DateFrom time.Time
	DateTo   time.Time

	// Status filters by status. Empty leaves the filter out.
	Status TransactionStatus

	// Strategy is StrategyDefault or StrategyLongest. Empty leaves it out.
	Strategy string

	// ContinuationKey continues after the page that returned it. A key is valid only in the
	// session that got it.
	ContinuationKey string

	// PSU supplies headers for a person-triggered fetch. Nil or an empty value
	// sends none. Transactions copies the values when the iterator is created.
	PSU *PSUHeaders
}

// validate checks the request. The errors name the field and never its value.
func (r TransactionsRequest) validate() error {
	// The uid becomes one path segment. Refuse what the request builder would refuse, so the
	// caller gets ErrInvalidRequest before a token is signed.
	if r.AccountUID == "" || r.AccountUID == "." || r.AccountUID == ".." || strings.ContainsAny(r.AccountUID, "/?#") {
		return invalidField("account uid")
	}

	if !r.DateTo.IsZero() && r.DateFrom.IsZero() {
		return invalidField("date to without date from")
	}

	if !r.DateFrom.IsZero() && !r.DateTo.IsZero() &&
		r.DateFrom.UTC().Format(dateLayout) > r.DateTo.UTC().Format(dateLayout) {
		return invalidField("date from after date to")
	}

	switch r.Strategy {
	case "", StrategyDefault, StrategyLongest:
	default:
		return invalidField("strategy")
	}

	return nil
}

func (r TransactionsRequest) query() url.Values {
	query := url.Values{}

	if !r.DateFrom.IsZero() {
		query.Set("date_from", r.DateFrom.UTC().Format(dateLayout))
	}

	if !r.DateTo.IsZero() {
		query.Set("date_to", r.DateTo.UTC().Format(dateLayout))
	}

	if r.Status != "" {
		query.Set("transaction_status", string(r.Status))
	}

	if r.Strategy != "" {
		query.Set("strategy", r.Strategy)
	}

	if r.ContinuationKey != "" {
		query.Set("continuation_key", r.ContinuationKey)
	}

	return query
}

// TransactionsPage is one page of transactions.
type TransactionsPage struct {
	Transactions []Transaction

	// ContinuationKey fetches the next page. It is empty on the last page.
	ContinuationKey string

	// Raw is the JSON of the page as the API sent it.
	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON decodes a page and keeps its raw JSON.
func (p *TransactionsPage) UnmarshalJSON(data []byte) error {
	var w struct {
		Transactions    []Transaction `json:"transactions"`
		ContinuationKey *string       `json:"continuation_key"`
	}

	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}

	*p = TransactionsPage{
		Transactions: w.Transactions,
		Raw:          append(json.RawMessage(nil), data...),
	}

	if w.ContinuationKey != nil {
		p.ContinuationKey = *w.ContinuationKey
	}

	return nil
}

// GetTransactions fetches one page of transactions. Follow ContinuationKey for the next page, or
// use Transactions to do that.
func (c *Client) GetTransactions(ctx context.Context, req TransactionsRequest) (*TransactionsPage, error) {
	if err := req.validate(); err != nil {
		return nil, err
	}

	var psu PSUHeaders
	if req.PSU != nil {
		psu = *req.PSU
	}

	var page TransactionsPage

	err := c.do(ctx, call{
		op:       "get transactions",
		method:   http.MethodGet,
		segments: []string{"accounts", req.AccountUID, "transactions"},
		query:    req.query(),
		psu:      psu,
	}, &page)
	if err != nil {
		return nil, err
	}

	return &page, nil
}

// Transactions iterates over the transactions of an account and follows the continuation key
// page by page until the API names none. A request that carries a ContinuationKey starts there.
//
// The first error ends the iteration. It is yielded once with a zero Transaction. The iteration
// also ends when the caller stops it, and the context is checked before each page. A page
// without transactions that names a key is followed. A key that repeats, or more than 1000
// pages, ends the iteration with ErrContinuationLoop.
//
// Transactions arrive as the bank sends them, see TransactionsRequest on filtering.
func (c *Client) Transactions(ctx context.Context, initial TransactionsRequest) iter.Seq2[Transaction, error] {
	if initial.PSU != nil {
		psu := *initial.PSU
		initial.PSU = &psu
	}

	return func(yield func(Transaction, error) bool) {
		req := initial
		if err := req.validate(); err != nil {
			yield(Transaction{}, err)

			return
		}

		// The guard keeps a digest of each key, never the key.
		seen := map[[sha256.Size]byte]struct{}{}
		if req.ContinuationKey != "" {
			seen[sha256.Sum256([]byte(req.ContinuationKey))] = struct{}{}
		}

		for pages := 0; ; pages++ {
			if err := ctx.Err(); err != nil {
				yield(Transaction{}, fmt.Errorf("enablebanking: get transactions: %w", err))

				return
			}

			if pages >= maxTransactionPages {
				yield(Transaction{}, fmt.Errorf("enablebanking: get transactions: %w", ErrContinuationLoop))

				return
			}

			page, err := c.GetTransactions(ctx, req)
			if err != nil {
				yield(Transaction{}, err)

				return
			}

			for _, tx := range page.Transactions {
				if !yield(tx, nil) {
					return
				}
			}

			if page.ContinuationKey == "" {
				return
			}

			digest := sha256.Sum256([]byte(page.ContinuationKey))
			if _, ok := seen[digest]; ok {
				yield(Transaction{}, fmt.Errorf("enablebanking: get transactions: %w", ErrContinuationLoop))

				return
			}

			seen[digest] = struct{}{}
			req.ContinuationKey = page.ContinuationKey
		}
	}
}
