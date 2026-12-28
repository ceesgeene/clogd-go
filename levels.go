package clogd

import (
	"fmt"
	"sort"
)

// Level is a canonical level: the lowest severity of its band on the OpenTelemetry
// SeverityNumber scale (1-24). Severities themselves stay numbers, because records and declared
// levels use the whole scale, including the steps between bands.
type Level int

const (
	LevelTrace     Level = 1
	LevelDebug     Level = 5
	LevelInfo      Level = 9
	LevelNotice    Level = 10
	LevelWarning   Level = 13
	LevelError     Level = 17
	LevelCritical  Level = 18
	LevelAlert     Level = 19
	LevelEmergency Level = 21 // FATAL; 22-24 are in its band too
	LevelOff       Level = 25 // above every level: passes nothing
)

var canonical = []struct {
	level Level
	label string
}{
	{LevelTrace, "trace"}, {LevelDebug, "debug"}, {LevelInfo, "info"}, {LevelNotice, "notice"},
	{LevelWarning, "warning"}, {LevelError, "error"}, {LevelCritical, "critical"},
	{LevelAlert, "alert"}, {LevelEmergency, "emergency"}, {LevelOff, "off"},
}

var aliases = map[string]Level{
	"all": LevelTrace, "warn": LevelWarning, "err": LevelError, "crit": LevelCritical,
	"emerg": LevelEmergency, "fatal": LevelEmergency, "none": LevelOff,
}

// LevelFromName returns the level of a canonical name or alias, in any case, with "-" or "_".
// The aliases are all, warn, err, crit, emerg, fatal and none.
func LevelFromName(name string) (Level, bool) {
	key := nameKey(name)
	for _, c := range canonical {
		if c.label == key {
			return c.level, true
		}
	}
	l, ok := aliases[key]
	return l, ok
}

// Band returns the level a severity falls in: 14 is LevelWarning, 25 and above is LevelOff,
// below 1 is LevelTrace.
func Band(severity int) Level {
	band := LevelTrace
	for _, c := range canonical {
		if severity >= int(c.level) {
			band = c.level
		}
	}
	return band
}

// String returns the canonical name, such as "warning".
func (l Level) String() string {
	for _, c := range canonical {
		if c.level == l {
			return c.label
		}
	}
	return Band(int(l)).String()
}

// Levels holds the level names: the canonical ones plus names an implementation declares.
// The zero value has the canonical names only.
type Levels struct {
	custom map[string]int
}

// NewLevels returns the canonical levels plus declared names, each with a severity from 1 to 24.
func NewLevels(custom map[string]int) (*Levels, error) {
	l := &Levels{custom: map[string]int{}}
	names := make([]string, 0, len(custom))
	for n := range custom {
		names = append(names, n)
	}
	sort.Strings(names) // report the same error every time
	for _, n := range names {
		severity, key := custom[n], nameKey(n)
		switch {
		case !validName(key):
			return nil, fmt.Errorf("level %q is not an ASCII name", n)
		case isCanonical(key):
			return nil, fmt.Errorf("level %q is canonical and cannot be redefined", n)
		case severity < 1 || severity > 24:
			return nil, fmt.Errorf("level %q needs a severity from 1 to 24", n)
		}
		l.custom[key] = severity
	}
	return l, nil
}

func isCanonical(key string) bool {
	_, ok := LevelFromName(key)
	return ok
}

// Severity returns the severity of a canonical or declared name; false when unknown.
func (l *Levels) Severity(name string) (int, bool) {
	key := nameKey(name)
	if l != nil {
		if s, ok := l.custom[key]; ok {
			return s, true
		}
	}
	level, ok := LevelFromName(key)
	return int(level), ok
}

// Name returns the canonical name of the band a severity falls in.
func (l *Levels) Name(severity int) string {
	return Band(severity).String()
}

// ceiling is the exclusive upper bound of a range that ends at severity: the next canonical
// level above it, so "..warning" passes the whole warning band (13-16).
func ceiling(severity int) int {
	for _, c := range canonical {
		if int(c.level) > severity {
			return int(c.level)
		}
	}
	return int(LevelOff)
}
