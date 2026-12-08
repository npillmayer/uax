# Using package `bidi`

Import `github.com/npillmayer/uax/bidi` to analyze text directions and obtain
source intervals in visual order. Keep the original text: the API returns
positions, not shaped glyphs or copies of the text. All positions are **UTF-8
byte offsets**, and intervals are half-open: `[from, to)`.

## Choose an entry point

| API | Use it when |
|---|---|
| `Analyze(reader, markup, options...) (*Analysis, error)` | Your layout input may contain multiple bidi scopes, such as preserved newlines in one document paragraph. Recommended for layout clients. |
| `ResolveParagraph(reader, markup, options...) *ResolvedLevels` | You already have exactly one bidi scope and want the lower-level API. |

Pass `nil` for markup when no external isolate boundaries are needed.
`DefaultDirection(bidi.RightToLeft)` selects RTL paragraph embedding (level 1);
the default is LTR (level 0). This is an explicit choice, not first-strong
character detection. `ParagraphDirection()` retrieves it from either result.

## Layout workflow

1. Apply your document's whitespace processing, then call `Analyze` once.
2. Intersect `analysis.LogicalSegments()` with font and style spans. Shape and
   measure each resulting item with its resolved direction.
3. Choose line breaks. Preserve `analysis.Separators()` as break tokens,
   including consecutive separators; they are absent from shaping segments.
4. Call `analysis.Line(from, to)` for each selected line. It returns independent
   working levels in original-input coordinates.
5. Call `line.ApplyL1(from, to)` for each client-identified L1 interval.
6. Call `line.Reorder()`, then visit its runs and segments to place shaped text.
7. Assemble your line boxes into your layout paragraph's vlist.

The analysis remains reusable for another layout attempt. You do not need to
clone it before extracting lines. Document paragraph boundaries, indentation,
spacing, empty-line metrics and vlist assembly remain the client's responsibility.

## Example: analyze text and retained newlines

```go
text := "A\n\nB"
analysis, err := bidi.Analyze(strings.NewReader(text), nil)
if err != nil {
    return err
}
for segment := range analysis.LogicalSegments() {
    fmt.Printf("text [%d:%d] %q\n", segment.From, segment.To,
        text[segment.From:segment.To])
}
for separator := range analysis.Separators() {
    fmt.Printf("separator [%d:%d] %q\n", separator.From, separator.To,
        text[separator.From:separator.To])
}
```

Output:

```text
text [0:1] "A"
text [3:4] "B"
separator [1:2] "\n"
separator [2:3] "\n"
```

`Len()` includes every source byte. Separator `Dir` is the paragraph direction.
CRLF occupies one separator interval. Consecutive and trailing separators remain
represented. A trailing separator does not automatically create an empty layout
line; that is the client's decision. Empty input yields an empty analysis.

An LRI or RLI without a matching PDI extends to the end of its bidi scope,
including at EOF. The resolver retains its nesting and closes it internally
with a zero-length marker, without inserting bytes into the source. Literal
openers remain omitted from both logical shaping segments and visual runs,
including for nested or empty unclosed isolates. The same scope-end closure
applies to unclosed external LRI/RLI markup and to `ResolveParagraph`.

## Example: wrapping and an empty line in one layout paragraph

```go
text := "Go אבג  דה\n\nB"
analysis, err := bidi.Analyze(strings.NewReader(text), nil)
if err != nil {
    return err
}
// The line breaker chose a soft wrap at byte 11 and the mandatory breaks.
// These L1 intervals are specific to this example's original characters.
lines := []struct{ from, to, resetFrom uint64 }{
    {0, 11, 9}, {11, 16, 15}, {16, 17, 16}, {17, 18, 18},
}
var paragraphLines []*bidi.Ordering
for _, span := range lines {
    line, err := analysis.Line(span.from, span.to)
    if err != nil {
        return err
    }
    if err := line.ApplyL1(span.resetFrom, span.to); err != nil {
        return err
    }
    paragraphLines = append(paragraphLines, line.Reorder())
}
// Create four line boxes and assemble one vlist.
// paragraphLines[2] has no runs, but still represents an empty layout line.
```

The first line's two trailing spaces are reset to LTR, placing them at its
right-hand visual end. Its directional intervals are:

| Bytes | Text | Direction |
|---|---|---|
| `[0, 3)` | `"Go "` | LTR |
| `[3, 9)` | `"אבג"` | RTL |
| `[9, 11)` | `"  "` | LTR |

The final reset `[18, 18)` is an empty no-op. Extract the same intervals again
from `analysis` for another independent layout attempt.

