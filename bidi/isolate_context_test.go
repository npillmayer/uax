package bidi

import (
	"slices"
	"strings"
	"testing"
)

// A nested isolate becomes a neutral in the enclosing sequence. N2 must use
// that sequence's embedding direction, including when its opener is at byte 0.
func TestIsolateRetainsEnclosingNeutralContext(t *testing.T) {
	for _, prefix := range []string{"", "\n\n"} {
		for _, literal := range []bool{false, true} {
			source, open, close := "ab 12 אב", uint64(0), uint64(5)
			var markup OutOfLineBidiMarkup
			if literal {
				source = "\u2066ab 12\u2069 אב"
				open = 3
				close = 8
			}
			text := prefix + source
			start := uint64(len(prefix))
			if !literal {
				markup = func(at uint64) int {
					if at == start {
						return MarkupLRI
					}
					if at == start+close {
						return MarkupPDI
					}
					return 0
				}
			}
			a, e := Analyze(strings.NewReader(text), markup, DefaultDirection(RightToLeft))
			if e != nil {
				t.Fatal(e)
			}
			outer := close
			if literal {
				outer += 3
			}
			want := []Segment{{LeftToRight, start + open, start + close}, {RightToLeft, start + outer, uint64(len(text))}}
			if got := slices.Collect(a.LogicalSegments()); !slices.Equal(got, want) {
				t.Fatalf("literal=%v prefix=%q: got %v, want %v", literal, prefix, got, want)
			}
			line, e := a.Line(start, uint64(len(text)))
			if e != nil {
				t.Fatal(e)
			}
			got := splitTestSegments(line)
			wantVisual := []Segment{want[1], want[0]}
			if !slices.Equal(got, wantVisual) {
				t.Fatal("outer gap moved across isolate", got, wantVisual)
			}
			if !slices.Equal(slices.Collect(a.LogicalSegments()), want) {
				t.Fatal("line changed analysis")
			}
		}
	}
}

func TestNestedIsolateNeutralContextUsesParentScope(t *testing.T) {
	// The immediate parent is RTL although the paragraph is LTR. Copying the
	// paragraph default into the child neutral would lose the inner space again.
	text := "x\u2067\u2066ab 12\u2069 אב\u2069z"
	a, e := Analyze(strings.NewReader(text), nil, DefaultDirection(LeftToRight))
	if e != nil {
		t.Fatal(e)
	}
	want := []Segment{{LeftToRight, 0, 1}, {LeftToRight, 7, 12}, {RightToLeft, 15, 20}, {LeftToRight, 23, 24}}
	if got := slices.Collect(a.LogicalSegments()); !slices.Equal(got, want) {
		t.Fatal(got, want)
	}
}
