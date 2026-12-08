/*
Package bidi resolves text directions and returns source intervals for bidi
layout. Clients retain the source text and perform shaping, line breaking,
glyph placement and mirroring. Positions are UTF-8 byte offsets and intervals
are half-open.

# Layout clients

Use [Analyze] for a complete layout input, which may contain multiple bidi
scopes separated by preserved newlines. It resolves those scopes independently
while returning one reusable [Analysis]. Use [Analysis.LogicalSegments] for
style intersection and shaping, and [Analysis.Separators] to retain break tokens,
including consecutive separators and CRLF.

After choosing line breaks, call [Analysis.Line] to obtain independent working
[ResolvedLevels] in original-input coordinates. Apply client-identified L1
intervals with [ResolvedLevels.ApplyL1], then call [ResolvedLevels.Reorder].
[Ordering] holds runs in left-to-right visual order. Visit each run's source
intervals with Run.Segments(run.IsOpposite(LeftToRight)). Characters within each
interval remain in logical order.

Line extraction validates ranges, UTF-8 boundaries and CRLF boundaries.
Cross-scope requests return a [ScopeBoundaryError]. Empty and separator-only
lines are valid; layout remains responsible for creating their line boxes.
Extraction and reordering do not mutate the aggregate analysis.

[DefaultDirection] supplies the base direction for every scope; it is not
first-strong detection. [Analyze] returns errors for malformed UTF-8, input
failures, oversized scopes and IgnoreParagraphSeparators(true).

# Single-scope clients

[ResolveParagraph] preserves the lower-level single-scope API. By default it
stops at and omits the first paragraph separator. Use a bounded reader rather
than repeatedly invoking it on a shared stream. [ResolvedLevels.Split],
[ResolvedLevels.ApplyL1] and [ResolvedLevels.Reorder] modify working data;
[ResolvedLevels.Clone] preserves an independent copy. Aggregate clients instead
extract fresh lines from their analysis.

# Limitations

The package does not claim full UAX#9 conformance. Legacy embedding and override
controls are unsupported; [RecognizeLegacy] has no effect. FSI is unsupported by
reordering. [TestMode] is for synthetic examples, not ordinary text.
Clients identify L1 intervals using original bidi classes. The package does not
select line breaks or construct document paragraphs or vlists.

# License

Governed by the 3-Clause BSD license in the module root.
Copyright Norbert Pillmayer <norbert@pillmayer.com>
*/
package bidi

import (
	"github.com/npillmayer/schuko/tracing"
)

// tracer traces to uax.bidi
func tracer() tracing.Trace {
	return tracing.Select("uax.bidi")
}

// UnicodeVersion is the UAX#9 version this implementation follows.
const UnicodeVersion = "13.0.0"

// A Direction indicates the overall flow of text.
type Direction int

const (
	// LeftToRight indicates a requirement to order the characters of a script
	// from left to right.
	LeftToRight Direction = iota
	// RightToLeft indicates a requirement to order the characters of a script
	// from right to left.
	RightToLeft
)

// String returns either "L2R" or "R2L".
func (dir Direction) String() string {
	switch dir {
	case LeftToRight:
		return "L2R"
	case RightToLeft:
		return "R2L"
	}
	return "unknown direction"
}
