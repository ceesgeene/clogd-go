package clogd

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

// reservedSinks cannot be sink names: LOG_LEVEL would otherwise be both the base level and the
// directive of a sink "level".
var reservedSinks = map[string]bool{
	"sinks": true, "context": true, "level": true, "group": true, "include": true, "exclude": true, "clogd": true,
}

// Option is an option a sink declares, read from LOG_<SINK>_<OPTION>. A secret option, such as a
// DSN or a token, never shows its value in a redacted export or in a Config's string form.
type Option struct {
	Name   string
	Secret bool
}

// Sink is a sink the implementation provides, with the options it declares. A name with "*" or
// "?" is a family, such as "file_*": every active sink it matches gets its options, so the
// environment can add sinks of one kind.
type Sink struct {
	Name    string
	Options []Option
}

// Options are the settings of Load. The zero value is the safe default: the LOG_ prefix, any
// sink, flat channels, every profile, the portable regex dialect, and errors refuse the
// configuration.
type Options struct {
	// Prefix of every variable; default "LOG_". The compact variable is the prefix without its "_".
	Prefix string
	// Defaults are the implementation defaults: names without prefix (LEVEL, SINKS, …), "" for the
	// compact variable. The environment wins.
	Defaults map[string]string
	// Sinks the implementation provides. Nil: any sink, no options. A sink's own entry wins, then
	// the first family that matches it, in this order.
	Sinks []Sink
	// Context as the integration knows it; "" is none. LOG_CONTEXT wins.
	Context string
	// Separator of the channel hierarchy, such as "." or "::"; "" keeps channels flat. It may not
	// contain whitespace, '"', '*' or '?'.
	Separator string
	// Levels with the names the implementation declares; nil has the canonical names only.
	Levels *Levels
	// Profiles narrows the extended profiles to these (Core is always on); nil has every profile
	// this build has. Fewer only to test E_UNSUPPORTED.
	Profiles []Profile
	// Regex is the dialect of field regexes and patterns: Portable (the zero value) or Native.
	Regex Dialect
	// OnError says what errors do: Throw (the zero value), Block or Drop.
	OnError OnError
}

// Config is a loaded configuration: the active sinks and a compiled filter per sink.
type Config struct {
	context         string
	sinks           []string
	directives      map[string][]Directive
	filters         map[string]*Filter
	options         map[string]map[string]string
	unread          []string
	diagnostics     []Diagnostic
	linted          []Diagnostic
	groupDirectives []namedDirectives
	export          *EnvExport
	secretOptions   map[string]map[string]bool
	declarations    map[string]int
}

// FromEnv loads the configuration from the process environment with every setting at its
// default: the same as Load(nil, Options{}).
func FromEnv() (*Config, error) {
	return Load(nil, Options{})
}

// Context returns the context; "" when none is set.
func (c *Config) Context() string { return c.context }

// Sinks returns the active sinks, in order, including ones whose filter IsOff().
func (c *Config) Sinks() []string { return append([]string(nil), c.sinks...) }

// Filter returns the compiled filter of an active sink.
func (c *Config) Filter(sink string) (*Filter, bool) {
	f, ok := c.filters[nameKey(sink)]
	return f, ok
}

// Options returns a sink's declared options that are set, by lowercase name.
func (c *Config) Options(sink string) map[string]string {
	out := map[string]string{}
	for k, v := range c.options[nameKey(sink)] {
		out[k] = v
	}
	return out
}

// Effective returns a sink's directives, in order, each with the variable it came from. Each can
// be parsed on its own; a group reference stays a reference.
func (c *Config) Effective(sink string) []Directive {
	return append([]Directive(nil), c.directives[nameKey(sink)]...)
}

// Groups returns the groups that active sinks reference, directly or through other groups.
func (c *Config) Groups() []string {
	out := make([]string, 0, len(c.groupDirectives))
	for _, g := range c.groupDirectives {
		out = append(out, g.name)
	}
	return out
}

// Group returns a group's directives, in order.
func (c *Config) Group(name string) []Directive {
	key := nameKey(name)
	for _, g := range c.groupDirectives {
		if g.name == key {
			return append([]Directive(nil), g.directives...)
		}
	}
	return nil
}

// Diagnostics returns every diagnostic of the load, warnings included.
func (c *Config) Diagnostics() []Diagnostic { return append([]Diagnostic(nil), c.diagnostics...) }