## Rendering the resulting runs

`Ordering.Runs` is in left-to-right visual order for either paragraph direction.
Each run has `Dir` and `Length` (bytes). A run can contain noncontiguous source
intervals; do not derive source offsets from its length.

```go
for _, run := range order.Runs {
    for segment := range run.Segments(run.IsOpposite(bidi.LeftToRight)) {
        part := text[segment.From:segment.To]
        // Associate part and segment.Dir with the corresponding shaped glyphs.
        _, _ = part, segment.Dir
    }
}
```

Intervals retain logical character order. The client handles shaping, glyph
placement and mirroring. Do not reverse UTF-8 bytes or assume that reversing
runes preserves grapheme clusters. Separators retained in an extracted line
are omitted from logical shaping segments and visual runs.

## Line validation and errors

`Line(from, to)` accepts content-only intervals or intervals including their
terminating separator. It rejects reversed/out-of-range intervals, UTF-8
interiors, CRLF interiors and intervals crossing a bidi scope boundary.

```go
line, err := analysis.Line(from, to)
if err != nil {
    var crossing *bidi.ScopeBoundaryError
    if errors.As(err, &crossing) {
        fmt.Printf("line crosses boundary at byte %d\n", crossing.Boundary)
    }
    return err
}
// Apply L1 and reorder line here.
_ = line
```

For `"A\n\nB"`, `[0, 2)`, `[2, 3)`, `[3, 4)` and `[0, 1)` are valid;
`[0, 3)` crosses a boundary. Empty requests are valid at permitted endpoints,
including EOF. At shared boundaries they use the following scope's base
direction; at EOF they use the final scope's direction, or the supplied direction
for empty input.

`Analyze` reports invalid UTF-8, reader failures and oversized scopes without
returning a partial analysis. `IgnoreParagraphSeparators(true)` is rejected by
`Analyze` because it conflicts with independent scope resolution.

## Selecting L1 intervals

`ApplyL1` uses the line's paragraph embedding level, including inside nested
isolates. Call it before `Reorder`, including on the final line when applicable.
It does not identify eligible characters for you.

Using the **original bidi classes**, select segment/paragraph separators and
sequences of whitespace (`WS`) and isolate controls (`LRI`, `RLI`, `FSI`, `PDI`)
preceding those separators or the line end. Internal tabs may require additional
intervals. A separator already has base direction; including it in a reset is
harmless. Multiple or overlapping calls are supported.

To inspect an original character class, use the same Unicode lookup dependency:

```go
import unicodebidi "golang.org/x/text/unicode/bidi"

props, _ := unicodebidi.LookupRune(' ')
class := props.Class() // unicodebidi.WS
```

`ApplyL1` validates interval bounds but cannot validate character boundaries or
eligibility without the text. Reversed/out-of-range intervals return an error
without mutation. Empty intervals within the line's bounds are no-ops.

### Interaction with Text Shaping

Line breaking needs text widths, and those widths depend on the selected font
and shaping direction. First resolve bidi for the whole paragraph, then use
`LogicalSegments()` to intersect direction boundaries with font/style boundaries.
Do this before calling `Split` or `Reorder`. Unlike `Range()`, it descends into
nested isolates and returns a `Direction` directly. Number runs of bidi class
EN or AN are LTR even inside
an RTL isolate. The iterator omits zero-length intervals and isolate controls;
in-text controls leave gaps in the byte ranges, while external markup does not
consume bytes. Isolate boundaries are preserved even when adjacent segments
have the same direction. The result is not guaranteed to contain maximal runs
of a single direction.

This complete example prepares four shaping inputs by intersecting bidi
segments with three font spans. Only "FOUR" uses the bold font. The font names
stand for concrete fonts already selected by the client.
`TestMode(true)` makes uppercase letters represent RTL text for this example;
leave it off when processing real text.

```go
package main

import (
	"fmt"
	"strings"

	"github.com/npillmayer/uax/bidi"
)

func main() {
	text := "one two THREE FOUR FIVE"
	analysis, err := bidi.Analyze(strings.NewReader(text), nil, bidi.TestMode(true))
	if err != nil {
		panic(err)
	}
	styles := []struct {
		from, to uint64
		font     string
	}{
		{0, 14, "regular"},
		{14, 18, "bold"},
		{18, uint64(len(text)), "regular"},
	}
	for segment := range analysis.LogicalSegments() {
		for _, style := range styles {
			from := max(segment.From, style.from)
			to := min(segment.To, style.to)
			if from < to {
				// Shape text[from:to] using style.font and segment.Dir.
				fmt.Printf("%s %s [%d:%d] %q\n",
					segment.Dir, style.font, from, to, text[from:to])
			}
		}
	}
}
```

