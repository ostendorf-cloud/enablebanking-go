# enablebanking-go

Go client for the Enable Banking API.

## What it does

- Signs the JWTs the API expects and sends authenticated requests.
- Covers the account information flow: banks, authorization, sessions, accounts, balances and
  transactions.
- Returns typed errors you test with `errors.Is` and `errors.As`.
- Holds no state. It has no storage, no scheduler and no HTTP handler for the callback.

## Install

- The module needs Go 1.27.

```sh
go get github.com/ostendorf-cloud/enablebanking-go
```

## Use

The snippets share `ctx`, `appID`, `pemBytes`, `state`, `code` and `err`. Check `err` after every
call.

### Build the client

- `pemBytes` is the PEM of the application private key. Use `NewSignerFromReader` for a reader.

```go
signer, err := enablebanking.NewSigner(appID, pemBytes)
client, err := enablebanking.New(signer,
    enablebanking.WithHTTPClient(&http.Client{Timeout: 20 * time.Second}),
    enablebanking.WithTokenTTL(time.Hour),
)
```

### Find a bank and start the authorization

- `ValidUntil` must not exceed now plus `ASPSP.MaximumConsentValidity`.
  Per the vendor reference, not verified against the live API.
- `State` comes back unchanged as a query parameter on the redirect.
  Per the vendor reference, not verified against the live API.
- Use an unguessable `State` and compare it on return.

```go
banks, err := client.ListASPSPs(ctx, enablebanking.ListASPSPsOptions{Country: "DE"})
bank := banks[0]

auth, err := client.StartAuth(ctx, enablebanking.StartAuthRequest{
    ASPSP:       enablebanking.ASPSPRef{Name: bank.Name, Country: bank.Country},
    State:       state,
    RedirectURL: "https://app.example.com/callback",
    ValidUntil:  time.Now().Add(30 * 24 * time.Hour),
})
fmt.Println("send the user to", auth.URL)
```

### Create the session

- The caller owns the callback handler. The module has none.
- The handler reads the authorization code from the redirect and passes it to `CreateSession`.

```go
session, err := client.CreateSession(ctx, code)

fmt.Println(session.ValidUntil.Format(time.DateOnly)) // consent expiry, zero when unknown
uid := session.Accounts[0].UID
```

- `Session.Accounts` can be empty. `AccountUIDs` holds the account ids then.
- Store `session.ID` like a credential.
- Store `ValidUntil` to warn the user before the consent ends.

### Read accounts, balances and transactions

```go
details, err := client.GetAccountDetails(ctx, uid)
fmt.Println(details.Currency)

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
for {
    page, err := client.GetTransactions(ctx, req)
    if err != nil {
        return err
    }
    for _, tx := range page.Transactions {
        fmt.Println(tx.Amount.Value)
    }
    if page.ContinuationKey == "" {
        break
    }
    req.ContinuationKey = page.ContinuationKey
}
```

### End the session

```go
err = client.DeleteSession(ctx, session.ID)
```

## Documentation

Start at [docs/index.md](docs/index.md). It holds the guides, the client options, the errors, the
known limits and how a release is cut. German pages are in [docs/de](docs/de/index.md).

## Development

```sh
task setup
task check
task --list
```

## License

Apache-2.0, see [LICENSE](LICENSE).
