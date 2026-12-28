package clogd

import "strings"

// condition is what rules and vetoes test on a record. The core builds channel conditions; the
// extended profiles build field, span and template conditions.
type condition interface {
	// weight in rule selection: more weight is more specific.
	weight() int
	matches(l *lookup) bool
}

// lookup is one record as the conditions see it.
type lookup struct {
	record    Record
	separator string
}

func all(conditions []condition, l *lookup) bool {
	for _, c := range conditions {
		if !c.matches(l) {
			return false
		}
	}
	return true
}

// nameMatches tests a channel name of a rule or veto against a record's channel: a glob, or a
// name that matches itself and, with a hierarchy separator, its descendants. A quoted (literal)
// name is never a glob.
func nameMatches(name string, literal bool, channel, separator string) bool {
	if !literal && isGlob(name) {
		return globMatches(name, channel)
	}
	if name == channel {
		return true
	}
	// A descendant is the name, the separator and at least one more character.
	return separator != "" && len(channel) > len(name)+len(separator) &&
		strings.HasPrefix(channel, name) && strings.HasPrefix(channel[len(name):], separator)
}

type channelName struct {
	name    string
	literal bool
}

// channelMatch is the channel test of a channel veto "!name": one or more names, each a name, a
// glob or a quoted literal name. A veto that holds nothing else is decided by the channel alone.
type channelMatch struct {
	names []channelName
}

func (c channelMatch) weight() int { return 1 }

func (c channelMatch) matches(l *lookup) bool {
	return c.matchesChannel(l.record.Channel(), l.separator)
}

func (c channelMatch) matchesChannel(channel, separator string) bool {
	for _, n := range c.names {
		if nameMatches(n.name, n.literal, channel, separator) {
			return true
		}
	}
	return false
}
