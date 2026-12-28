package clogd

// patternVariables holds the include and exclude variables of one scope: global ("") or one sink
// ("STDERR_").
type patternVariables struct {
	include, exclude []namedValue // variable as shown in diagnostics, pattern
}

// patternVariables reads INCLUDE and EXCLUDE after start, by name and by prefix.
func (l *loader) patternVariables(start string) *patternVariables {
	scope := &patternVariables{}
	for _, kind := range []string{"INCLUDE", "EXCLUDE"} {
		base := start + kind
		var found []namedValue
		if value, ok := l.get(base); ok {
			found = append(found, namedValue{l.display(base), value})
		}
		for _, v := range l.withPrefix(base + "_") {
			found = append(found, namedValue{l.display(v.name), v.value})
		}
		if kind == "INCLUDE" {
			scope.include = found
		} else {
			scope.exclude = found
		}
	}
	return scope
}

// variables returns the variables that set a pattern; an empty value disables a variable.
func (s *patternVariables) variables() []string {
	var out []string
	for _, v := range append(append([]namedValue(nil), s.include...), s.exclude...) {
		if v.value != "" {
			out = append(out, v.name)
		}
	}
	return out
}

// vetoes returns the excludes, plus one veto that drops records matching no include.
func (s *patternVariables) vetoes(ps profileSet, d *diagnostics) [][]condition {
	vetoes := s.excludeVetoes(ps, d)
	if includes := s.includeConditions(ps, d); len(includes) > 0 {
		vetoes = append(vetoes, includes)
	}
	return vetoes
}

// excludeVetoes returns one veto per exclude variable: the template matches its pattern.
func (s *patternVariables) excludeVetoes(ps profileSet, d *diagnostics) [][]condition {
	var vetoes [][]condition
	for _, v := range s.exclude {
		if v.value == "" {
			continue // empty = disabled
		}
		if c, ok := extensions.template(v.value, false, v.name, ps, d); ok {
			vetoes = append(vetoes, []condition{c})
		}
	}
	return vetoes
}

// includeConditions returns "the template does not match P" per include variable; the caller
// ANDs them into one veto.
func (s *patternVariables) includeConditions(ps profileSet, d *diagnostics) []condition {
	var out []condition
	for _, v := range s.include {
		if v.value == "" {
			continue
		}
		if c, ok := extensions.template(v.value, true, v.name, ps, d); ok {
			out = append(out, c)
		}
	}
	return out
}
