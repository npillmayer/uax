# Bidi paragraphs within one layout paragraph

## Agreed contract

The aggregate analysis preserves the complete input and its coordinates. Bidi
scopes remain an internal concern. Clients supply text after their applicable
whitespace processing and retain responsibility for line boxes, spacing,
indentation and vlist assembly. One layout paragraph can contain multiple bidi
scopes without becoming multiple layout paragraphs.

### Separator ownership

A paragraph separator belongs to the scope it terminates. Preserve its byte
interval and paragraph embedding level; do not expose it as ordinary shaping
text. Separators may be stored explicitly alongside resolved levels.

For `"A\n\nB"`:

| Scope | Content | Full byte interval | Separator interval |
|---|---|---|---|
| 1 | `"A\n"` | `[0, 2)` | `[1, 2)` |
| 2 | `"\n"` | `[2, 3)` | `[2, 3)` |
| 3 | `"B"` | `[3, 4)` | None |

- Consecutive separators remain distinct, including separator-only scopes.
- CRLF is one terminating sequence covering both characters.
- A trailing separator does not manufacture an additional empty bidi scope.
  A trailing empty layout line is the client's decision.
- Empty input produces an empty analysis.
- The aggregate API reports separator intervals so clients need not reproduce
  bidi classification to discover boundaries.
- Existing `ResolveParagraph` behavior remains unchanged.

### Coordinates and ownership

All aggregate public positions are UTF-8 byte offsets from the start of the
input, expressed as half-open intervals `[from, to)`. This includes logical
segments, separator intervals, line requests, extracted levels and `ApplyL1`.
Internal scopes may use local offsets, but those offsets must not escape through
the aggregate API.

Line extraction returns an independent working result with input-relative
coordinates. Extracting, resetting or reordering a line must not mutate the
analysis or another extracted line. Reject reversed ranges, out-of-range
positions and positions inside UTF-8 characters. Clients choose suitable text
boundaries for layout.

### Line requests

A line may include its terminating separator but not text from the next scope.
For `"A\n\nB"`, `[0, 2)`, `[2, 3)`, `[3, 4)` and content-only `[0, 1)` are
valid. `[0, 3)` crosses a scope boundary and is an error.

The recommended layout convention assigns a terminating separator to the
preceding line. Content-only extraction is allowed for clients storing break
tokens separately. A crossing request returns an inspectable error identifying
the first crossed boundary; it is not truncated, split or reordered across it.
A request must not split a CRLF terminating sequence.

An empty request `[p, p)` at a character boundary yields empty levels with the
applicable base direction. At a shared boundary it belongs to the following
scope; at EOF it uses the final scope's direction, or the supplied base direction
for empty input. Bidi processing does not decide whether an empty layout line
exists.

### L1 and reordering

Resolve directional context before line breaking. After extraction, the client
supplies L1 intervals and calls `Reorder`, as with the existing API. Separators
already have the paragraph level; including them in a reset is harmless.
Qualifying preceding whitespace still needs a client-supplied reset. Extraction
does not automatically apply L1.

A supplied base direction applies to every scope. Literal Unicode formatting
controls terminate at the scope boundary. CSS-created continuation controls
remain the responsibility of the layer translating CSS markup.

## Implementation sequence

1. Internal scope scanning and fresh resolution per scope, preserving buffered
   input, separators and source offsets. Preserve `ResolveParagraph` behavior.
2. Aggregate analysis API with input-relative logical segments and boundaries.
3. Independent line extraction, validation, and end-to-end layout documentation.

PR 1 uses a persistent buffered scope reader followed by a fresh existing
scanner/parser per scope. This keeps the legacy channel protocol unchanged and
resets all resolution state by construction. Internal levels remain local to
the scope; the aggregate API must translate them in PR 2. Invalid UTF-8 and reader
errors are reported by this new internal path rather than silently truncating
input. The current per-scope 32-bit position limit still applies.

## PR 2: aggregate analysis

`Analyze(io.Reader, OutOfLineBidiMarkup, ...Option) (*Analysis, error)` resolves
all scopes and returns one analysis object. Its public surface is:

- `Len() uint64`: total input bytes, including controls and separators.
- `ParagraphDirection() Direction`: the supplied direction used by every scope.
- `LogicalSegments() iter.Seq[Segment]`: input-relative shaping intervals.
- `Separators() iter.Seq[Separator]`: source separator intervals and base direction.

Scope-level results remain private. Iterators yield values, allow early exit
and independent traversals, and do not mutate analysis state. No aggregate
reordering or line extraction is exposed in PR 2.

`IgnoreParagraphSeparators(true)` is rejected explicitly. Invalid UTF-8, reader
errors and oversized scopes return an error without a partial analysis. The
caller retains the source text; this stage stores resolved levels and separator
metadata, not a second complete source-text copy. PR 3 must add any character-
boundary information needed to validate line requests.

## PR 3: independent line extraction

`Analysis.Line(from, to) (*ResolvedLevels, error)` implements the agreed line
contract. Every result owns its scrap tree, has input-relative coordinates,
and can be reset and reordered independently. Empty lines retain position and
base direction. Separator scraps retain interval ownership and base direction
but are excluded from logical shaping segments and visual runs, even after L1.

Crossing a scope boundary returns `*ScopeBoundaryError` with `From`, `To`, and
`Boundary` fields. Other invalid endpoints/ranges return an error. Analysis
records UTF-8 continuation positions and CRLF interiors during scanning for
endpoint validation. It does not retain a second copy of the input text.
Internal scrap positions are now 64-bit to prevent truncation when translating
scope-local data into aggregate coordinates; the per-scope input limit remains
32-bit. Extraction clones the selected scope and clips its tree, so its work
and temporary storage are proportional to that scope's stored scraps.
