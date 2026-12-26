# enablebanking-go

Go client module for the Enable Banking API, shared by Cashflut and solobill. The baseline rules
apply and are not repeated here.

## Layout

- Root package `enablebanking`: the client, JWT auth, typed errors and the API calls.
- `doc.go`: package comment.
- `auth.go`: `Signer`, RS256 JWTs.
- `client.go`: `Client`, options, requests, token cache, decoding.
- `errors.go`: `APIError`, the error kinds and the `Retry-After` handling.
- `amount.go`: `Amount`, a money value kept as a decimal string.
- `aspsp.go`: `ListASPSPs` and the `ASPSP` type.
- `auth_flow.go`: `StartAuth`, its request and response, and `ErrInvalidRequest`.
- `session.go`: `CreateSession`, `GetSession`, `DeleteSession` and the `Session` type.
- `account.go`: account details, balances and `PickBalance`.
- `transaction.go`: `GetTransactions`, the `Transactions` iterator and the `Transaction` type.
- `*_test.go`: tests next to each file.
- `scripts/`: Python scripts for checks, image and release. Their tests are in `tests/`.
- `hooks/git/`: the `commit-msg` hook.
- `docs/`, `apps/docs/`: documentation pages (English and German) and their duxt app.
- `apps/landing/`: the landing page (English and German), a Nuxt app.
- `build/docs/`, `build/landing/`, `charts/enablebanking-go/`: the two images and their one chart.
- `release-me.yaml`: the module is released by tag, the images and chart by the release workflow.

## Commands

```sh
task setup           # mise install and the commit-msg hook
task check           # every check, in parallel
task check:<name>    # one check, for example task check:go-test
task dev:docs        # the docs site on 127.0.0.1:3100
task dev:landing     # the landing page on 127.0.0.1:3200
task --list          # one target per check: check:*, build, fmt, fix:*
```

- One task target per check and one CI job per target, named like the check. CI calls the small
  targets, never `check`.

## Constraints

- No state: no storage, no scheduler, no HTTP handler for the callback.
- `context.Context` on every call. `http.Client` and base URL are injectable.
- Never log tokens, JWTs, session ids, IBANs or response bodies.
- The private key comes from the caller as bytes or a reader, never from a path in the module.
- No real credentials anywhere. Tests use a generated throwaway key and an `httptest` server.
- Errors are typed and wrapped with `%w`. Callers never match on strings.

## German terms

German texts address the reader as "du".

- transaction: der Umsatz, never "Transaktion"
- balance: der Saldo, plural "die Salden"
- consent: die Zustimmung
- authorization: die Autorisierung, for the person "bei der Bank zustimmen"
- session: die Session
- redirect: die Weiterleitung, the setting is "die Redirect-URL"
- continuation key: der Fortsetzungsschlüssel
- sync: der Abruf
- account information flow: "Kontoinformationen abrufen", never "Kontoinformationsablauf"
- application id: die ID der Anwendung, "Anwendungs-ID" where space is short
- zero time: der Nullwert von `time.Time`, never "Nullzeit"
- token: das Token
- rate limit: das Rate-Limit
- state, stateless: word around it: "speichert nichts" and what your program stores, never "hält
  keinen Zustand"
- theme (menu): die Darstellung
- repository: das Repository

## Deviations

- No `AGENTS.md` line limit job yet: the shared check needs a checksummed task include.
- No `v0` major tag: the module is a library, consumers pin a version.
