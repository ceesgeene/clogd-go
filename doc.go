// Package clogd implements CLOGD (Compact Log Directives): logging configuration from LOG_*
// environment variables. It reads the variables once, by name, and compiles one filter per sink.
//
//	config, err := clogd.Load(nil, clogd.Options{
//		Sinks:     []clogd.Sink{{Name: "stderr"}, {Name: "file_*", Options: []clogd.Option{{Name: "path"}}}},
//		Separator: ".",
//	})
//	if err != nil {
//		return err // a refused configuration: every diagnostic is in the *ConfigError
//	}
//	filter, _ := config.Filter("stderr")
//	filter.MayAllow(int(clogd.LevelDebug), "orders.payment")
//
// The package implements the Core profile and the extended profiles Fields, Patterns and Spans.
package clogd
