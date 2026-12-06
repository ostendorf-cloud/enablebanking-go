# enablebanking-go

Go client for the Enable Banking API.

## Status

- Not usable yet. The scope is in the issues of this repository.

## Install

```sh
go get github.com/ostendorf-cloud/enablebanking-go
```

## Configuration

- The application id and the private key PEM come from the caller.
- The base URL is configuration, for sandbox and production.

## Development

```sh
mise install
task check
```

## Releasing

- `release-me` opens a release pull request from the Conventional Commits on `main`.
- Merging it tags the version. The module stays below `v1` until both consumers ran against the
  sandbox and one real bank each.

## License

Apache-2.0, see `LICENSE`.
