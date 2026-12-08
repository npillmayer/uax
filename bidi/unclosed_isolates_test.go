package bidi

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	unicodebidi "golang.org/x/text/unicode/bidi"
)

// Derive coverage from source characters, not LogicalSegments: the original
// bug exposed the opener in both logical and visual output. Neither is an oracle.
func checkUnclosedIsolateCoverage(t *testing.T, text string, levels *ResolvedLevels, from, to uint64) []Segment {
	t.Helper()
	want := make([]bool, len(text))
	for at, r := range text {
		props, _ := unicodebidi.LookupRune(r)
		if (r >= '\u2066' && r <= '\u2069') || props.Class() == unicodebidi.B {
			continue
		}
		for i := uint64(at); i < uint64(at+utf8.RuneLen(r)); i++ {
			want[i] = i >= from && i < to
		}
	}
	check := func(view string, segments []Segment) {
		t.Helper()
		seen := make([]bool, len(text))
		for _, s := range segments {
			if s.From < from || s.From >= s.To || s.To > to || !utf8.ValidString(text[s.From:s.To]) {
				t.Fatalf("%s: invalid interval %v in [%d,%d)", view, s, from, to)
			}
			for i := s.From; i < s.To; i++ {
				if !want[i] || seen[i] {
					t.Fatalf("%s: control/separator or duplicate byte %d in %v, text %q", view, i, s, text)
				}
				seen[i] = true
			}
		}
		if !slices.Equal(seen, want) {
			t.Fatalf("%s: missing source bytes in %q", view, text[from:to])
		}
	}
	check("logical", slices.Collect(levels.LogicalSegments()))
	var visual []Segment
	for _, run := range levels.Clone().Reorder().Runs {
		var length uint64
		for s := range run.Segments(run.IsOpposite(LeftToRight)) {
			visual = append(visual, s)
			length += s.To - s.From
		}
		if int64(length) != run.Length || run.Length <= 0 {
			t.Fatalf("run length %d does not match visible segments (%d)", run.Length, length)
		}
	}
	check("visual", visual)
	return visual
}

func TestUnclosedIsolatesAtEOF(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		open       int
	}{
		{"RLI", "a\u2067\u05d0\u05d1", 1},
		{"LRI", "\u05d0\u05d1\u2066cd", 1},
		{"mixed content", "a\u2067\u05d0\u05d1 cd 12", 1},
		{"neutral and brackets", "a\u2067(\u05d0\u05d1) !", 1},
		{"nested open", "a\u2067\u05d0\u05d1\u2066cd", 2},
		{"closed inner", "a\u2067\u05d0\u05d1\u2066cd\u2069\u05d2\u05d3", 1},
		{"closed sibling", "a\u2067\u05d0\u05d1\u2069b\u2066cd", 1},
		{"empty LRI", "\u2066", 1},
		{"empty RLI", "\u2067", 1},
		{"nested empty", "\u2067\u2066", 2},
		{"trailing empty", "a\u2067\u05d0\u05d1  \u2066", 2},
	} {
		for _, dir := range []Direction{LeftToRight, RightToLeft} {
			t.Run(fmt.Sprintf("%s/%s", tc.name, dir), func(t *testing.T) {
				levels := ResolveParagraph(strings.NewReader(tc.text), nil, DefaultDirection(dir))
				visual := checkUnclosedIsolateCoverage(t, tc.text, levels, 0, uint64(len(tc.text)))
				// Closing every open isolate at EOF must give the same visible
				// intervals/directions without shifting any original source bytes.
				closed := tc.text + strings.Repeat("\u2069", tc.open)
				reference := ResolveParagraph(strings.NewReader(closed), nil, DefaultDirection(dir))
				if !slices.Equal(slices.Collect(levels.LogicalSegments()), slices.Collect(reference.LogicalSegments())) ||
					!slices.Equal(visual, splitTestSegments(reference.Clone())) {
					t.Fatal("implicit closure differs from explicit closure at EOF")
				}
				// Synthetic closing markers must also support every rune-boundary
				// split, including rebasing a suffix within a nested isolate.
				for at := range tc.text {
					left, right := levels.Clone().Split(uint64(at), true)
					checkUnclosedIsolateCoverage(t, tc.text, left, 0, uint64(at))
					checkUnclosedIsolateCoverage(t, tc.text[at:], right, 0, uint64(len(tc.text)-at))
				}
			})
		}
	}
}

