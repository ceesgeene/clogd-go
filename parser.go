package clogd

import (
	"fmt"
	"strings"
)

// The parser turns directives into resolved rules, vetoes and includes.
//
// A target is names[span]{fields}: a span block (Spans profile), then a field block (Fields
// profile), both optional and ANDed. The parser reads the full grammar; syntax of a profile that
// is not enabled is reported as E_UNSUPPORTED and dropped. When what is dropped keeps records out
// (a veto, a pattern item, the /regex suffix), the directive is blocked: its sink must not be
// built, unless errors are dropped.
//
// A veto is a list of conditions (AND); a sink's vetoes are OR'd. Includes are "template does not
// match P" conditions from "~P" items; the filter joins them, with the sink's include variables,
// into one veto.

// Directive is one directive and the variable it came from.
type Directive struct {
	Variable  string
	Directive string
}

type pattern struct {
	negate bool
	regex  string
}

type entry struct {
	target   string
	patterns []pattern
	levels   *levelRange
}

type items struct {
	lead     *levelRange
	entries  []entry
	vetoes   [][]condition
	includes []condition
}

type member struct {
	entry    entry
	variable string
}

type group struct {
	defaultLevels *levelRange
	members       []member
	vetoes        [][]condition
	includes      []condition
	blocked       bool
}

type resolvedRule struct {
	channel    string
	anyChannel bool
	literal    bool
	conditions []condition
	levels     levelRange
}

type parsedDirective struct {
	lead     *levelRange
	rules    []resolvedRule
	vetoes   [][]condition
	includes []condition
	blocked  bool // the sink must not be built
}

type parser struct {
	groups       func(name string) ([]Directive, bool)
	levels       *Levels
	d            *diagnostics
	profiles     profileSet
	onError      OnError
	parsedGroups map[string]*group // nil value: no such group
	// groupDirectives holds every group looked up, in order, with its directives.
	groupDirectives []namedDirectives
	// blocked is set when something that keeps records out was dropped; read and reset by
	// directive().
	blocked bool
}

type namedDirectives struct {
	name       string
	directives []Directive
}

func (p *parser) directive(directive, variable string) parsedDirective {
	p.blocked = false
	it := p.items(directive, variable, false)
	var rules []resolvedRule
	for _, e := range it.entries {
		rules = append(rules, p.resolve(e.target, e.patterns, e.levels,
			levelRange{int(LevelTrace), noCeiling}, variable, nil, &it.vetoes, &it.includes)...)
	}
	return parsedDirective{lead: it.lead, rules: rules, vetoes: it.vetoes, includes: it.includes, blocked: p.blocked}
}

// unsupported reports syntax of a missing profile; blocks when dropping it would let records
// through.
func (p *parser) unsupported(profile Profile, variable, text string, blocks bool) {
	name := string(profile)
	tail := ""
	if blocks {
		tail = "; the sink is not built"
	}
	p.d.add(CodeUnsupported, variable, text, fmt.Sprintf(
		"Needs the %s profile, which this configuration does not implement%s.", strings.ToUpper(name[:1])+name[1:], tail))
	p.blocked = p.blocked || (blocks && p.onError != Drop)
}

// keptOutDropped records that a filter that keeps records out was invalid and dropped: under
// Block, the sink is not built.
func (p *parser) keptOutDropped() {
	p.blocked = p.blocked || p.onError == Block
}

