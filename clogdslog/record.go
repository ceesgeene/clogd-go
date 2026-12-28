package clogdslog

import (
	"log/slog"
	"maps"
	"strings"

	clogd "github.com/clogd/clogd-go"
)

// record is the clogd.Record view of one slog record; its fields are flattened on first use.
type record struct {
	h        *Handler
	r        slog.Record
	severity int
	fields   map[string]any
}

func (x *record) Channel() string          { return x.h.channel }
func (x *record) Level() int               { return x.severity }
func (x *record) Message() string          { return x.r.Message }
func (x *record) Template() (string, bool) { return "", false } // slog keeps no format string

func (x *record) Field(path string) (any, bool) {
	if x.fields == nil {
		x.fields = maps.Clone(x.h.attrs)
		if x.fields == nil {
			x.fields = map[string]any{}
		}
		prefix := strings.Join(x.h.groups, ".")
		x.r.Attrs(func(a slog.Attr) bool {
			flatten(x.fields, prefix, a)
			return true
		})
	}
	return clogd.Dig(x.fields, path)
}
