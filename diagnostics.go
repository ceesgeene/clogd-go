package clogd

import (
	"fmt"
	"strings"
)

// DiagnosticCode is one of the spec's normative codes: E_ for errors, W_ for warnings.
type DiagnosticCode string

const (
	CodeUnbalanced         DiagnosticCode = "E_UNBALANCED"
	CodeMissingSeparator   DiagnosticCode = "E_MISSING_SEPARATOR"
	CodeUnknownLevel       DiagnosticCode = "E_UNKNOWN_LEVEL"
	CodeInvalidLevelRange  DiagnosticCode = "E_INVALID_LEVEL_RANGE"
	CodeInvalidItem        DiagnosticCode = "E_INVALID_ITEM"
	CodeEmptyName          DiagnosticCode = "E_EMPTY_NAME"
	CodeUnknownGroup       DiagnosticCode = "E_UNKNOWN_GROUP"
	CodeRecursiveGroup     DiagnosticCode = "E_RECURSIVE_GROUP"
	CodeVetoInGroup        DiagnosticCode = "E_VETO_IN_GROUP"
	CodeInvalidFieldBlock  DiagnosticCode = "E_INVALID_FIELD_BLOCK"
	CodeInvalidFieldFilter DiagnosticCode = "E_INVALID_FIELD_FILTER"
	CodeInvalidRegex       DiagnosticCode = "E_INVALID_REGEX"
	CodeSectionNoKey       DiagnosticCode = "E_SECTION_NO_KEY"
	CodeSectionEmptyKey    DiagnosticCode = "E_SECTION_EMPTY_KEY"
	CodeSectionMixedKeys   DiagnosticCode = "E_SECTION_MIXED_KEYS"
	CodeReservedSink       DiagnosticCode = "E_RESERVED_SINK"
	CodeInvalidName        DiagnosticCode = "E_INVALID_NAME"
	CodeUnsupported        DiagnosticCode = "E_UNSUPPORTED"
	CodeUnknownSink        DiagnosticCode = "W_UNKNOWN_SINK"
	CodeUnknownVariable    DiagnosticCode = "W_UNKNOWN_VARIABLE"
	CodeNonportableRegex   DiagnosticCode = "W_NONPORTABLE_REGEX"
)

// IsError tells whether the code is an error (E_) rather than a warning (W_).
func (c DiagnosticCode) IsError() bool { return strings.HasPrefix(string(c), "E_") }

// Diagnostic is one finding about a configuration.
type Diagnostic struct {
	Code     DiagnosticCode
	Variable string // the variable it was found in, such as LOG_STDERR
	Text     string // the offending text
	Message  string // what is wrong, in words; implementation-defined
}

// IsError tells whether this is an error (E_) rather than a warning (W_).
func (d Diagnostic) IsError() bool { return d.Code.IsError() }

func (d Diagnostic) String() string {
	return fmt.Sprintf("%s in %s: %s (%s)", d.Code, d.Variable, d.Message, d.Text)
}

// ConfigError is a refused configuration: Load returns it with OnError Throw when there is an
// E_ diagnostic. It holds every diagnostic, warnings included.
type ConfigError struct {
	Diagnostics []Diagnostic
}

func (e *ConfigError) Error() string {
	errors := 0
	for _, d := range e.Diagnostics {
		if d.IsError() {
			errors++
		}
	}
	plural := "s"
	if errors == 1 {
		plural = ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "the logging configuration has %d error%s:", errors, plural)
	for _, d := range e.Diagnostics {
		b.WriteString("\n- " + d.String())
	}
	return b.String()
}

// diagnostics collects the findings of one load, deduplicated: a shared directive is parsed once
// per sink.
type diagnostics struct {
	items []Diagnostic
	seen  map[[3]string]bool
	lint  []Diagnostic // lint-only findings: Config.Lint(), never Config.Diagnostics()
}

func (d *diagnostics) add(code DiagnosticCode, variable, text, message string) {
	key := [3]string{string(code), variable, text}
	if d.seen[key] {
		return
	}
	if d.seen == nil {
		d.seen = map[[3]string]bool{}
	}
	d.seen[key] = true
	d.items = append(d.items, Diagnostic{Code: code, Variable: variable, Text: text, Message: message})
}

// addLint adds a finding for Config.Lint() only, such as W_NONPORTABLE_REGEX.
func (d *diagnostics) addLint(code DiagnosticCode, variable, text, message string) {
	for _, x := range d.lint {
		if x.Code == code && x.Variable == variable && x.Text == text {
			return
		}
	}
	d.lint = append(d.lint, Diagnostic{Code: code, Variable: variable, Text: text, Message: message})
}
