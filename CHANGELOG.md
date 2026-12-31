# Changelog

All notable changes to `github.com/clogd/clogd-go` are listed here. The module follows
[Semantic Versioning](https://semver.org/); before 1.0.0 a minor version may break the API.

## [Unreleased]

## [0.1.0] - 2026-12-31

First release, implementing [CLOGD 0.2](https://clogd.github.io/spec/0.2/).

### Added

- `clogd`: every profile. Sinks from `LOG_SINKS`, `LOG` and contexts; levels per channel with
    globs, level ranges, groups and the channel hierarchy; vetoes; field, pattern and span
    filters, with Go's `regexp` (RE2) checked against the portable subset by default; sink
    options, secret options and sink families; configuration exports; Throw, Block and Drop on
    errors. `Load(env, Options)`, where every zero value is the default. Passes every conformance
    vector; standard library only.
- `clogdslog`: a `log/slog` handler that sends each record to the sinks whose filter passes it,
    with the channel from a `channel` attribute set with `Logger.With`.

Go 1.22 or later.

[Unreleased]: https://github.com/clogd/clogd-go/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/clogd/clogd-go/releases/tag/v0.1.0
