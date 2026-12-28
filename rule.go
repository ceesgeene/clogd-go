package clogd

import "strings"

// noCeiling is the ceiling of a range without one.
const noCeiling = 1 << 30

// levelRange is a threshold (the lowest severity that passes) and a ceiling (the lowest severity
// above a range min..max, or noCeiling).
type levelRange struct{ min, below int }

func (r levelRange) passes(severity int) bool {
	return severity >= r.min && severity < r.below
}

// rule is one rule: a channel (or any), conditions that must all match, and a level range.
type rule struct {
	channel    string // exact name or glob
	anyChannel bool   // no channel name: any channel
	literal    bool   // a quoted channel name: never a glob
	conditions []condition
	levels     levelRange
	order      int
	rank       [7]int // the specificity, computed once before the rules are sorted
}

func (r *rule) matchesChannel(channel, separator string) bool {
	return r.anyChannel || nameMatches(r.channel, r.literal, channel, separator)
}

func (r *rule) isGlob() bool { return !r.anyChannel && !r.literal && isGlob(r.channel) }

// specificity orders rules: conditions first, then any channel name over none, the longest
// literal prefix (a glob's characters before the first "*" or "?", or a whole name), the most
// literal characters, a name over a glob, more filters, later definition. For the channel a rule
// is chosen for, a matching name is the channel itself or one of its ancestors, so the exact
// match always has the longest prefix.
func (r *rule) specificity() [7]int {
	prefix, literals := 0, 0
	switch {
	case r.anyChannel:
	case r.isGlob():
		head, _, _ := strings.Cut(strings.ReplaceAll(r.channel, "?", "*"), "*")
		prefix = len([]rune(head))
		literals = len([]rune(strings.NewReplacer("*", "", "?", "").Replace(r.channel)))
	default:
		prefix = len([]rune(r.channel))
		literals = prefix
	}
	weight := 0
	for _, c := range r.conditions {
		weight += c.weight()
	}
	return [7]int{
		boolInt(len(r.conditions) > 0), boolInt(!r.anyChannel), prefix, literals,
		boolInt(!r.anyChannel && !r.isGlob()), weight, r.order,
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
