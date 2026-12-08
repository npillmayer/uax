package bidi

import (
	"bufio"
	"bytes"
	"fmt"
	"io"

	unicodebidi "golang.org/x/text/unicode/bidi"
)

// scopeInput owns the buffered reader for the entire input. A scope boundary
// never closes or replaces that reader, even if it has read ahead into a later
// scope. Text is buffered one scope at a time for aggregate analysis.
type scopeInput struct {
	reader  *bufio.Reader
	offset  uint64
	invalid []uint64 // UTF-8 continuation bytes and the interior of CRLF
	err     error    // terminal input error; callers cannot resume after a failed scope
}

type scopeBoundary struct{ from, to uint64 }

type scannedScope struct {
	from, to  uint64
	text      []byte // excludes the terminating separator
	separator scopeBoundary
}

func newScopeInput(input io.Reader) *scopeInput {
	return &scopeInput{reader: bufio.NewReader(input)}
}

// next distinguishes a completed scope from input exhaustion. Separators belong
// to the preceding scope; CRLF is one separator. EOF never creates a phantom
// scope after a trailing separator. Non-EOF input errors are propagated.
func (input *scopeInput) next() (result scannedScope, err error) {
	if input.err != nil {
		return scannedScope{}, input.err
	}
	defer func() {
		if err != nil {
			input.err = err
		}
	}()
	scope := scannedScope{from: input.offset}
	for {
		r, size, err := input.reader.ReadRune()
		if err != nil {
			if err == io.EOF && input.offset > scope.from {
				scope.to = input.offset
				return scope, nil
			}
			return scannedScope{}, err
		}
		// ReadRune replaces malformed UTF-8. Reject it instead of changing source
		// bytes and invalidating the aggregate coordinate contract.
		if r == '\uFFFD' && size == 1 {
			return scannedScope{}, fmt.Errorf("bidi: invalid UTF-8 at byte %d", input.offset)
		}
		start := input.offset
		input.offset += uint64(size)
		for at := start + 1; at < input.offset; at++ {
			input.invalid = append(input.invalid, at)
		}
		props, _ := unicodebidi.LookupRune(r)
		if props.Class() == unicodebidi.B {
			if r == '\r' {
				next, err := input.reader.Peek(1)
				if len(next) == 1 && next[0] == '\n' {
					_, _ = input.reader.ReadByte()
					input.invalid = append(input.invalid, input.offset)
					input.offset++
				} else if err != nil && err != io.EOF {
					return scannedScope{}, err
				}
			}
			scope.to = input.offset
			scope.separator = scopeBoundary{start, input.offset}
			return scope, nil
		}
		if uint64(len(scope.text))+uint64(size) > uint64(1<<32-1) {
			return scannedScope{}, fmt.Errorf("bidi: scope at byte %d exceeds the supported 32-bit length", scope.from)
		}
		scope.text = append(scope.text, string(r)...)
	}
}

// resolvedScope is the internal hand-off to aggregate analysis.
// Levels use scope-local positions; source boundaries use input-wide positions.
// Separators are metadata rather than shaping text, and have the base direction
// returned by levels.ParagraphDirection().
type resolvedScope struct {
	from, to  uint64
	separator scopeBoundary
	levels    *ResolvedLevels
}

// resolveNext starts a fresh scanner AND parser for every scope. This resets
// strong/weak context, bracket tracking and isolate stacks without disturbing
// buffered input. CSS continuation markup must be supplied by the markup owner;
// literal Unicode controls are never reopened across scope boundaries.
func (input *scopeInput) resolveNext(markup OutOfLineBidiMarkup, opts ...Option) (resolvedScope, error) {
	scope, err := input.next()
	if err != nil {
		return resolvedScope{}, err
	}
	var localMarkup OutOfLineBidiMarkup
	if markup != nil {
		localMarkup = func(at uint64) int { return markup(scope.from + at) }
	}
	scanner := newScanner(bytes.NewReader(scope.text), localMarkup, opts...)
	// The new path permits continuation markup at the beginning of every
	// scope, including offset zero. Leave the legacy entry point unchanged.
	scanner.lastMarkupPos = -1
	parser, err := newParser(scanner)
	if err != nil {
		return resolvedScope{}, err
	}
	levels := parser.ResolveLevels()
	return resolvedScope{scope.from, scope.to, scope.separator, levels}, nil
}
