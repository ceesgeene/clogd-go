package clogd

import (
	"sort"
	"sync"
)

// forChannel is what a channel needs: the range of its static rule (or the default), and the
// rules with conditions that match its name, most specific first.
type forChannel struct {
	levels      levelRange
	conditional []*rule
}

// Filter is one sink's compiled filter. It is safe for concurrent use: the per-channel cache is
// a sync.Map, filled once per new channel.
type Filter struct {
	defaultLevels levelRange
	rules         []*rule // most specific first
	// channelVetoes are the vetoes that test the channel alone, resolved in the cache.
	channelVetoes []channelMatch
	// vetoes are every other veto: each a list of conditions (AND); the list is OR'd.
	vetoes    [][]condition
	separator string
	cache     sync.Map // channel => *forChannel
	// needsRecord is whether a rule or veto reads more than the level and the channel; decided once.
	needsRecord bool
}

// compileFilter builds a sink's filter from its directives; false when a directive is blocked:
// the sink must not be built.
func compileFilter(directives []Directive, p *parser, vetoes [][]condition, includes []condition, separator string) (*Filter, bool) {
	blocked := false
	f := &Filter{defaultLevels: levelRange{int(LevelWarning), noCeiling}, separator: separator}
	for _, d := range directives {
		parsed := p.directive(d.Directive, d.Variable)
		blocked = blocked || parsed.blocked
		if parsed.lead != nil {
			f.defaultLevels = *parsed.lead // the last default wins
		}
		for _, r := range parsed.rules {
			f.rules = append(f.rules, &rule{
				channel: r.channel, anyChannel: r.anyChannel, literal: r.literal,
				conditions: r.conditions, levels: r.levels, order: len(f.rules),
			})
		}
		vetoes = append(vetoes, parsed.vetoes...)
		includes = append(includes, parsed.includes...)
	}

	// "~P" items and the sink's include variables are OR'd: drop records that match none.
	if len(includes) > 0 {
		vetoes = append(vetoes, includes)
	}
	if blocked {
		return nil, false
	}

	for _, r := range f.rules {
		r.rank = r.specificity() // once, not per comparison
	}
	sort.Slice(f.rules, func(i, j int) bool {
		a, b := f.rules[i].rank, f.rules[j].rank
		for k := range a {
			if a[k] != b[k] {
				return a[k] > b[k]
			}
		}
		return false
	})
	for _, v := range vetoes {
		if len(v) == 1 {
			if c, ok := v[0].(channelMatch); ok {
				f.channelVetoes = append(f.channelVetoes, c)
				continue
			}
		}
		f.vetoes = append(f.vetoes, v)
	}
	f.needsRecord = len(f.vetoes) > 0
	for _, r := range f.rules {
		f.needsRecord = f.needsRecord || len(r.conditions) > 0
	}
	return f, true
}

// Allows gives the full decision on a record: rules, then vetoes. Call it after the adapter's
// processors have run.
func (f *Filter) Allows(r Record) bool {
	severity := clamp(r.Level())
	channel := f.forChannel(r.Channel())

	// Fast path: nothing for this channel reads the record, so the level decides alone.
	if len(channel.conditional) == 0 {
		if !channel.levels.passes(severity) {
			return false
		}
		if len(f.vetoes) == 0 {
			return true
		}
	}

	l := &lookup{record: r, separator: f.separator}
	levels := channel.levels
	for _, rule := range channel.conditional {
		if all(rule.conditions, l) {
			levels = rule.levels
			break
		}
	}
	if !levels.passes(severity) {
		return false
	}
	for _, v := range f.vetoes {
		if all(v, l) {
			return false
		}
	}
	return true
}

// MayAllow is a cheap upper bound with only the severity and the channel: false when no record
// of them can pass. Channel vetoes included.
func (f *Filter) MayAllow(severity int, channel string) bool {
	severity = clamp(severity)
	c := f.forChannel(channel)
	if c.levels.passes(severity) {
		return true
	}
	for _, rule := range c.conditional {
		if rule.levels.passes(severity) {
			return true
		}
	}
	return false
}

// NeedsRecord is false when levels and channel vetoes decide alone: MayAllow is then the whole
// decision, and an adapter can skip building a record for it.
func (f *Filter) NeedsRecord() bool {
	return f.needsRecord
}

// IsOff tells whether the filter passes nothing: then do not build the sink.
func (f *Filter) IsOff() bool {
	if f.defaultLevels.min < int(LevelOff) {
		return false
	}
	for _, r := range f.rules {
		if r.levels.min < int(LevelOff) {
			return false
		}
	}
	return true
}

// Floor returns the lowest severity any rule can pass; adapters use it as a cheap global
// threshold.
func (f *Filter) Floor() int {
	floor := f.defaultLevels.min
	for _, r := range f.rules {
		floor = min(floor, r.levels.min)
	}
	return floor
}

func (f *Filter) forChannel(channel string) *forChannel {
	if c, ok := f.cache.Load(channel); ok {
		return c.(*forChannel)
	}
	c, _ := f.cache.LoadOrStore(channel, f.resolveChannel(channel))
	return c.(*forChannel)
}

func (f *Filter) resolveChannel(channel string) *forChannel {
	for _, v := range f.channelVetoes {
		if v.matchesChannel(channel, f.separator) {
			return &forChannel{levels: levelRange{int(LevelOff), noCeiling}}
		}
	}
	// Rules with conditions sort before all static rules, so the first static match is the most
	// specific.
	c := &forChannel{levels: f.defaultLevels}
	for _, r := range f.rules {
		if !r.matchesChannel(channel, f.separator) {
			continue
		}
		if len(r.conditions) > 0 {
			c.conditional = append(c.conditional, r)
			continue
		}
		c.levels = r.levels
		break
	}
	return c
}

// clamp counts a severity outside 1-24 as the nearest end of the scale, so "off" drops it.
func clamp(severity int) int {
	return max(int(LevelTrace), min(severity, 24))
}