func (p *parser) items(directive, variable string, inGroup bool) items {
	directive = stripComments(directive)

	// Rust's "/regex" suffix: everything after the first top-level "/", taken literally.
	directive, suffix, hasSuffix := splitSuffix(directive)
	if hasSuffix && strings.Contains(suffix, "#") {
		p.d.add(CodeInvalidItem, variable, "/"+suffix, `Use a quoted pattern for a regex with "#": ~"#\d+".`)
		p.keptOutDropped()
		hasSuffix = false
	}

	if !balanced(directive) {
		p.d.add(CodeUnbalanced, variable, directive, "Brackets or quotes do not balance.")
	}

	var it items
	for position, item := range split(directive, ',') {
		if item == "" {
			continue
		}

		// A line break in a name, or a top-level ":" before whitespace, means a missing "," or ";".
		// Other colons belong to a name: hyper::proto, app:db.
		if missingSeparator(outside(item)) {
			p.d.add(CodeMissingSeparator, variable, item, `Missing "," or ";".`)
			continue
		}

		// "#" is reserved outside quotes: it only starts a comment line.
		if strings.Contains(withoutQuoted(item), "#") {
			p.d.add(CodeInvalidItem, variable, item, `Quote a name or value with "#": "app#1", {color="#fff"}.`)
			if strings.HasPrefix(item, "!") || isPatternItem(item) {
				p.keptOutDropped()
			}
			continue
		}

		// Pattern items, also allowed in groups: "~P" is an include, "!~P" a veto.
		if isPatternItem(item) {
			if !p.profiles.has(ProfilePatterns) {
				p.unsupported(ProfilePatterns, variable, item, true)
			} else if !p.patternItem(item, variable, &it) {
				p.keptOutDropped()
			}
			continue
		}

		if target, ok := strings.CutPrefix(item, "!"); ok {
			if vetoes, ok := p.veto(target, item, variable, inGroup); ok {
				it.vetoes = append(it.vetoes, vetoes...)
			} else {
				p.keptOutDropped()
			}
			continue
		}

		eq := last(item, '=')

		// The lead: a single bare word in first position is always a level.
		if position == 0 && eq < 0 && !strings.ContainsAny(item, `|@[{!~"`) {
			if r, ok := p.levelRange(item, item, variable, "The first word of a directive must be a level."); ok {
				it.lead = &r
			}
			continue
		}

		target := item
		var levels *levelRange
		if eq >= 0 {
			r, ok := p.levelRange(item[eq+1:], item, variable, `Unknown level after "=".`)
			if !ok {
				continue
			}
			target, levels = trim(item[:eq]), &r
		}

		// Directive patterns: "T~P" or "T!~P" after the names and blocks.
		target, patternText, hasPatterns := splitTarget(target)
		var patterns []pattern
		if hasPatterns {
			if !p.profiles.has(ProfilePatterns) {
				p.unsupported(ProfilePatterns, variable, item, false)
				continue
			}
			var ok bool
			if patterns, ok = extensions.patterns(patternText, variable, p.d); !ok {
				continue
			}
		}

		if target == "" {
			p.d.add(CodeInvalidItem, variable, item, "Empty target.")
			continue
		}
		it.entries = append(it.entries, entry{target: target, patterns: patterns, levels: levels})
	}

	if hasSuffix {
		switch {
		case !p.profiles.has(ProfilePatterns):
			p.unsupported(ProfilePatterns, variable, "/"+suffix, true)
		case suffix == "":
			p.d.add(CodeInvalidItem, variable, "/", `Empty regex after "/".`)
			p.keptOutDropped()
		case !p.addPattern(false, suffix, variable, &it):
			p.keptOutDropped()
		}
	}
	return it
}

func missingSeparator(top string) bool {
	for i := 0; i < len(top); i++ {
		c := top[i]
		if c == '\r' || c == '\n' || (c == ':' && (i+1 == len(top) || isSpace(top[i+1]))) {
			return true
		}
	}
	return false
}

// levelRange reads "info" as (9, none) and "info..warning" as (9, 17), the ceiling of warning's
// band.
func (p *parser) levelRange(text, item, variable, unknown string) (levelRange, bool) {
	parts := strings.Split(trim(text), "..")
	if len(parts) == 1 {
		min, ok := p.levels.Severity(parts[0])
		if !ok {
			p.d.add(CodeUnknownLevel, variable, item, unknown)
			return levelRange{}, false
		}
		return levelRange{min, noCeiling}, true
	}
	if len(parts) != 2 || trim(parts[0]) == "" || trim(parts[1]) == "" {
		p.d.add(CodeInvalidLevelRange, variable, item, "A level range is min..max.")
		return levelRange{}, false
	}
	min, okMin := p.levels.Severity(parts[0])
	max, okMax := p.levels.Severity(parts[1])
	if !okMin || !okMax {
		p.d.add(CodeUnknownLevel, variable, item, unknown)
		return levelRange{}, false
	}
	if min >= int(LevelOff) || max >= int(LevelOff) || max < min {
		p.d.add(CodeInvalidLevelRange, variable, item, `A level range is min..max with min at most max, and without "off".`)
		return levelRange{}, false
	}
	return levelRange{min, ceiling(max)}, true
}