// ExportEnv returns the configuration written back out as variables. It holds secrets as given:
// do not log it.
func (c *Config) ExportEnv() *EnvExport { return c.export }

// Lint is an opt-in check, never part of Diagnostics(): what the profiles found while parsing
// (such as W_NONPORTABLE_REGEX), then variables under the prefix that nothing read, as
// W_UNKNOWN_VARIABLE. Globs in ignore skip names that belong to other tools.
func (c *Config) Lint(ignore ...string) []Diagnostic {
	out := append([]Diagnostic(nil), c.linted...)
	for _, name := range c.unread {
		skip := false
		for _, g := range ignore {
			skip = skip || globMatches(strings.ToUpper(g), name)
		}
		if !skip {
			out = append(out, Diagnostic{Code: CodeUnknownVariable, Variable: name, Message: "Nothing reads this variable."})
		}
	}
	return out
}

// String shows the configuration with the values of secret options masked.
func (c *Config) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "clogd.Config{context: %q, sinks: %q", c.context, c.sinks)
	for _, sink := range c.sinks {
		names := make([]string, 0, len(c.options[sink]))
		for name := range c.options[sink] {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			value := c.options[sink][name]
			if c.secretOptions[sink][name] {
				value = Redacted
			}
			fmt.Fprintf(&b, ", %s.%s: %q", sink, name, value)
		}
	}
	b.WriteString("}")
	return b.String()
}

// String shows the settings with the defaults of secret options masked.
func (o Options) String() string {
	var secret []string
	for _, s := range o.Sinks {
		for _, option := range s.Options {
			if option.Secret {
				secret = append(secret, envName(s.Name)+"_"+strings.ToUpper(option.Name))
			}
		}
	}
	defaults := map[string]string{}
	for name, value := range o.Defaults {
		upper := strings.ToUpper(name)
		for _, s := range secret {
			if s == upper || globMatches(s, upper) {
				value = Redacted
			}
		}
		defaults[upper] = value
	}
	return fmt.Sprintf("clogd.Options{Prefix: %q, Defaults: %v, Sinks: %v, Context: %q, Separator: %q, Profiles: %v, Regex: %v, OnError: %v}",
		o.Prefix, defaults, o.Sinks, o.Context, o.Separator, o.Profiles, o.Regex, o.OnError)
}

// GoString is String, for %#v.
func (o Options) GoString() string { return o.String() }

type section struct {
	keys      []string
	group     bool
	directive string
}

// Load reads the configuration by looking up names; only pattern variables are found by prefix.
//
// env holds "NAME=value" entries; nil reads os.Environ(). A later entry wins, so values above
// the environment, such as from a command-line flag, go after it:
// append(os.Environ(), "LOG_STDERR=debug").
//
// With OnError Throw the error is a *ConfigError when there is an E_ diagnostic. Invalid Options
// give an ordinary error.
func Load(env []string, opts Options) (*Config, error) {
	if strings.ContainsAny(opts.Separator, " \t\n\r\v\f\"*?") {
		return nil, errors.New(`clogd: a channel separator may not contain whitespace, '"', '*' or '?'`)
	}
	for _, p := range opts.Profiles {
		if p == ProfileSpans && !containsProfile(opts.Profiles, ProfileFields) {
			return nil, errors.New("clogd: the Spans profile needs the Fields profile")
		}
	}
	if env == nil {
		env = os.Environ()
	}
	l := &loader{opts: opts, profiles: selectProfiles(opts.Profiles, opts.Regex), d: &diagnostics{}}
	l.prefix = strings.ToUpper(opts.Prefix)
	if opts.Prefix == "" {
		l.prefix = "LOG_"
	}
	l.compact = strings.TrimRight(l.prefix, "_")
	if opts.Levels == nil {
		l.opts.Levels = &Levels{}
	}
	return l.load(env)
}

func containsProfile(profiles []Profile, p Profile) bool {
	for _, x := range profiles {
		if x == p {
			return true
		}
	}
	return false
}

type loader struct {
	opts      Options
	profiles  profileSet
	d         *diagnostics
	prefix    string
	compact   string
	vars      map[string]string // name without prefix, uppercase => winning value
	fromEnv   map[string]bool
	defaulted map[string]bool // names with prefix that have an implementation default
	read      map[string]bool
}

