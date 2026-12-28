// Package clogdslog is a log/slog handler configured by CLOGD: it passes each record to the sinks
// whose filter allows it.
//
// slog has no logger names, so the channel is a top-level attribute set with Logger.With
// ("channel" unless Options.ChannelKey renames it). The handler sees it before any record exists,
// so Enabled can rule out a level for that channel without building one. A channel attribute
// inside a group or on a single log call is an ordinary field.
//
// Levels map to severities as slog level + 9, clamped to 1–24: Debug 5, Info 9, Warn 13,
// Error 17.
//
// Attributes are fields; groups make dotted paths (http.status).
//
// slog keeps no format string, so patterns match the message.
//
// slog records carry no spans, so span blocks never match.
package clogdslog
