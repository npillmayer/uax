package bidi

import (
	"fmt"
	"sort"

	unicodebidi "golang.org/x/text/unicode/bidi"
)

// ScopeBoundaryError reports a line request crossing a bidi scope boundary.
// Boundary is the first crossed input-relative byte position.
type ScopeBoundaryError struct{ From, To, Boundary uint64 }

func (e *ScopeBoundaryError) Error() string {
	return fmt.Sprintf("bidi: line [%d,%d) crosses scope boundary at %d", e.From, e.To, e.Boundary)
}

// Line returns independent resolved levels for [from, to), using byte offsets
// into the original input. It never mutates the analysis. It rejects reversed
// or out-of-range intervals, UTF-8 interiors, CRLF interiors and requests that
// cross a scope boundary (with *ScopeBoundaryError).
//
// A line may include its terminating separator or omit it. Retained separators
// have paragraph direction but do not appear in LogicalSegments or visual runs.
// Empty lines are valid, including at EOF. At shared scope boundaries an empty
// line belongs to the following scope. No L1 reset is applied automatically:
// call ApplyL1 using original-input offsets, then Reorder. Clone, Split and
// reordering of the returned levels do not affect other extracted lines.
func (a *Analysis) Line(from, to uint64) (*ResolvedLevels, error) {
	if from > to || to > a.length {
		return nil, fmt.Errorf("bidi: invalid line [%d,%d) for input length %d", from, to, a.length)
	}
	for _, at := range []uint64{from, to} {
		i := sort.Search(len(a.invalid), func(i int) bool { return a.invalid[i] >= at })
		if i < len(a.invalid) && a.invalid[i] == at {
			return nil, fmt.Errorf("bidi: line endpoint %d splits a UTF-8 character or CRLF", at)
		}
	}
	dir := a.direction
	i := sort.Search(len(a.scopes), func(i int) bool { return a.scopes[i].to > from })
	if i == len(a.scopes) && i > 0 {
		i--
	}
	if len(a.scopes) > 0 {
		dir = a.scopes[i].levels.ParagraphDirection()
	}
	opening, base := unicodebidi.LRI, unicodebidi.L
	if dir == RightToLeft {
		opening, base = unicodebidi.RLI, unicodebidi.R
	}
	result := &ResolvedLevels{embedding: dir}
	result.scraps = append(result.scraps, scrap{bidiclz: opening, l: charpos(from), r: charpos(from)})
	if from < to {
		scope := a.scopes[i]
		if to > scope.to {
			return nil, &ScopeBoundaryError{from, to, scope.to}
		}
		end := scope.to
		if scope.separator.from < scope.separator.to {
			end = scope.separator.from
		}
		if from < end {
			levels := scope.levels.Clone()
			_, tail := levels.Split(from-scope.from, false)
			contentEnd := to
			if contentEnd > end {
				contentEnd = end
			}
			body, _ := tail.Split(contentEnd-scope.from, false)
			content := paragraphContents(body.scraps)
			shiftLinePositions(content, charpos(scope.from))
			result.scraps = append(result.scraps, content...)
		}
		if to > end {
			separatorStart := from
			if separatorStart < end {
				separatorStart = end
			}
			result.scraps = append(result.scraps, scrap{bidiclz: base, l: charpos(separatorStart), r: charpos(to), separator: true})
		}
	}
	result.scraps = append(result.scraps, scrap{bidiclz: unicodebidi.PDI, l: charpos(to), r: charpos(to)})
	return result, nil
}

func shiftLinePositions(scraps []scrap, offset charpos) {
	for i := range scraps {
		s := &scraps[i]
		s.l += offset
		s.r += offset
		s.context.matchPos += offset
		for _, child := range s.children {
			shiftLinePositions(child, offset)
		}
	}
}
