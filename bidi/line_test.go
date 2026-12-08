package bidi

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestAnalysisLineContract(t *testing.T) {
	a, err := Analyze(strings.NewReader("A\n\nB"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		from, to uint64
		want     []Segment
	}{
		{0, 2, []Segment{{LeftToRight, 0, 1}}}, {2, 3, nil}, {3, 4, []Segment{{LeftToRight, 3, 4}}}, {0, 1, []Segment{{LeftToRight, 0, 1}}}, {4, 4, nil}, {2, 2, nil},
	} {
		line, err := a.Line(tc.from, tc.to)
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Collect(line.LogicalSegments()); !slices.Equal(got, tc.want) {
			t.Fatalf("[%d,%d): %v", tc.from, tc.to, got)
		}
		if err := line.ApplyL1(tc.to, tc.to); err != nil {
			t.Fatal(err)
		}
		var visual []Segment
		for _, run := range line.Reorder().Runs {
			for s := range run.Segments(false) {
				visual = append(visual, s)
			}
		}
		if !slices.Equal(visual, tc.want) {
			t.Fatalf("separator leaked into output: %v", visual)
		}
	}
	for _, span := range [][2]uint64{{0, 3}, {1, 4}, {2, 4}} {
		line, err := a.Line(span[0], span[1])
		var boundary *ScopeBoundaryError
		if line != nil || !errors.As(err, &boundary) {
			t.Fatalf("crossing accepted: %v", err)
		}
		want := uint64(2)
		if span[0] == 2 {
			want = 3
		}
		if boundary.Boundary != want {
			t.Fatalf("wrong boundary: %+v", boundary)
		}
	}
}

func TestAnalysisLineValidation(t *testing.T) {
	a, err := Analyze(strings.NewReader("אב\r\nB"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, span := range [][2]uint64{{1, 4}, {0, 3}, {5, 5}, {0, 5}, {5, 6}, {4, 3}, {0, 8}, {8, 8}, {0, ^uint64(0)}} {
		if line, err := a.Line(span[0], span[1]); err == nil || line != nil {
			t.Fatalf("accepted %v", span)
		}
	}
	for _, span := range [][2]uint64{{0, 4}, {0, 6}, {4, 6}, {6, 7}, {7, 7}} {
		if _, err := a.Line(span[0], span[1]); err != nil {
			t.Fatalf("%v: %v", span, err)
		}
	}
	var empty Analysis
	line, err := empty.Line(0, 0)
	if err != nil || line.ParagraphDirection() != LeftToRight {
		t.Fatal("zero analysis")
	}
	a, err = Analyze(strings.NewReader("\n"), nil, DefaultDirection(RightToLeft))
	if err != nil {
		t.Fatal(err)
	}
	line, err = a.Line(1, 1)
	if err != nil || line.ParagraphDirection() != RightToLeft {
		t.Fatal("EOF direction")
	}
}

func TestAnalysisLineIndependenceAndL1(t *testing.T) {
	const text = "x\na\u2067אב\u2066cd  ef\u2069גד\u2069z\n"
	a, err := Analyze(strings.NewReader(text), nil)
	if err != nil {
		t.Fatal(err)
	}
	baseline := slices.Collect(a.LogicalSegments())
	end := uint64(strings.Index(text, "ef"))
	line, err := a.Line(2, end)
	if err != nil {
		t.Fatal(err)
	}
	sibling, err := a.Line(2, end)
	if err != nil {
		t.Fatal(err)
	}
	before := sibling.Clone()
	if err := line.ApplyL1(end-2, end); err != nil {
		t.Fatal(err)
	}
	if got := l1Visual(text, line.Reorder()); got != "acdבא  " {
		t.Fatalf("visual=%q", got)
	}
	if !reflect.DeepEqual(sibling, before) || !slices.Equal(baseline, slices.Collect(a.LogicalSegments())) {
		t.Fatal("shared mutation")
	}
	again, err := a.Line(2, end)
	if err != nil || !reflect.DeepEqual(again, before) {
		t.Fatal("re-extraction changed")
	}
	// Include and reset the final separator; it remains absent from shaping.
	last, err := a.Line(end, uint64(len(text)))
	if err != nil {
		t.Fatal(err)
	}
	if err := last.ApplyL1(uint64(len(text)-1), uint64(len(text))); err != nil {
		t.Fatal(err)
	}
	for s := range last.LogicalSegments() {
		if s.To > uint64(len(text)-1) {
			t.Fatal("separator became shaping text")
		}
	}
	_ = last.Reorder()
}

func TestAnalysisLineLargeInputOffset(t *testing.T) {
	// Model a small scope after a large preceding input without allocating 4 GiB.
	offset := uint64(1<<32) + 10
	levels := ResolveParagraph(strings.NewReader("אב  "), nil, DefaultDirection(RightToLeft))
	a := Analysis{length: offset + 7, direction: RightToLeft, scopes: []resolvedScope{{from: offset, to: offset + 7, separator: scopeBoundary{offset + 6, offset + 7}, levels: levels}}}
	line, err := a.Line(offset, offset+7)
	if err != nil {
		t.Fatal(err)
	}
	if err := line.ApplyL1(offset+4, offset+7); err != nil {
		t.Fatal(err)
	}
	for s := range line.LogicalSegments() {
		if s.From < offset || s.To > offset+6 {
			t.Fatalf("truncated offset: %v", s)
		}
	}
	left, right := line.Split(offset+4, false)
	for _, part := range []*ResolvedLevels{left, right} {
		for _, run := range part.Reorder().Runs {
			for s := range run.Segments(false) {
				if s.From < offset {
					t.Fatal("reordering truncated offset")
				}
			}
		}
	}
}