func (l *loader) display(name string) string {
	if name == "" {
		return l.compact
	}
	return l.prefix + name
}

// get looks a name up and records the read, so unread names can be listed for the lint.
func (l *loader) get(name string) (string, bool) {
	l.read[name] = true
	v, ok := l.vars[name]
	return v, ok
}

// withPrefix returns the variables whose name starts with start, sorted by name.
func (l *loader) withPrefix(start string) []namedValue {
	var out []namedValue
	for n, v := range l.vars {
		if strings.HasPrefix(n, start) {
			l.read[n] = true
			out = append(out, namedValue{n, v})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

type namedValue struct{ name, value string }

func (l *loader) load(env []string) (*Config, error) {
	d := l.d

	// 1. Sources, per name: environment > defaults. Names without prefix, uppercase. An empty
	// value is unset, except for a pattern variable.
	l.vars, l.fromEnv, l.defaulted, l.read = map[string]string{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	set := func(name, value string, layer int) {
		name = strings.ToUpper(name)
		if value == "" && !isPatternVariable(name) {
			return
		}
		l.vars[name] = value
		if layer == 0 {
			l.defaulted[l.display(name)] = true
		}
	}
	defaults := make([]string, 0, len(l.opts.Defaults))
	for n := range l.opts.Defaults {
		defaults = append(defaults, n)
	}
	sort.Strings(defaults)
	for _, n := range defaults {
		set(n, l.opts.Defaults[n], 0)
	}
	fromEnv := map[string]string{}
	for _, kv := range env {
		key, value, _ := strings.Cut(kv, "=")
		key = strings.ToUpper(key)
		if key == l.compact {
			fromEnv[""] = value
		} else if rest, ok := strings.CutPrefix(key, l.prefix); ok {
			fromEnv[rest] = value
		}
	}
	for n, v := range fromEnv {
		l.fromEnv[n] = true
		set(n, v, 1)
	}

	// 2. Context: LOG_CONTEXT > set by the integration > none. Never inferred here.
	context, ok := l.get("CONTEXT")
	if !ok {
		context = l.opts.Context
	}
	if trim(context) == "" {
		context = ""
	} else {
		context = nameKey(context)
		if !validName(context) {
			d.add(CodeInvalidName, l.display("CONTEXT"), context, `A context is ASCII: a letter, then letters, digits, "_" or "-".`)
			context = ""
		}
	}

	// 3. The compact variable: sections separated by ";".
	compactValue, _ := l.get("")
	sections := l.sections(stripComments(compactValue))
	var named []string
	sectionGroups := map[string][]Directive{}
	for _, s := range sections {
		for _, key := range s.keys {
			switch {
			case s.group:
				sectionGroups[key[1:]] = append(sectionGroups[key[1:]], Directive{Variable: l.compact, Directive: s.directive})
			case key != "*" && !containsString(named, key):
				named = append(named, key)
			}
		}
	}

	// 4. Active sinks: LOG_SINKS_<CONTEXT> (with a context) > LOG_SINKS > named in LOG > stderr.
	listValue, hasList := "", false
	if context != "" {
		listValue, hasList = l.get("SINKS_" + envName(context))
	}
	if !hasList {
		listValue, hasList = l.get("SINKS")
	}
	var namedSinks []string
	candidates := []string{"stderr"}
	switch {
	case hasList:
		candidates = nil
		for _, s := range list(listValue, ',') {
			candidates = append(candidates, nameKey(s))
		}
	case len(named) > 0:
		candidates, namedSinks = named, named
	}
	var sinks []string
	for _, sink := range candidates {
		switch {
		case containsString(sinks, sink):
		case !validName(sink):
			d.add(CodeInvalidName, l.display("SINKS"), sink, `A sink name is ASCII: a letter, then letters, digits, "_" or "-".`)
		case reservedSinks[sink] || strings.HasPrefix(sink, "include_") || strings.HasPrefix(sink, "exclude_"):
			d.add(CodeReservedSink, l.display("SINKS"), sink, "A reserved word cannot be a sink name.")
		case l.opts.Sinks != nil && l.declared(sink) == nil:
			d.add(CodeUnknownSink, l.display("SINKS"), sink, "The implementation does not provide this sink.")
		default:
			sinks = append(sinks, sink)
		}
	}

	// 5. Per active sink, by name: directive, declared options, pattern variables.
	sinkVariables := map[string]Directive{}
	options := map[string]map[string]string{}
	secretOptions := map[string]map[string]bool{}
	secrets := map[string]bool{}
	patterns := map[string]*patternVariables{}
	declarations := map[string]int{}
	for _, sink := range sinks {
		if i := l.declaration(sink); i >= 0 {
			declarations[sink] = i
		}
		env := envName(sink)
		if value, ok := l.get(env); ok {
			sinkVariables[sink] = Directive{Variable: l.display(env), Directive: value}
		}
		for _, option := range l.declared(sink).Options {
			variable := env + "_" + strings.ToUpper(option.Name)
			name := strings.ToLower(option.Name)
			if value, ok := l.get(variable); ok {
				if options[sink] == nil {
					options[sink] = map[string]string{}
				}
				options[sink][name] = value
			}
			if option.Secret {
				if secretOptions[sink] == nil {
					secretOptions[sink] = map[string]bool{}
				}
				secretOptions[sink][name] = true
				secrets[l.display(variable)] = true
			}
		}
		patterns[sink] = l.patternVariables(env + "_")
	}
	globalPatterns := l.patternVariables("")

	// 6. LOG_LEVEL: one level name, the base directive of every sink.
	var base []Directive
	if level, ok := l.get("LEVEL"); ok {
		if _, known := l.opts.Levels.Severity(level); known && !strings.ContainsAny(level, `,|@[{!=~/"`) {
			base = []Directive{{Variable: l.display("LEVEL"), Directive: trim(level)}}
		} else {
			d.add(CodeUnknownLevel, l.display("LEVEL"), level, "LOG_LEVEL takes one level name.")
		}
	}

	// 7. Groups, looked up when referenced: LOG_GROUP_<NAME> replaces "@name:" sections.
	groups := func(name string) ([]Directive, bool) {
		variable := "GROUP_" + envName(name)
		if value, ok := l.get(variable); ok {
			return []Directive{{Variable: l.display(variable), Directive: value}}, true
		}
		directives, ok := sectionGroups[name]
		return directives, ok
	}

	// 8. Directives and a compiled filter per active sink.
	p := &parser{groups: groups, levels: l.opts.Levels, d: d, profiles: l.profiles, onError: l.opts.OnError, parsedGroups: map[string]*group{}}
	hasPatterns := l.profiles.has(ProfilePatterns)
	// Include and exclude variables keep records out: unless errors are dropped, losing one stops
	// the sink.
	stops := l.opts.OnError != Drop
	unsupported := func(scope *patternVariables, what string) bool {
		variables := scope.variables()
		for _, v := range variables {
			tail := "."
			if stops {
				tail = "; " + what + " not built."
			}
			d.add(CodeUnsupported, v, "", "Needs the Patterns profile, which this configuration does not implement"+tail)
		}
		return stops && len(variables) > 0
	}
	// Without Patterns, a global include or exclude variable stops every sink.
	if !hasPatterns && unsupported(globalPatterns, "no sink is") {
		sinks = nil
	}
	before := len(d.items)
	var globalVetoes [][]condition
	if hasPatterns {
		globalVetoes = globalPatterns.vetoes(l.profiles, d)
	}
	if stops && len(d.items) > before {
		sinks = nil // a global include or exclude variable is invalid
	}

	directives := map[string][]Directive{}
	filters := map[string]*Filter{}
	var built []string
	for _, sink := range sinks {
		list := append([]Directive(nil), base...)
		if directive, ok := sinkVariables[sink]; ok {
			list = append(list, directive)
		} else {
			for _, s := range sections {
				if !s.group && (containsString(s.keys, sink) || containsString(s.keys, "*")) {
					list = append(list, Directive{Variable: l.compact, Directive: s.directive})
				}
			}
		}
		scope := patterns[sink]
		if !hasPatterns && unsupported(scope, "the sink is") {
			continue
		}
		// Sink includes stay separate: the filter ORs them with the sink's "~P" items.
		vetoes := append([][]condition(nil), globalVetoes...)
		var includes []condition
		if hasPatterns {
			before := len(d.items)
			vetoes = append(vetoes, scope.excludeVetoes(l.profiles, d)...)
			includes = scope.includeConditions(l.profiles, d)
			if stops && len(d.items) > before {
				continue // an include or exclude variable of this sink is invalid
			}
		}
		filter, ok := compileFilter(list, p, vetoes, includes, l.opts.Separator)
		if !ok {
			continue // blocked: it would lose a veto, pattern item or include
		}
		directives[sink] = list
		filters[sink] = filter
		built = append(built, sink)
	}

	// Only names that came from the environment count for the lint.
	var unread []string
	for n := range l.fromEnv {
		if !l.read[n] {
			unread = append(unread, l.display(n))
		}
	}
	sort.Strings(unread)

	// The variables that took effect: read and set, with their winning value. Empty pattern
	// variables stay (they disable a pattern); unset names are left out.
	effective := map[string]string{}
	for n, v := range l.vars {
		if l.read[n] {
			effective[l.display(n)] = v
		}
	}

	if l.opts.OnError == Throw {
		for _, x := range d.items {
			if x.IsError() {
				return nil, &ConfigError{Diagnostics: d.items}
			}
		}
	}
	return &Config{
		context:         context,
		sinks:           built,
		directives:      directives,
		filters:         filters,
		options:         options,
		unread:          unread,
		diagnostics:     d.items,
		linted:          d.lint,
		groupDirectives: p.groupDirectives,
		secretOptions:   secretOptions,
		declarations:    declarations,
		export: &EnvExport{
			prefix: l.prefix, sinks: built, directives: directives, groupDirectives: p.groupDirectives,
			effective: effective, defaulted: l.defaulted, namedSinks: namedSinks, secrets: secrets,
		},
	}, nil
}

func (l *loader) sections(text string) []section {
	var sections []section
next:
	for _, s := range split(text, ';') {
		if s == "" {
			continue
		}
		colon := first(s, ':')
		if colon < 0 {
			l.d.add(CodeSectionNoKey, l.compact, s, `A section starts with "keys:".`)
			continue
		}
		var keys []string
		groups := 0
		for _, k := range split(s[:colon], '|') {
			switch {
			case k == "*" || k == "":
			case strings.HasPrefix(k, "@"):
				k = "@" + nameKey(k[1:])
				groups++
			default:
				k = nameKey(k)
			}
			keys = append(keys, k)
		}
		if containsString(keys, "") {
			l.d.add(CodeSectionEmptyKey, l.compact, s, "Empty key.")
			continue
		}
		for _, k := range keys {
			if k != "*" && !validName(strings.TrimPrefix(k, "@")) {
				l.d.add(CodeInvalidName, l.compact, k, `Sink and group names are ASCII: a letter, then letters, digits, "_" or "-".`)
				continue next
			}
		}
		if groups != 0 && groups != len(keys) {
			l.d.add(CodeSectionMixedKeys, l.compact, s, "A section names sinks or groups, not both.")
			continue
		}
		sections = append(sections, section{keys: keys, group: groups != 0, directive: s[colon+1:]})
	}
	return sections
}

// declaration returns the index in Options.Sinks of the sink's own entry, else of the first
// family (a name with "*" or "?") that matches it; -1 when there is none.
func (l *loader) declaration(sink string) int {
	for i, s := range l.opts.Sinks {
		if nameKey(s.Name) == sink {
			return i
		}
	}
	for i, s := range l.opts.Sinks {
		if name := nameKey(s.Name); isGlob(name) && globMatches(name, sink) {
			return i
		}
	}
	return -1
}

// declared returns the sink's entry in Options.Sinks; nil when the implementation does not
// provide the sink. With no Sinks every sink is provided, with no options.
func (l *loader) declared(sink string) *Sink {
	if i := l.declaration(sink); i >= 0 {
		return &l.opts.Sinks[i]
	}
	if l.opts.Sinks == nil {
		return &Sink{Name: sink}
	}
	return nil
}

func isPatternVariable(name string) bool {
	for _, part := range strings.Split(name, "_") {
		if part == "INCLUDE" || part == "EXCLUDE" {
			return true
		}
	}
	return false
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Declaration returns the index in Options.Sinks of the entry an active sink came from: its own,
// else the first family that matches it. False for a sink that is not active, or when Options.Sinks
// was nil.
func (c *Config) Declaration(sink string) (int, bool) {
	i, ok := c.declarations[nameKey(sink)]
	return i, ok
}

// GoString is String, for %#v: a dump never shows a secret.
func (c *Config) GoString() string { return c.String() }
