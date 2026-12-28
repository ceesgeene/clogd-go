package clogdslog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/slogtest"

	clogd "github.com/clogd/clogd-go"
)

// buffers is a set of named JSON sinks that write to memory.
type buffers struct {
	mu   sync.Mutex
	outs map[string]*bytes.Buffer
}

type lockedWriter struct {
	b   *buffers
	out *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.b.mu.Lock()
	defer w.b.mu.Unlock()
	return w.out.Write(p)
}

func (b *buffers) sink(name string) SinkDef {
	return SinkDef{Name: name, New: func(map[string]string) (slog.Handler, error) {
		out := &bytes.Buffer{}
		b.outs[name] = out
		return slog.NewJSONHandler(lockedWriter{b, out}, &slog.HandlerOptions{Level: slog.Level(-8)}), nil
	}}
}

// lines returns the messages a sink wrote.
func (b *buffers) lines(name string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	if b.outs[name] == nil {
		return nil
	}
	for _, line := range strings.Split(strings.TrimSpace(b.outs[name].String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			panic(err)
		}
		out = append(out, fmt.Sprint(m["msg"]))
	}
	return out
}

func newLogger(t *testing.T, env ...string) (*slog.Logger, *buffers) {
	t.Helper()
	b := &buffers{outs: map[string]*bytes.Buffer{}}
	logger, _, sinkErrs, err := New([]SinkDef{b.sink("stderr"), b.sink("file")}, Options{Env: env})
	if err != nil || sinkErrs != nil {
		t.Fatalf("%v %v", err, sinkErrs)
	}
	return logger, b
}

func TestSeverity(t *testing.T) {
	for level, want := range map[slog.Level]int{
		slog.LevelDebug: 5, slog.LevelInfo: 9, slog.LevelWarn: 13, slog.LevelError: 17,
		slog.LevelError + 1: 18, slog.LevelError + 4: 21, -100: 1, 100: 24,
	} {
		if got := Severity(level); got != want {
			t.Errorf("%v: %d", level, got)
		}
	}
}

func TestTheChannelComesFromWith(t *testing.T) {
	logger, b := newLogger(t, "LOG_STDERR=warning, orders=debug")
	orders := logger.With("channel", "orders")
	if !orders.Enabled(context.Background(), slog.LevelDebug) || logger.Enabled(context.Background(), slog.LevelInfo) {
		t.Error("Enabled")
	}
	orders.Debug("orders debug")
	logger.Info("root info")
	logger.WithGroup("g").With("channel", "orders").Debug("grouped channel")
	logger.Debug("call channel", "channel", "orders")
	if got := b.lines("stderr"); strings.Join(got, "|") != "orders debug" {
		t.Errorf("stderr: %v", got)
	}
}

func TestARenamedChannelKey(t *testing.T) {
	b := &buffers{outs: map[string]*bytes.Buffer{}}
	logger, _, _, err := New([]SinkDef{b.sink("stderr")}, Options{Env: []string{"LOG_STDERR=off, orders=info"}, ChannelKey: "logger"})
	if err != nil {
		t.Fatal(err)
	}
	logger.With("logger", "orders").Info("by logger")
	logger.With("channel", "orders").Info("by channel")
	if got := b.lines("stderr"); strings.Join(got, "|") != "by logger" {
		t.Errorf("stderr: %v", got)
	}
}

func TestEachSinkGetsWhatItsFilterPasses(t *testing.T) {
	logger, b := newLogger(t, "LOG_SINKS=stderr,file", "LOG=stderr: info; file: error")
	logger.Info("info")
	logger.Error("error")
	if strings.Join(b.lines("stderr"), "|") != "info|error" || strings.Join(b.lines("file"), "|") != "error" {
		t.Errorf("stderr %v, file %v", b.lines("stderr"), b.lines("file"))
	}
}

