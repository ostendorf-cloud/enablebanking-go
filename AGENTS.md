# enablebanking-go

Go client module for the Enable Banking API, shared by fintrack and solobill. The baseline rules
apply and are not repeated here.

## Layout

- Root package `enablebanking`: the client, JWT auth, typed errors and the API calls.
- `scripts/`: license header checks, shared by `task lint:license` and CI.
- `release-me.yaml`: release configuration. The module is released by tag only.

## Commands

```sh
task setup           # mise install
task check           # every check, one after another
task --list          # one target per check: lint:*, test:*, build
```

- One task target per check and one CI job per target. CI calls the small targets, never `check`.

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
