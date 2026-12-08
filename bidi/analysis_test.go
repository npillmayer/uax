package bidi

import (
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestAnalysisCoordinates(t *testing.T) {
	for _, tc := range []struct {
		text       string
		segments   []Segment
		separators []Separator
	}{
		{"", nil, nil},
		{"A\n\nB", []Segment{{LeftToRight, 0, 1}, {LeftToRight, 3, 4}}, []Separator{{1, 2, LeftToRight}, {2, 3, LeftToRight}}},
		{"אב\r\n\ncd\u2029", []Segment{{RightToLeft, 0, 4}, {LeftToRight, 7, 9}}, []Separator{{4, 6, LeftToRight}, {6, 7, LeftToRight}, {9, 12, LeftToRight}}},
		{"\n\n", nil, []Separator{{0, 1, LeftToRight}, {1, 2, LeftToRight}}},
		{"x\n\u2067אב\u2069z", []Segment{{LeftToRight, 0, 1}, {RightToLeft, 5, 9}, {LeftToRight, 12, 13}}, []Separator{{1, 2, LeftToRight}}},
	} {
		t.Run(tc.text, func(t *testing.T) {
			a, err := Analyze(strings.NewReader(tc.text), nil)
			if err != nil {
				t.Fatal(err)
			}
			if a.Len() != uint64(len(tc.text)) {
				t.Fatalf("length=%d", a.Len())
			}
			for range 2 {
				if got := slices.Collect(a.LogicalSegments()); !slices.Equal(got, tc.segments) {
					t.Fatalf("segments=%v, want %v", got, tc.segments)
				}
				if got := slices.Collect(a.Separators()); !slices.Equal(got, tc.separators) {
					t.Fatalf("separators=%v, want %v", got, tc.separators)
				}
			}
		})
	}
}

func TestAnalysisDirectionAndMarkup(t *testing.T) {
	a, err := Analyze(strings.NewReader("  \n  "), func(at uint64) int {
		switch at {
		case 0, 3:
			return MarkupLRI
		case 2, 5:
			return MarkupPDI
		}
		return 0
	}, DefaultDirection(RightToLeft))
	if err != nil {
		t.Fatal(err)
	}
	if a.ParagraphDirection() != RightToLeft {
		t.Fatal("wrong base direction")
	}
	if got := slices.Collect(a.LogicalSegments()); !slices.Equal(got, []Segment{{LeftToRight, 0, 2}, {LeftToRight, 3, 5}}) {
		t.Fatalf("markup coordinates: %v", got)
	}
	if got := slices.Collect(a.Separators()); !slices.Equal(got, []Separator{{2, 3, RightToLeft}}) {
		t.Fatalf("separator direction: %v", got)
	}
	empty, err := Analyze(strings.NewReader(""), nil, DefaultDirection(RightToLeft))
	if err != nil || empty.ParagraphDirection() != RightToLeft {
		t.Fatal("empty analysis lost direction")
	}
	var zero Analysis
	if zero.Len() != 0 || zero.ParagraphDirection() != LeftToRight || len(slices.Collect(zero.LogicalSegments())) != 0 || len(slices.Collect(zero.Separators())) != 0 {
		t.Fatal("invalid zero value")
	}
}

func TestAnalysisIndependentIteration(t *testing.T) {
	a, err := Analyze(strings.NewReader("a\nאב\ncd"), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := slices.Collect(a.LogicalSegments())
	separators := slices.Collect(a.Separators())
	snapshot := make([]*ResolvedLevels, len(a.scopes))
	for i, s := range a.scopes {
		snapshot[i] = s.levels.Clone()
	}
	for range a.LogicalSegments() {
		break
	}
	for range a.Separators() {
		break
	}
	for range a.LogicalSegments() {
		if !slices.Equal(slices.Collect(a.LogicalSegments()), want) || !slices.Equal(slices.Collect(a.Separators()), separators) {
			t.Fatal("nested iterator changed output")
		}
	}
	for range a.Separators() {
		if !slices.Equal(slices.Collect(a.Separators()), separators) {
			t.Fatal("nested separators changed output")
		}
	}
	for i, s := range a.scopes {
		if !reflect.DeepEqual(s.levels, snapshot[i]) {
			t.Fatal("iterator modified levels")
		}
	}
}

func TestAnalysisErrors(t *testing.T) {
	for _, text := range []string{"\xff", "a\n\xff", "a\n\xe2"} {
		if a, err := Analyze(strings.NewReader(text), nil); err == nil || a != nil {
			t.Fatalf("invalid input returned partial analysis: %q", text)
		}
	}
	if a, err := Analyze(io.MultiReader(strings.NewReader("a\nb"), scopeErrorReader{}), nil); !errors.Is(err, errScopeRead) || a != nil {
		t.Fatalf("reader error: %v", err)
	}
	if a, err := Analyze(strings.NewReader("a\nb"), nil, IgnoreParagraphSeparators(true)); err == nil || a != nil {
		t.Fatal("accepted ignored boundaries")
	}
	if _, err := Analyze(strings.NewReader("a\nb"), nil, IgnoreParagraphSeparators(false)); err != nil {
		t.Fatal(err)
	}
}