func TestFieldFiltersReachLoggerAttributesAndGroups(t *testing.T) {
	logger, b := newLogger(t, "LOG_STDERR=warning, app{http.status>=500, tenant=acme}=debug")
	app := logger.With("channel", "app", "tenant", "acme")
	app.Debug("server error", slog.Group("http", "status", 503))
	app.Debug("client error", slog.Group("http", "status", 404))
	app.WithGroup("http").Debug("grouped", "status", 500)
	logger.With("channel", "app", "tenant", "other").Debug("other tenant", slog.Group("http", "status", 503))
	if got := strings.Join(b.lines("stderr"), "|"); got != "server error|grouped" {
		t.Errorf("stderr: %s", got)
	}
}

func TestPatternsMatchTheMessage(t *testing.T) {
	logger, b := newLogger(t, "LOG_STDERR=info, !~^Health")
	logger.Error("Health check failed")
	logger.Info("order paid")
	if got := strings.Join(b.lines("stderr"), "|"); got != "order paid" {
		t.Errorf("stderr: %s", got)
	}
}

func TestASinkThatIsOffIsNotBuilt(t *testing.T) {
	_, b := newLogger(t, "LOG_SINKS=stderr,file", "LOG_FILE=off")
	if _, ok := b.outs["file"]; ok {
		t.Error("file built")
	}
}

func TestARefusedConfigurationReturnsTheConfigError(t *testing.T) {
	logger, _, _, err := New([]SinkDef{StderrSink}, Options{Env: []string{"LOG_STDERR=nope"}})
	if _, ok := err.(*clogd.ConfigError); !ok || logger != nil {
		t.Errorf("got %v", err)
	}
}

func TestAFactoryErrorSkipsTheSink(t *testing.T) {
	logger, _, sinkErrs, err := New([]SinkDef{StderrSink}, Options{Env: []string{"LOG_STDERR_FORMAT=xml"}})
	if err != nil || len(sinkErrs) != 1 || logger.Enabled(context.Background(), slog.LevelError) {
		t.Errorf("%v %v", err, sinkErrs)
	}
}

func TestASinkFamilyUsesItsFactory(t *testing.T) {
	var built []string
	family := SinkDef{Name: "file_*", Options: []clogd.Option{{Name: "path"}}, New: func(o map[string]string) (slog.Handler, error) {
		built = append(built, o["path"])
		return slog.NewTextHandler(&bytes.Buffer{}, nil), nil
	}}
	_, _, _, err := New([]SinkDef{StderrSink, family}, Options{Env: []string{
		"LOG_SINKS=file_a,file_b", "LOG_FILE_A_PATH=/a", "LOG_FILE_B_PATH=/b",
	}})
	if err != nil || strings.Join(built, ",") != "/a,/b" {
		t.Errorf("%v %v", err, built)
	}
}

func TestConcurrentLogging(t *testing.T) {
	logger, b := newLogger(t, "LOG_STDERR=warning, app.*=debug")
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			l := logger.With("channel", fmt.Sprintf("app.%d", g))
			for i := 0; i < 100; i++ {
				l.Debug("m", "i", i)
			}
		}(g)
	}
	wg.Wait()
	if n := len(b.lines("stderr")); n != 800 {
		t.Errorf("lines: %d", n)
	}
}

func TestSlogtest(t *testing.T) {
	var out bytes.Buffer
	sink := SinkDef{Name: "stderr", New: func(map[string]string) (slog.Handler, error) {
		return slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: slog.Level(-8)}), nil
	}}
	logger, _, _, err := New([]SinkDef{sink}, Options{Env: []string{"LOG_STDERR=trace"}})
	if err != nil {
		t.Fatal(err)
	}
	err = slogtest.TestHandler(logger.Handler(), func() []map[string]any {
		var records []map[string]any
		for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
			if len(line) == 0 {
				continue
			}
			var m map[string]any
			if err := json.Unmarshal(line, &m); err != nil {
				t.Fatal(err)
			}
			records = append(records, m)
		}
		return records
	})
	if err != nil {
		t.Error(err)
	}
}
