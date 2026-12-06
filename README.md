# enablebanking-go

Go client for the Enable Banking API.

## What it does

- Signs the JWTs the API expects and sends authenticated requests.
- Covers the account information flow: banks, authorisation, sessions, accounts, balances and
  transactions.
- Returns typed errors you test with `errors.Is` and `errors.As`.
- Holds no state. It has no storage, no scheduler and no HTTP handler for the callback.

## Status

- The module is `v0.x`. The API may change.
- It stays below `v1` until both consumers ran against the sandbox and one real bank each.

## Install

```sh
go get github.com/ostendorf-cloud/enablebanking-go
```

## Use

The snippets share `ctx`, `appID`, `pemBytes` and `err`. Check `err` after every call.

### Build the client

- `pemBytes` is the PEM of the application private key. Use `NewSignerFromReader` for a reader.

```go
signer, err := enablebanking.NewSigner(appID, pemBytes)
client, err := enablebanking.New(signer,
    enablebanking.WithHTTPClient(&http.Client{Timeout: 20 * time.Second}),
    enablebanking.WithTokenTTL(time.Hour),
)
```

### Find a bank and start the authorisation

- `ValidUntil` must not exceed now plus `ASPSP.MaximumConsentValidity`.
- `State` is returned unchanged on the redirect. Use an unguessable value and compare it.

```go
banks, err := client.ListASPSPs(ctx, enablebanking.ListASPSPsOptions{Country: "DE"})
bank := banks[0]

auth, err := client.StartAuth(ctx, enablebanking.StartAuthRequest{
    ASPSP:       enablebanking.ASPSPRef{Name: bank.Name, Country: bank.Country},
    State:       state,
    RedirectURL: "https://app.example.com/callback",
    ValidUntil:  time.Now().Add(30 * 24 * time.Hour),
})
// Send the user to auth.URL.
```

### Create the session

- The caller owns the callback handler. The module has none.
- The bank redirects the user to `RedirectURL` with a `code` query parameter.
- The code is a secret and valid once.

```go
session, err := client.CreateSession(ctx, code)

expires := session.ValidUntil // consent expiry, zero when unknown
uid := session.Accounts[0].UID
```

- Store `session.ID` like a credential.
- Store `ValidUntil` to warn the user before the consent ends.

### Read accounts, balances and transactions

```go
details, err := client.GetAccountDetails(ctx, uid)

balances, err := client.GetBalances(ctx, uid)
balance, ok := enablebanking.PickBalance(balances,
    enablebanking.BalanceClosingBooked, enablebanking.BalanceInterimAvailable)
if ok {
    fmt.Println(balance.Amount.Value, balance.Amount.Currency)
}
```

`Transactions` follows the continuation key page by page and stops at the first error.

```go
req := enablebanking.TransactionsRequest{
    AccountUID: uid,
    DateFrom:   time.Now().AddDate(0, -1, 0),
}
for tx, err := range client.Transactions(ctx, req) {
    if err != nil {
        return err
    }
    if tx.IsBooked() {
        fmt.Println(tx.BookingDate.Format(time.DateOnly), tx.Amount.Value)
    }
}
```

`GetTransactions` fetches one page. Follow `ContinuationKey` yourself for control over paging.

```go
page, err := client.GetTransactions(ctx, req)
for err == nil && page.ContinuationKey != "" {
    req.ContinuationKey = page.ContinuationKey
    page, err = client.GetTransactions(ctx, req)
}
```

### End the session

```go
err = client.DeleteSession(ctx, session.ID)
```

## Errors

Test a kind with `errors.Is`. Never match on error text.

| Error | Meaning |
| --- | --- |
| `ErrConsentExpired` | The session expired. The user has to authorise again. |
| `ErrConsentRevoked` | The session was revoked or closed. The user has to authorise again. |
| `ErrRateLimited` | The bank refused the request. Wait for `RetryAfter`. |
| `ErrUnauthorized` | The API did not accept the application credentials. |
| `ErrBankUnavailable` | The bank did not answer or answered with an error. |
| `ErrInvalidRequest` | The client refused the request before it sent anything. |
| `ErrInvalidResponse` | The API answered success without what the call needs. |
| `ErrContinuationLoop` | The API kept offering a next page without end. |

- `RetryAfter` comes from the `Retry-After` header, and is six hours when the response has none.
- Plan for about four syncs per day per account to stay below the bank rate limits.
- `ErrInvalidRequest`, `ErrInvalidResponse` and `ErrContinuationLoop` are not `APIError` values.

```go
var apiErr *enablebanking.APIError
switch {
case errors.Is(err, enablebanking.ErrConsentExpired),
    errors.Is(err, enablebanking.ErrConsentRevoked):
    // Ask the user to authorise again.
case errors.Is(err, enablebanking.ErrRateLimited) && errors.As(err, &apiErr):
    time.Sleep(apiErr.RetryAfter) // or schedule the next sync after it
case errors.As(err, &apiErr):
    fmt.Println(apiErr.Op, apiErr.Status, apiErr.Code)
}
```

## Known limits

- The module holds no state. The caller stores sessions, consent expiry and sync times.
- The module logs nothing by default. `WithLogger` logs operation, status and duration, never
  tokens, identifiers or bodies.
- Banks and sandboxes do not honour every date or status filter. Check dates and status of each
  transaction.
- Response fields are modelled from the vendor reference. They have not run against the live API.
  `Raw` holds the original JSON of every response object.
- Money values are decimal strings in `Amount.Value`. Parse them with a decimal type.

## Configuration

- The private key comes from the caller as bytes or a reader. The module never reads a path.
- The application id is the first argument of `NewSigner`.

| Option | Purpose | Default |
| --- | --- | --- |
| `WithBaseURL` | Base URL, for example an `httptest` server | `https://api.enablebanking.com` |
| `WithHTTPClient` | HTTP client | 30 second timeout |
| `WithLogger` | `slog` logger | discards everything |
| `WithTokenTTL` | Lifetime of the JWTs, at most 24 hours | one hour |

- Sandbox applications use the same host as production.

## Development

```sh
task setup
task check
task --list
```

## Releasing

- `release-me` opens a release pull request from the Conventional Commits on `main`.
- Merging it tags the version. The module is released by tag only.

## License

Apache-2.0, see `LICENSE`.
