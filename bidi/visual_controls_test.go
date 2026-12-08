package bidi

import (
	"strings"
	"testing"
)

func TestVisualRunsOmitIsolateControls(t *testing.T) {
	for _, text := range []string{
		"\u2067\u2069",
		"a\u2067אב\u2066cd\u2069גד\u2069z",
		"a\u2067אב  \u2069",
	} {
		for _, direction := range []Direction{LeftToRight, RightToLeft} {
			a, err := Analyze(strings.NewReader(text), nil, DefaultDirection(direction))
			if err != nil {
				t.Fatal(err)
			}
			line, err := a.Line(0, uint64(len(text)))
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(text, "  \u2069") {
				if err := line.ApplyL1(uint64(len(text)-5), uint64(len(text))); err != nil {
					t.Fatal(err)
				}
			}
			seen := make([]bool, len(text))
			for _, run := range line.Reorder().Runs {
				var length uint64
				for s := range run.Segments(run.IsOpposite(LeftToRight)) {
					if s.From >= s.To || s.To > uint64(len(text)) || strings.ContainsAny(text[s.From:s.To], "\u2066\u2067\u2069") {
						t.Fatalf("visual control or invalid interval: %v in %q", s, text)
					}
					length += s.To - s.From
					for i := s.From; i < s.To; i++ {
						if seen[i] {
							t.Fatalf("source byte %d emitted twice", i)
						}
						seen[i] = true
					}
				}
				if int64(length) != run.Length {
					t.Fatal("run length includes omitted controls")
				}
			}
			for s := range a.LogicalSegments() {
				for i := s.From; i < s.To; i++ {
					if !seen[i] {
						t.Fatalf("shaping byte %d omitted", i)
					}
				}
			}
		}
	}
}
