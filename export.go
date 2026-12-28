package clogd

import (
	"fmt"
	"strings"
)

// Redacted is what a secret value is replaced with.
const Redacted = "[redacted]"

// EnvExport is the configuration written back out as variables, from Config.ExportEnv(). Every
// form holds the variables' values as given, secrets included: do not log them. Redacted() gives
// the same forms with the values of secret options masked, for showing a configuration to people.
type EnvExport struct {
	prefix          string
	sinks           []string
	directives      map[string][]Directive
	groupDirectives []namedDirectives
	effective       map[string]string // variables that took effect, with prefix
	defaulted       map[string]bool   // names, with prefix, that have an implementation default
	namedSinks      []string          // sinks named by LOG sections, when they set the list
	secrets         map[string]bool   // names, with prefix, of secret options
}

// Redacted returns the same export with the values of secret options masked. It does not load
// back to the same configuration: use it for display only.
func (e *EnvExport) Redacted() *EnvExport {
	r := *e
	r.effective = e.Effective()
	for name := range e.secrets {
		if _, ok := r.effective[name]; ok {
			r.effective[name] = Redacted
		}
	}
	return &r
}

// String shows the redacted export.
func (e *EnvExport) String() string {
	return fmt.Sprintf("clogd.EnvExport%v", e.Redacted().effective)
}

// Effective returns the variables that took effect, with prefix: loaded again with the same
// settings, they build the same configuration.
func (e *EnvExport) Effective() map[string]string {
	out := make(map[string]string, len(e.effective))
	for k, v := range e.effective {
		out[k] = v
	}
	return out
}

// Expanded returns one variable per thing: LOG_<SINK> per active sink and LOG_GROUP_<NAME> per
// referenced group, each the last lead followed by every item in order; no LOG and no LOG_LEVEL.
// Options, patterns and context stay as they are.
func (e *EnvExport) Expanded() map[string]string {
	env := e.Effective()
	delete(env, e.compactName())
	delete(env, e.prefix+"LEVEL")
	if e.namedSinks != nil {
		env[e.prefix+"SINKS"] = strings.Join(e.namedSinks, ",") // LOG sections named them
	}
	for _, sink := range e.sinks {
		if directive := merge(e.directives[sink]); directive != "" {
			env[e.prefix+envName(sink)] = directive
		}
	}
	for _, g := range e.groupDirectives {
		env[e.prefix+"GROUP_"+envName(g.name)] = merge(g.directives)
	}
	return env
}

// Compact returns Expanded() with sink and group directives folded into LOG sections, except
// where a default exists for that variable: the default would replace the section again on
// loading.
func (e *EnvExport) Compact() map[string]string {
	env := e.Expanded()
	var sections, folded []string
	for _, sink := range e.sinks {
		name := e.prefix + envName(sink)
		if value, ok := env[name]; ok && !e.defaulted[name] {
			delete(env, name)
			sections = append(sections, sink+": "+value)
			folded = append(folded, sink)
		}
	}
	for _, g := range e.groupDirectives {
		name := e.prefix + "GROUP_" + envName(g.name)
		if value, ok := env[name]; ok && !e.defaulted[name] {
			delete(env, name)
			sections = append(sections, "@"+g.name+": "+value)
		}
	}

	// LOG_SINKS can go when the sections name exactly the active sinks and nothing else sets the
	// list.
	listName := e.prefix + "SINKS"
	byContext := false
	for n := range env {
		byContext = byContext || strings.HasPrefix(n, listName+"_")
	}
	if value, ok := env[listName]; ok {
		var listed []string
		for _, s := range list(value, ',') {
			listed = append(listed, nameKey(s))
		}
		if !e.defaulted[listName] && !byContext && equalStrings(folded, e.sinks) && equalStrings(listed, e.sinks) {
			delete(env, listName)
		}
	}
	if len(sections) > 0 {
		env[e.compactName()] = strings.Join(sections, "; ")
	}
	return env
}

func (e *EnvExport) compactName() string { return strings.TrimRight(e.prefix, "_") }

// merge joins directives into one: the last lead, then every item in order. A /regex suffix
// becomes a ~"regex" item, because the suffix may only end a directive.
func merge(directives []Directive) string {
	lead := ""
	var items []string
	for _, d := range directives {
		text, suffix, hasSuffix := splitSuffix(stripComments(d.Directive))
		for position, item := range split(text, ',') {
			if item == "" {
				continue
			}
			if position == 0 && last(item, '=') < 0 && !strings.ContainsAny(item, `|@[{!~"`) {
				lead = item // only the last lead counts
			} else {
				items = append(items, item)
			}
		}
		switch {
		case !hasSuffix || suffix == "":
		case strings.Contains(suffix, "#"):
			items = append(items, "~"+suffix) // invalid as a suffix, so kept unquoted: it stays invalid
		default:
			// escaped, so the quoted pattern reads back the same
			items = append(items, `~"`+strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(suffix)+`"`)
		}
	}
	if lead != "" {
		items = append([]string{lead}, items...)
	}
	return strings.Join(items, ", ")
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// GoString is String, for %#v: a dump never shows a secret.
func (e *EnvExport) GoString() string { return e.String() }
