# Changelog

## [v0.2.1](https://github.com/ostendorf-cloud/enablebanking-go/compare/v0.2.0...v0.2.1) (2026-12-29)

### Bug Fixes

- **client:** resolve five consumer regressions (#31)

## [v0.2.0](https://github.com/ostendorf-cloud/enablebanking-go/compare/v0.1.0...v0.2.0) (2026-12-28)

### Breaking Changes

- **client:** send PSU headers for user-triggered operations (#27)

### Features

- **transactions:** preserve numeric amounts as exact text (#26)
- add the landing page in English and German (#22)
- add the documentation site in English and German (#19)

### Bug Fixes

- stop when a release or signature lookup is unclear (#24)

## v0.1.0 (2026-12-06)

### Features

- **transaction:** read transactions and follow the continuation key ([#7](https://github.com/ostendorf-cloud/enablebanking-go/pull/7))
- **account:** read account details and balances ([#6](https://github.com/ostendorf-cloud/enablebanking-go/pull/6))
- **auth:** start authorization and manage sessions ([#5](https://github.com/ostendorf-cloud/enablebanking-go/pull/5))
- **aspsp:** list ASPSPs with country and PSU type filters ([#4](https://github.com/ostendorf-cloud/enablebanking-go/pull/4))
- **client:** add client core and typed API errors ([#3](https://github.com/ostendorf-cloud/enablebanking-go/pull/3))
- **auth:** sign RS256 JWTs from a caller supplied PEM key ([#2](https://github.com/ostendorf-cloud/enablebanking-go/pull/2))
- add module skeleton

### Bug Fixes

- close the findings of the pre-release review ([#9](https://github.com/ostendorf-cloud/enablebanking-go/pull/9))
