<!-- markdownlint-disable MD013 MD033 MD036 MD041 -->
<div align="center">

<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/wordmark-dark.svg">
    <img src=".github/assets/wordmark.svg" alt="enablebanking-go" height="48">
  </picture>
</h1>

**A Go client for the account information flow of the Enable Banking API**

[![Release](https://img.shields.io/github/v/release/ostendorf-cloud/enablebanking-go?style=flat-square&labelColor=24292f&color=00656e)](https://github.com/ostendorf-cloud/enablebanking-go/releases/latest)
[![License](https://img.shields.io/badge/license-Apache--2.0-00656e?style=flat-square&labelColor=24292f)](LICENSE)
[![CI](https://img.shields.io/github/actions/workflow/status/ostendorf-cloud/enablebanking-go/check.yaml?label=CI&style=flat-square&labelColor=24292f)](https://github.com/ostendorf-cloud/enablebanking-go/actions/workflows/check.yaml)
[![Scorecard](https://img.shields.io/ossf-scorecard/github.com/ostendorf-cloud/enablebanking-go?label=scorecard&style=flat-square&labelColor=24292f&color=00656e)](https://scorecard.dev/viewer/?uri=github.com/ostendorf-cloud/enablebanking-go)

**[📚 Documentation](docs/)** · **[🤝 Contributing](CONTRIBUTING.md)** · **[🔒 Security](SECURITY.md)**

</div>

---

## ✨ What it is

enablebanking-go is a Go module. Your program uses it to let a user authorize at their bank and to
read accounts, balances and transactions through the Enable Banking API.

- It signs the RS256 JWTs that the API expects and reuses a token for half of its lifetime.
- `Transactions` is an iterator. It loads the next page when your loop reaches it.
- An expired consent, a revoked consent, a rate limit and an unavailable bank each have their own
  error for `errors.Is`.
- It keeps no session and has no storage, no scheduler and no HTTP handler for the redirect. Your
  program owns these parts.
- It imports only the Go standard library.

The module does not start payments. The [known limits](docs/03.concepts/2.known-limits.md) list what
is not verified against the live API.

## 🎯 Compared with other Go clients

Another project fits better in these cases, as of December 24, 2026:

- [marefr/enablebankinggo](https://github.com/marefr/enablebankinggo) also covers the Control Panel
  API, sends PSU headers and reads the details of one transaction. You follow the continuation key of
  transaction lists yourself.
- [mheers/enablebanking-golang](https://github.com/mheers/enablebanking-golang) computes a
  fingerprint per transaction to find duplicates and sends PSU headers. Its client stores the
  session, and it collects up to 50 pages of transactions before it returns.
- [KostLabs/go-enablebanking](https://github.com/KostLabs/go-enablebanking) reads any path of the API
  with `GetRaw`. It has no call for transactions.
- The [official samples](https://github.com/enablebanking/enablebanking-api-samples) show payment
  initiation in Go. They are example code to copy, not a module to import.

## 📦 Install

You need Go 1.27 or newer, the id of your Enable Banking application and its RSA private key in PEM
form.

```sh
go get github.com/ostendorf-cloud/enablebanking-go
```

## 🚀 Quick start

`appID` is the application id and `pemKey` holds the bytes of the private key. The code prints how
many German banks the API can connect to:

```go
signer, err := enablebanking.NewSigner(appID, pemKey)
if err != nil {
    return err
}
client, err := enablebanking.New(signer)
if err != nil {
    return err
}
banks, err := client.ListASPSPs(ctx, enablebanking.ListASPSPsOptions{Country: "DE"})
fmt.Println(len(banks), err)
```

[First request](docs/01.getting-started/3.first-request.md) has the complete program with imports and
an HTTP timeout.

## 📚 Documentation

- [Connect a bank](docs/02.guides/1.connect-a-bank.md) covers the authorization, the redirect and the
  session.
- [Read transactions](docs/02.guides/4.read-transactions.md) covers the iterator and single pages.
- [Client options](docs/04.reference/1.client-options.md) and [errors](docs/04.reference/3.errors.md)
  are the reference.
- [Versions and releases](docs/05.operations/1.versions-and-releases.md) explains how to pin a
  version.

The German pages are in [docs/de](docs/de/).

## 🤝 Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) explains how to build the module, run the checks and propose a
change.

## 🔒 Security

Report a vulnerability in private, as [SECURITY.md](SECURITY.md) describes.

## 📄 License

[Apache License 2.0](LICENSE).
