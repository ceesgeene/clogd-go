package clogdslog

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"strings"

	clogd "github.com/clogd/clogd-go"
)

// Severity maps a slog level to a CLOGD severity: level + 9, clamped to 1–24.
func Severity(l slog.Level) int { return min(max(int(l)+9, 1), 24) }

type sink struct {
	name    string
	filter  *clogd.Filter
	handler slog.Handler
}

// Handler is a slog.Handler over the active sinks of a configuration. It is safe for concurrent
// use.
type Handler struct {
	sinks      []sink
	channelKey string
	channel    string
	groups     []string       // open groups, outermost first
	attrs      map[string]any // the logger's attributes by dotted path
}

// Enabled reports whether any sink may pass a record of this level on the logger's channel.
func (h *Handler) Enabled(ctx context.Context, l slog.Level) bool {
	severity := Severity(l)
	for _, s := range h.sinks {
		if s.filter.MayAllow(severity, h.channel) && s.handler.Enabled(ctx, l) {
			return true
		}
	}
	return false
}

// Handle passes the record to every sink whose filter allows it; their errors are joined.
func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	rec := &record{h: h, r: r, severity: Severity(r.Level)}
	var errs []error
	for _, s := range h.sinks {
		if !s.filter.MayAllow(rec.severity, h.channel) || !s.handler.Enabled(ctx, r.Level) {
			continue
		}
		// Without rules or vetoes that read the record, MayAllow was the whole decision.
		if s.filter.NeedsRecord() && !s.filter.Allows(rec) {
			continue
		}
		if err := s.handler.Handle(ctx, r.Clone()); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// WithAttrs adds attributes to the logger; a top-level channel attribute sets its channel.
func (h *Handler) WithAttrs(as []slog.Attr) slog.Handler {
	if len(as) == 0 {
		return h
	}
	c := h.clone()
	prefix := strings.Join(h.groups, ".")
	for _, a := range as {
		if len(h.groups) == 0 && a.Key == h.channelKey {
			c.channel = a.Value.Resolve().String()
		}
		flatten(c.attrs, prefix, a)
	}
	for i := range c.sinks {
		c.sinks[i].handler = c.sinks[i].handler.WithAttrs(as)
	}
	return c
}

// WithGroup opens a group: later attributes are fields under its name.
func (h *Handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	c := h.clone()
	c.groups = append(c.groups, name)
	for i := range c.sinks {
		c.sinks[i].handler = c.sinks[i].handler.WithGroup(name)
	}
	return c
}

func (h *Handler) clone() *Handler {
	c := *h
	c.sinks = append([]sink(nil), h.sinks...)
	c.groups = append([]string(nil), h.groups...)
	c.attrs = maps.Clone(h.attrs)
	if c.attrs == nil {
		c.attrs = map[string]any{}
	}
	return &c
}

// flatten stores an attribute under its dotted path; groups recurse and an empty key inlines a
// group.
func flatten(into map[string]any, prefix string, a slog.Attr) {
	v := a.Value.Resolve()
	key := a.Key
	if prefix != "" {
		key = strings.TrimSuffix(prefix+"."+a.Key, ".")
	}
	if v.Kind() == slog.KindGroup {
		for _, g := range v.Group() {
			flatten(into, key, g)
		}
		return
	}
	if a.Key != "" {
		into[key] = v.Any()
	}
}
