package bidi

import (
	"fmt"
	"io"
	"iter"
)

// Analysis holds independently resolved bidi scopes for one complete input.
// Its public positions are UTF-8 byte offsets from the start of that input.
// It does not create layout paragraphs or lines. The zero value is an empty
// analysis with LeftToRight paragraph direction. Its iterators do not mutate it.
type Analysis struct {
	scopes    []resolvedScope
	invalid   []uint64
	length    uint64
	direction Direction
}

// Analyze reads and resolves the complete input, separating bidi paragraphs
// internally. Class B separators terminate scopes; CRLF is one separator.
// Consecutive and trailing separators are retained, but a trailing separator
// does not create a further empty scope. Empty input yields an empty analysis.
// The same DefaultDirection applies to every scope, including empty scopes.
//
// Supply text after any whitespace processing required by the layout protocol.
// Markup callback positions are relative to the complete input, including at
// scope starts. Literal isolate controls do not continue across separators;
// the markup owner must supply any CSS continuation markup at each boundary.
//
// IgnoreParagraphSeparators(true) is incompatible with Analyze and returns an
// error. Other options retain their existing meaning. Invalid UTF-8, reader
// errors and oversized scopes return an error and no partial analysis.
// The reader is consumed through EOF on success. The caller retains the source
// text for shaping; Analysis exposes positions rather than copies of that text.
func Analyze(input io.Reader, markup OutOfLineBidiMarkup, opts ...Option) (*Analysis, error) {
	config := newScanner(nil, nil, opts...)
	if config.hasMode(optionIgnoreParSep) {
		return nil, fmt.Errorf("bidi: Analyze cannot ignore paragraph separators")
	}
	analysis := &Analysis{direction: directionFromBidiClass(config.initialOuterScrap(true), LeftToRight)}
	scanner := newScopeInput(input)
	for {
		scope, err := scanner.resolveNext(markup, opts...)
		if err == io.EOF {
			analysis.invalid = scanner.invalid
			return analysis, nil
		}
		if err != nil {
			return nil, err
		}
		analysis.scopes = append(analysis.scopes, scope)
		analysis.length = scope.to
	}
}

// Len returns the input length in bytes, including separators and controls.
func (a *Analysis) Len() uint64 { return a.length }

// ParagraphDirection returns the supplied base direction used for every scope:
// LeftToRight for level 0 or RightToLeft for level 1.
func (a *Analysis) ParagraphDirection() Direction { return a.direction }

// LogicalSegments yields resolved shaping intervals in input order. Positions
// are relative to the entire input, never to an internal scope. Separators,
// isolate controls and zero-length intervals are omitted, as with
// ResolvedLevels.LogicalSegments. Adjacent equal-direction segments need not
// be merged. The iterator supports reuse, independent traversal and early exit.
func (a *Analysis) LogicalSegments() iter.Seq[Segment] {
	return func(yield func(Segment) bool) {
		for _, scope := range a.scopes {
			for segment := range scope.levels.LogicalSegments() {
				segment.From += scope.from
				segment.To += scope.from
				if !yield(segment) {
					return
				}
			}
		}
	}
}

// Separator describes a terminating sequence, with its paragraph direction.
// From and To delimit a half-open UTF-8 byte interval in the complete input.
// A CRLF sequence occupies one interval. A separator is not shaping text and
// does not itself specify whether a client creates a layout line or paragraph.
type Separator struct {
	From, To uint64
	Dir      Direction
}

// Separators yields every terminating separator in input order, including
// consecutive and trailing separators. The iterator supports reuse, independent
// traversal and early exit and does not expose mutable resolution state.
func (a *Analysis) Separators() iter.Seq[Separator] {
	return func(yield func(Separator) bool) {
		for _, scope := range a.scopes {
			sep := scope.separator
			if sep.from < sep.to {
				if !yield(Separator{sep.from, sep.to, scope.levels.ParagraphDirection()}) {
					return
				}
			}
		}
	}
}