func (p *parser) veto(target, item, variable string, inGroup bool) ([][]condition, bool) {
	if inGroup {
		p.d.add(CodeVetoInGroup, variable, item, "Group definitions cannot contain full vetoes; pattern items are allowed.")
		return nil, false
	}
	if last(target, '=') >= 0 {
		p.d.add(CodeInvalidItem, variable, item, "A veto has no level.")
		return nil, false
	}
	if first(target, '~') >= 0 {
		p.d.add(CodeInvalidItem, variable, item, "A veto takes no directive pattern: !~P drops matching records from the whole sink.")
		return nil, false
	}

	names, blocks, ok := p.splitBlocks(trim(target), variable, true)
	if !ok {
		return nil, false
	}
	if names == "" && len(blocks) == 0 {
		p.d.add(CodeInvalidItem, variable, item, `A veto is "!" followed by channels, a span block, a field block or a combination: !php, !app{uid=1}, ![span].`)
		return nil, false
	}
	if names == "" {
		return [][]condition{blocks}, true
	}

	// "!a|b" drops those channels; with blocks, only their records that match the blocks.
	var channels []channelName
	for _, name := range split(names, '|') {
		if name == "" {
			p.d.add(CodeEmptyName, variable, item, `Empty name between "|".`)
			return nil, false
		}
		if strings.HasPrefix(name, "@") {
			p.d.add(CodeInvalidItem, variable, item, "A veto names channels, not groups.")
			return nil, false
		}
		channel, ok := p.channelName(name, variable, item)
		if !ok {
			return nil, false
		}
		channels = append(channels, channel)
	}
	return [][]condition{append([]condition{channelMatch{names: channels}}, blocks...)}, true
}

// channelName reads a channel name of a rule or veto; a quoted name must be quoted whole.
func (p *parser) channelName(name, variable, text string) (channelName, bool) {
	if !strings.Contains(name, `"`) {
		return channelName{name: name}, true
	}
	if name[0] != '"' || closingQuote(name, 0) != len(name)-1 || len(name) < 3 {
		p.d.add(CodeInvalidItem, variable, text, `Quote a whole channel name: "app:db".`)
		return channelName{}, false
	}
	return channelName{name: unquote(name), literal: true}, true
}

func (p *parser) resolve(target string, patterns []pattern, forced *levelRange, fallback levelRange,
	variable string, seen map[string]bool, vetoes *[][]condition, includes *[]condition) []resolvedRule {
	names, conditions, ok := p.splitBlocks(target, variable, false)
	if !ok {
		return nil
	}
	if names == "" && len(conditions) == 0 {
		p.d.add(CodeInvalidItem, variable, target, "Empty target.")
		return nil
	}

	// T{f=v}~P adds a condition on the template.
	for _, pat := range patterns {
		c, ok := extensions.template(pat.regex, pat.negate, variable, p.profiles, p.d)
		if !ok {
			return nil // never widen a rule
		}
		conditions = append(conditions, c)
	}

	levels := fallback
	if forced != nil {
		levels = *forced
	}
	if names == "" {
		return []resolvedRule{{anyChannel: true, conditions: conditions, levels: levels}}
	}

	var out []resolvedRule
	for _, name := range split(names, '|') {
		if name == "" {
			p.d.add(CodeEmptyName, variable, target, `Empty name between "|".`)
			continue
		}
		groupName, isGroup := strings.CutPrefix(name, "@")
		if !isGroup {
			channel, ok := p.channelName(name, variable, target)
			if ok {
				out = append(out, resolvedRule{channel: channel.name, literal: channel.literal, conditions: conditions, levels: levels})
			}
			continue
		}

		groupName = nameKey(groupName)
		if seen[groupName] {
			p.d.add(CodeRecursiveGroup, variable, name, "The group contains itself.")
			continue
		}
		g := p.group(groupName)
		if g == nil {
			p.d.add(CodeUnknownGroup, variable, name, "No such group.")
			continue
		}

		p.blocked = p.blocked || g.blocked
		// Pattern items in a group apply to the sink that references it.
		*vetoes = append(*vetoes, g.vetoes...)
		*includes = append(*includes, g.includes...)

		inner := map[string]bool{groupName: true}
		for k := range seen {
			inner[k] = true
		}
		groupFallback := fallback
		if g.defaultLevels != nil {
			groupFallback = *g.defaultLevels
		}
		for _, m := range g.members {
			memberForced := forced
			if memberForced == nil {
				memberForced = m.entry.levels
			}
			// The outer conditions combine with every member rule's conditions.
			for _, r := range p.resolve(m.entry.target, m.entry.patterns, memberForced, groupFallback, m.variable, inner, vetoes, includes) {
				r.conditions = append(append([]condition(nil), conditions...), r.conditions...)
				out = append(out, r)
			}
		}
	}
	return out
}

