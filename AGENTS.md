# enablebanking-go

Go client module for the Enable Banking API, shared by fintrack and solobill. The baseline rules
apply and are not repeated here.

## Layout

- Root package `enablebanking`: the client, JWT auth, typed errors and the API calls.
- `doc.go`: package comment.
- `auth.go`: `Signer`, RS256 JWTs from a PEM key given as bytes or a reader.
- `client.go`: `Client`, options, request building, token cache and response decoding.
- `errors.go`: `APIError`, the error kinds and the `Retry-After` handling.
- `amount.go`: `Amount`, a money value kept as a decimal string.
- `aspsp.go`: `ListASPSPs` and the `ASPSP` type.
- `auth_flow.go`: `StartAuth`, its request and response, and `ErrInvalidRequest`.
- `session.go`: `CreateSession`, `GetSession`, `DeleteSession` and the `Session` type.
- `account.go`: account details, balances and `PickBalance`.
- `transaction.go`: `GetTransactions`, the `Transactions` iterator and the `Transaction` type.
- `*_test.go`: tests next to each file, with a throwaway key and an `httptest` server.
- `scripts/`: Python scripts for the checks (license headers, SPDX, commits, spelling, wording),
  shared by the tasks and CI. Their tests are in `tests/`, run by `task check:scripts-test`.
- `hooks/git/`: the `commit-msg` hook, a thin Python file that calls `scripts/commit_msg.py`.
  `task setup` sets `core.hooksPath` to it.
- `release-me.yaml`: release configuration. The module is released by tag only.

## Commands

```sh
task setup           # mise install and the commit-msg hook
task check           # every check, in parallel
task check:<name>    # one check, for example task check:go-test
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

## Deviations

- No `AGENTS.md` line limit job yet: the shared check needs a checksummed task include.
- No `v0` major tag: the module is a library, consumers pin a version.
- README carries Errors, Known limits and Releasing sections, because consumers need them beside
  the usage.
- `renovate-config` runs as the reusable workflow of `ostendorf-cloud/workflows`, not as a task.