func TestUnclosedIsolatesAtScopeBoundary(t *testing.T) {
	const prefix, body, tail = "x\n", "a\u2067\u05d0\u05d1\u2066cd", "Z"
	for _, separator := range []string{"\n", "\r\n", "\u2029"} {
		for _, dir := range []Direction{LeftToRight, RightToLeft} {
			t.Run(fmt.Sprintf("%q/%s", separator, dir), func(t *testing.T) {
				text := prefix + body + separator + separator + tail
				a, err := Analyze(strings.NewReader(text), nil, DefaultDirection(dir))
				if err != nil {
					t.Fatal(err)
				}
				before := slices.Collect(a.LogicalSegments())
				from, end := uint64(len(prefix)), uint64(len(prefix+body))
				want := []Segment{{LeftToRight, from, from + 1}, {RightToLeft, from + 4, from + 8}, {LeftToRight, from + 11, end}}
				for range 2 {
					for _, to := range []uint64{end, end + uint64(len(separator))} {
						line, err := a.Line(from, to)
						if err != nil {
							t.Fatal(err)
						}
						checkUnclosedIsolateCoverage(t, text, line, from, to)
						if !slices.Equal(slices.Collect(line.LogicalSegments()), want) {
							t.Fatalf("original-input coordinates/directions changed: %v", slices.Collect(line.LogicalSegments()))
						}
					}
					blankFrom := end + uint64(len(separator))
					blankTo := blankFrom + uint64(len(separator))
					for _, span := range [][2]uint64{{blankFrom, blankTo}, {blankTo, uint64(len(text))}} {
						line, err := a.Line(span[0], span[1])
						if err != nil {
							t.Fatal(err)
						}
						checkUnclosedIsolateCoverage(t, text, line, span[0], span[1])
						if line.ParagraphDirection() != dir {
							t.Fatal("isolate direction escaped into following scope")
						}
					}
				}
				if !slices.Equal(before, slices.Collect(a.LogicalSegments())) {
					t.Fatal("line extraction modified the analysis")
				}
			})
		}
	}
}

func TestUnclosedIsolatesWithL1(t *testing.T) {
	for _, text := range []string{
		"x\na\u2067\u05d0\u05d1\u2066cd  ef",
		"x\na\u2067\u05d0\u05d1  \u2066",
	} {
		t.Run(text, func(t *testing.T) {
			a, err := Analyze(strings.NewReader(text), nil)
			if err != nil {
				t.Fatal(err)
			}
			end := uint64(len(text))
			want := "a\u05d1\u05d0  "
			if strings.HasSuffix(text, "ef") {
				end -= 2
				want = "acd\u05d1\u05d0  "
			}
			line, err := a.Line(2, end)
			if err != nil {
				t.Fatal(err)
			}
			resetFrom := uint64(strings.Index(text, "  "))
			if err := line.ApplyL1(resetFrom, end); err != nil {
				t.Fatal(err)
			}
			_, rebased := line.Split(2, true)
			checkUnclosedIsolateCoverage(t, text[2:end], rebased, 0, end-2)
			if got := l1Visual(text[2:end], rebased.Reorder()); got != want {
				t.Fatalf("L1 visual=%q, want %q", got, want)
			}
		})
	}
}

func TestUnclosedIsolateMarkup(t *testing.T) {
	const text = "a\u05d0\u05d1cd"
	for _, at := range []uint64{0, 1} {
		for _, dir := range []Direction{LeftToRight, RightToLeft} {
			t.Run(fmt.Sprintf("at=%d/%s", at, dir), func(t *testing.T) {
				var reference *ResolvedLevels
				for _, close := range []bool{true, false} {
					markup := func(pos uint64) int {
						if pos == at {
							return MarkupRLI
						}
						if close && pos == uint64(len(text)) {
							return MarkupPDI
						}
						return 0
					}
					a, err := Analyze(strings.NewReader(text), markup, DefaultDirection(dir))
					if err != nil {
						t.Fatal(err)
					}
					line, err := a.Line(0, uint64(len(text)))
					if err != nil {
						t.Fatal(err)
					}
					visual := checkUnclosedIsolateCoverage(t, text, line, 0, uint64(len(text)))
					if close {
						reference = line
					} else if !slices.Equal(visual, splitTestSegments(reference.Clone())) {
						t.Fatal("unclosed markup differs from explicit closing markup")
					}
				}
			})
		}
	}
}
