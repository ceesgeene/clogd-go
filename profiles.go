package clogd

// Profile is one of the spec's conformance profiles.
type Profile string

const (
	ProfileCore     Profile = "core"     // levels, channels, globs, groups, sections, sinks, context
	ProfileFields   Profile = "fields"   // field blocks {…}, comparisons, vetoes with blocks
	ProfilePatterns Profile = "patterns" // pattern items, directive patterns, /regex, include and exclude
	ProfileSpans    Profile = "spans"    // span blocks […]
)

// Compiled tells whether this build of the package has the profile.
func (p Profile) Compiled() bool {
	switch p {
	case ProfileCore:
		return true
	case ProfileFields:
		return extensions.fieldFilters != nil
	case ProfilePatterns:
		return extensions.template != nil
	case ProfileSpans:
		return extensions.span != nil
	}
	return false
}

// OnError says what Load does with a configuration that has errors (E_ diagnostics).
type OnError int

const (
	// Throw refuses the configuration: Load returns a *ConfigError with every diagnostic. The
	// zero value, so Options{} gets it.
	Throw OnError = iota
	// Block drops what is invalid, but builds no sink that would lose a filter that keeps records
	// out: a veto, a pattern item, the /regex suffix, an include or exclude variable.
	Block
	// Drop drops what is invalid and builds every sink; diagnostics are the only trace.
	Drop
)

// profileSet is the profiles of one load: the compiled ones, narrowed to the requested ones.
type profileSet struct {
	fields, patterns, spans bool
	regex                   Dialect
}

func selectProfiles(requested []Profile, regex Dialect) profileSet {
	on := func(p Profile) bool {
		if !p.Compiled() {
			return false
		}
		if requested == nil {
			return true
		}
		for _, r := range requested {
			if r == p {
				return true
			}
		}
		return false
	}
	return profileSet{
		fields:   on(ProfileFields),
		patterns: on(ProfilePatterns),
		spans:    on(ProfileSpans),
		regex:    regex,
	}
}

func (ps profileSet) has(p Profile) bool {
	switch p {
	case ProfileFields:
		return ps.fields
	case ProfilePatterns:
		return ps.patterns
	case ProfileSpans:
		return ps.spans
	}
	return true
}

// extensions holds what the extended profiles add. Each profile's file sets its part; without
// it, the profile's syntax gives E_UNSUPPORTED.
var extensions struct {
	// fieldFilters parses the filters of one field block {…}; false after a reported error.
	fieldFilters func(text, block, variable string, ps profileSet, d *diagnostics) ([]condition, bool)
	// span parses the text of one span block […]; false after a reported error.
	span func(text, variable string, ps profileSet, d *diagnostics) (condition, bool)
	// template returns a condition on the record's template: it matches regex, or with negate it
	// does not. False after E_INVALID_REGEX.
	template func(regex string, negate bool, variable string, ps profileSet, d *diagnostics) (condition, bool)
	// patterns reads one or more "~P" or "!~P"; false after a reported error.
	patterns func(text, variable string, d *diagnostics) ([]pattern, bool)
}