// splitBlocks reads `a|b[request{user=5}]{g, h=~"re"}` as "a|b" and the conditions of its blocks,
// ANDed. False after a reported error.
func (p *parser) splitBlocks(target, variable string, inVeto bool) (string, []condition, bool) {
	var fieldText, spanText string
	var hasFields, hasSpan bool
	open := blockStart(target)
	if open >= 0 && target[open] == '{' {
		fieldText, hasFields = target[open+1:len(target)-1], true
		target = trimRight(target[:open])
		open = blockStart(target)
	}
	if open >= 0 && target[open] == '[' {
		spanText, hasSpan = target[open+1:len(target)-1], true
		target = trimRight(target[:open])
	}
	if strings.ContainsAny(target, "[]{}") {
		p.d.add(CodeInvalidFieldBlock, variable, target, "Blocks follow the name, once each: name[span]{field=value}.")
		return "", nil, false
	}

	var conditions []condition
	if hasSpan {
		if !p.profiles.has(ProfileSpans) {
			p.unsupported(ProfileSpans, variable, "["+spanText+"]", inVeto)
			return "", nil, false // never widen a rule
		}
		c, ok := extensions.span(spanText, variable, p.profiles, p.d)
		if !ok {
			return "", nil, false
		}
		conditions = append(conditions, c)
	}
	if hasFields {
		if !p.profiles.has(ProfileFields) {
			p.unsupported(ProfileFields, variable, "{"+fieldText+"}", inVeto)
			return "", nil, false
		}
		filters, ok := extensions.fieldFilters(fieldText, "{"+fieldText+"}", variable, p.profiles, p.d)
		if !ok {
			return "", nil, false
		}
		conditions = append(conditions, filters...)
	}
	return target, conditions, true
}

// patternItem reads one pattern item: "!~P" becomes a veto on a matching template; "~P" joins
// the include veto as a not-matching condition. False when the item was invalid and dropped.
func (p *parser) patternItem(item, variable string, it *items) bool {
	patterns, ok := extensions.patterns(item, variable, p.d)
	if !ok {
		return false
	}
	if len(patterns) != 1 {
		p.d.add(CodeInvalidItem, variable, item, "A pattern item holds one pattern.")
		return false
	}
	return p.addPattern(patterns[0].negate, patterns[0].regex, variable, it)
}

func (p *parser) addPattern(negate bool, regex, variable string, it *items) bool {
	// "!~P" vetoes records whose template matches; "~P" joins the include veto as "does not match".
	c, ok := extensions.template(regex, !negate, variable, p.profiles, p.d)
	if !ok {
		return false
	}
	if negate {
		it.vetoes = append(it.vetoes, []condition{c})
	} else {
		it.includes = append(it.includes, c)
	}
	return true
}

func (p *parser) group(name string) *group {
	if g, ok := p.parsedGroups[name]; ok {
		return g
	}
	directives, ok := p.groups(name)
	if !ok {
		p.parsedGroups[name] = nil
		return nil
	}
	p.groupDirectives = append(p.groupDirectives, namedDirectives{name, directives})

	g := &group{}
	outer := p.blocked
	p.blocked = false
	for _, d := range directives {
		it := p.items(d.Directive, d.Variable, true)
		if it.lead != nil {
			g.defaultLevels = it.lead
		}
		for _, e := range it.entries {
			g.members = append(g.members, member{entry: e, variable: d.Variable})
		}
		g.vetoes = append(g.vetoes, it.vetoes...)
		g.includes = append(g.includes, it.includes...)
	}
	g.blocked = p.blocked
	p.blocked = outer
	p.parsedGroups[name] = g
	return g
}

// isPatternItem tells whether an item is a pattern item: "~P" or "!~P" at its start.
func isPatternItem(item string) bool {
	return strings.HasPrefix(item, "~") || strings.HasPrefix(item, "!~")
}

// splitSuffix splits Rust's /regex suffix off a directive: everything after the first top-level
// "/".
func splitSuffix(directive string) (string, string, bool) {
	slash := first(directive, '/')
	if slash < 0 {
		return directive, "", false
	}
	return directive[:slash], trim(directive[slash+1:]), true
}

// splitTarget splits directive patterns off a target: `a[s]{f=v}!~P` gives `a[s]{f=v}` and
// `!~P`.
func splitTarget(target string) (string, string, bool) {
	tilde := first(target, '~')
	if tilde < 0 {
		return target, "", false
	}
	cut := tilde
	if tilde > 0 && target[tilde-1] == '!' {
		cut--
	}
	return trim(target[:cut]), target[cut:], true
}
