# Contributing

## Set up

```sh
task setup
```

`task setup` installs the pinned tools with `mise` and sets `git config core.hooksPath hooks/git`.
The hook refuses a commit message that is not a Conventional Commit or has no `Signed-off-by`
line. It needs `python3` on the path.

## Build from source

```sh
task build
task check:go-test
```

The module is a library. `task build` compiles every package, and there is no binary. Use it
from another module with `go get github.com/ostendorf-cloud/enablebanking-go`.

## Documentation

The pages are in `docs/` (English, the source) and `docs/de/` (German). The app that builds them is
`apps/docs`.

```sh
task dev:docs
```

`task dev:docs` serves the site with reload on `127.0.0.1:3100`. A change that a user sees updates
the pages in both languages.

## Checks

```sh
task check
```

`task check` runs every check in parallel. Each check is its own task named `check:<name>`, and
`task --list` shows them with a description. CI runs one job per check, named like the check.
Each job is a required status of `main`.

- `check:go-lint`, `check:go-vet`, `check:go-test`, `check:go-mod` and `check:go-vuln` cover the
  Go code. The tests run with the race detector and write a coverage profile.
  `check:go-vuln` needs the network.
- `check:build` compiles every package.
- `check:license-headers` and `check:license-spdx` check that every source file starts with an
  SPDX line that names the license in `LICENSE`. `task fix:license-headers` adds a missing line.
- `check:commit-subjects` and `check:commit-signoff` check the commits of the range from
  `origin/main`. `check:commit-signatures` asks GitHub whether every commit of the pull request
  is verified and does nothing outside a pull request.
- `check:spelling` and `check:wording` check the prose. Text uses American spelling.
- `check:gitignore` fails when the `.gitignore` differs from the stacks in its managed region.
  `task gitignore:sync` renders the region again after a tool update. Own lines go below the
  region, each with a comment that says why.
- `check:scripts-lint` and `check:scripts-test` cover the Python scripts and their tests.
- `check:markdown`, `check:yaml` and `check:actions` lint Markdown, YAML and the workflows.
- `check:secrets` scans the git history for secrets.
- `check:docs-i18n`, `check:docs-links`, `check:docs-lint`, `check:docs-test` and
  `check:docs-typecheck` cover the documentation and its app.
- `check:chart-docs`, `check:chart-kubeconform`, `check:chart-lint` and `check:chart-unittest`
  cover the chart in `charts/enablebanking-go`. `check:chart-kubeconform` needs the network.
- `check:image` builds the docs image and runs it hardened. `check:chart-install` installs the chart
  into a throwaway k3s cluster. Both need a container engine, `podman` unless `ENGINE` names another.
  `check:chart-install` needs one that runs privileged containers.

`task fmt` formats the Go code and the Python scripts.

## Commits and pull requests

- Conventional Commit: `type(scope): subject`, at most 72 characters.
- Every commit is signed and has a `Signed-off-by` line: `git commit -s -S`.
- One feature per pull request, with its tests.
- Never put a token, a key or a real account number in a test or a file. Tests use a generated
  throwaway key and an `httptest` server.
