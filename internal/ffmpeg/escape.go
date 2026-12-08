package ffmpeg

import "strings"

// FFmpeg filter graphs have two quoting levels (see ffmpeg-filters(1),
// "Notes on filtergraph escaping"):
//
//  1. a value inside a filter's option list, where ':' separates options;
//  2. the filter graph itself, where ',', ';', '[', ']' are structural.
//
// EscapeOptionValue handles level 1 and EscapeGraph handles level 2. A value
// placed in a graph string needs both: EscapeGraph(EscapeOptionValue(v)).

func EscapeOptionValue(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `'`, `\'`, `:`, `\:`)
	return r.Replace(v)
}

func EscapeGraph(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `'`, `\'`, `[`, `\[`, `]`, `\]`, `,`, `\,`, `;`, `\;`)
	return r.Replace(v)
}

// FilterValue escapes an arbitrary string for use as a filter option value in
// a -filter_complex graph.
func FilterValue(v string) string {
	return EscapeGraph(EscapeOptionValue(v))
}