Output:

```text
L2R regular [0:8] "one two "
R2L regular [8:14] "THREE "
R2L bold [14:18] "FOUR"
R2L regular [18:23] " FIVE"
```

Replace the print operation with the client's shaping call, passing the selected
font, `segment.Dir`, and the original logical text `text[from:to]`. Do not reverse
the RTL input before shaping. Retain source-byte mappings with the glyphs and
advances so the line breaker and renderer can refer back to the original text.
If the shaper also requires uniform script or language, subdivide these items
at those boundaries as well.


## External directional markup

An `OutOfLineBidiMarkup` callback returns `0` or `MarkupLRI`, `MarkupRLI`,
`MarkupPDI`, `MarkupPDILRI`, or `MarkupPDIRLI` for a byte position. These are
markup constants, not raw Unicode class values. Markup consumes no source bytes.

With `Analyze`, callback positions refer to the whole input, including scope
starts. Literal Unicode isolate controls terminate at scope boundaries. If CSS
markup continues across a boundary, its owner must supply closing and reopening
markup there. Supply markup against the same input coordinates used for styles.

## Single-scope compatibility API

`ResolveParagraph` remains available for known single-scope input:

```go
levels := bidi.ResolveParagraph(strings.NewReader(text), nil,
    bidi.DefaultDirection(bidi.LeftToRight))
working := levels.Clone()
first, rest := working.Split(breakpoint, false)
// Apply L1 to the appropriate intervals in first before reordering.
order := first.Reorder()
_, _ = rest, order
```

By default it stops at and omits the first paragraph separator. Bound its reader
to the intended scope: buffering can read ahead. Do not repeatedly call it on a
shared reader to discover scopes; use `Analyze`.

`Split(at, false)` preserves positions. `Split(at, true)` rebases the suffix;
subsequent operations on that suffix must use the rebased coordinates. Empty
input yields empty parts, and cuts outside the range yield an empty part at the
appropriate side. The caller chooses valid character/grapheme boundaries.

`Split`, `ApplyL1`, and `Reorder` consume or modify working levels. Use `Clone`
to preserve them; copying the Go struct is insufficient. Cloning after reordering
does not restore logical order. In contrast, `Analysis.Line` already returns an
independent result, so the aggregate workflow needs no preliminary clone.

`IgnoreParagraphSeparators(true)` on the legacy API converts separators to
whitespace and allows directional influence across them. It is not a substitute
for multi-scope analysis inside one layout paragraph.

When an isolate is reduced to a neutral in its enclosing sequence, that neutral
retains the enclosing embedding direction for N2. In particular, an LTR isolate
at byte zero in an RTL scope must not pull the following outer space into LTR
ordering. The same rule applies to nested isolates and scopes after separators;
regressions cover literal and external controls. `Analyze` honors external
markup at byte zero, unlike the legacy entry point.

## Inspection and client-visible limits

- `LogicalSegments()` descends into isolates and omits their controls. Adjacent
  equal-direction segments need not merge. Intersect them with style spans
  rather than calling `Split` at style changes.
- `ResolvedLevels.Range()` reports outer classes and intervals, including
  synthetic delimiters; these are not numeric embedding levels.
- `DirectionAt(pos)` examines outer intervals only and defaults to LTR when
  unmatched. Use `ParagraphDirection()` for the paragraph's base direction.
- Logical-segment, separator and `Run.Segments` iterators are reusable and allow
  early exit. Do not mutate their backing objects during traversal.
- The older `SegmentIterator(true)` reverses backing segments in place. Prefer
  `Run.Segments` for new code.
- Legacy embedding/override controls (`LRE`, `RLE`, `LRO`, `RLO`, `PDF`) are not
  supported; `RecognizeLegacy` has no effect. FSI is not supported by reordering.
  The package does not claim full UAX#9 conformance.
- `TestMode(true)` is for examples/tests using uppercase Latin letters as RTL
  and `>`, `<`, `=` as isolate markers. Leave it off for ordinary input.
- Each analyzed scope is limited to 32-bit byte length; public aggregate and
  extracted-line positions use 64-bit offsets.

The examples above use `strings`, `fmt`, and (for error inspection) `errors` from
the standard library. Snippets using `return err` belong in a function returning
an error. Executable examples are included in the package's example tests.
