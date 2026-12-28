package clogdslog

import (
	"cmp"
	"fmt"
	"io"
	"log/slog"
	"os"

	clogd "github.com/clogd/clogd-go"
)

// Factory builds the inner handler of one sink from its options (LOG_<SINK>_<OPTION>). An inner
// handler must not filter on level itself, or it hides records CLOGD lets through: use
// slog.Level(-8), severity 1.
type Factory func(options map[string]string) (slog.Handler, error)

// SinkDef is a sink the application offers: a name, or a family such as file_*, the options it
// reads and the factory that builds it. The order counts: the first definition a sink matches wins.
type SinkDef struct {
	Name    string
	Options []clogd.Option
	New     Factory
}

// Options are clogd's options, whose Sinks New fills from its sink definitions, plus the handler's
// own.
type Options struct {
	clogd.Options
	Env        []string // NAME=value; nil = os.Environ()
	ChannelKey string   // default "channel"
}

// New loads the configuration and returns a logger over every active sink. A sink that passes
// nothing is not built; a factory error skips that sink and is returned in sinkErrs. err is what
// clogd.Load returns for a refused configuration; the logger is nil then.
func New(sinks []SinkDef, opts Options) (logger *slog.Logger, config *clogd.Config, sinkErrs []error, err error) {
	opts.Sinks = make([]clogd.Sink, len(sinks))
	for i, s := range sinks {
		opts.Sinks[i] = clogd.Sink{Name: s.Name, Options: s.Options}
	}
	config, err = clogd.Load(opts.Env, opts.Options)
	if err != nil {
		return nil, nil, nil, err
	}
	h := &Handler{channelKey: cmp.Or(opts.ChannelKey, "channel"), attrs: map[string]any{}}
	for _, name := range config.Sinks() {
		f, ok := config.Filter(name)
		i, declared := config.Declaration(name)
		if !ok || f.IsOff() || !declared || sinks[i].New == nil {
			continue
		}
		inner, err := sinks[i].New(config.Options(name))
		if err != nil {
			sinkErrs = append(sinkErrs, fmt.Errorf("sink %q: %w", name, err))
			continue
		}
		if inner != nil {
			h.sinks = append(h.sinks, sink{name: name, filter: f, handler: inner})
		}
	}
	return slog.New(h), config, sinkErrs, nil
}

// Stderr is a ready-made sink. Options: format json (default) or text, stream stderr (default)
// or stdout.
func Stderr(o map[string]string) (slog.Handler, error) {
	var w io.Writer = os.Stderr
	switch o["stream"] {
	case "", "stderr":
	case "stdout":
		w = os.Stdout
	default:
		return nil, fmt.Errorf("unknown stream %q", o["stream"])
	}
	return handlerFor(w, o["format"])
}

// StderrSink is Stderr with its options, for a list of sink definitions.
var StderrSink = SinkDef{Name: "stderr", Options: []clogd.Option{{Name: "format"}, {Name: "stream"}}, New: Stderr}

func handlerFor(w io.Writer, format string) (slog.Handler, error) {
	ho := &slog.HandlerOptions{Level: slog.Level(-8)} // pass everything; CLOGD filters
	switch format {
	case "", "json":
		return slog.NewJSONHandler(w, ho), nil
	case "text":
		return slog.NewTextHandler(w, ho), nil
	}
	return nil, fmt.Errorf("unknown format %q", format)
}
