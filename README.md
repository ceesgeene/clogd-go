# clogd-go

[CLOGD (Compact Log Directives)](https://github.com/clogd/clogd-spec) for Go: decide through
`LOG_*` environment variables which records reach which sink.

| Package | What |
| --- | --- |
| [`clogd`](https://pkg.go.dev/github.com/clogd/clogd-go) | The configuration: reads the variables, compiles a filter per sink. Implements the Core, Fields, Patterns and Spans profiles. Standard library only. |
| [`clogdslog`](clogdslog) | A `log/slog` handler that sends each record to the sinks whose filter passes it. |

```go
config, err := clogd.Load(
    []string{"LOG=stderr: warning, app=debug, !app.health"},
    clogd.Options{Separator: "."},
)
if err != nil {
    return err // a refused configuration: every diagnostic is in the *clogd.ConfigError
}
filter, _ := config.Filter("stderr")
filter.MayAllow(5, "app.orders")         // true
filter.MayAllow(21, "app.health.probe") // false
```

With `slog`, the channel is a `channel` attribute set with `Logger.With`:

```go
logger, config, sinkErrs, err := clogdslog.New(
    []clogdslog.SinkDef{clogdslog.StderrSink},
    clogdslog.Options{Options: clogd.Options{Context: "web"}},
)
if err != nil {
    return err
}
for _, d := range config.Diagnostics() {
    logger.Warn(d.String())
}
for _, err := range sinkErrs {
    logger.Error(err.Error())
}
logger.With("channel", "orders").Info("order paid", "order", 1042)
```

Go 1.22 or later.

## API

`Load(env, Options)` takes the environment as `NAME=value` entries (nil reads `os.Environ()`) and
an options struct whose zero value is the default: the `LOG_` prefix, every profile and
`OnError: Throw`. Whether to offer a builder alongside it is an open decision.

## Development

```bash
git clone https://github.com/clogd/clogd-spec ../clogd-spec
go work init . ../clogd-spec
go test -race ./...
go vet ./...
test -z "$(gofmt -l .)"
```

The conformance tests take the vectors from the `github.com/clogd/clogd-spec` module. Until a
version of it is tagged, a Go workspace with a checkout of the spec provides it, as above and in
CI. To run the tests against another directory of vector files, set `CLOGD_VECTORS` to it.

## License

MIT
