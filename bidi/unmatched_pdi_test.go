package bidi

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	unicodebidi "golang.org/x/text/unicode/bidi"
)

func TestUnmatchedPDIAfterScopeBoundary(t *testing.T) {
	// The PDI cannot close an isolate from the preceding scope. The original
	// defect silently omitted "12 ef gh", beyond the parser's lookahead.
	for _, separator := range []string{"\n", "\r\n", "\u2029"} {
		for _, dir := range []Direction{LeftToRight, RightToLeft} {
			t.Run(fmt.Sprintf("%q/%s", separator, dir), func(t *testing.T) {
				prefix := "\u2067אב" + separator
				text := prefix + "cd\u2069א 12 ef gh"
				a, err := Analyze(strings.NewReader(text), nil, DefaultDirection(dir))
				if err != nil {
					t.Fatal(err)
				}
				before := slices.Collect(a.LogicalSegments())
				var logical []Segment
				from, end := uint64(len(prefix)), uint64(len(text))
				for _, span := range [][2]uint64{{0, from}, {from, end}} {
					line, err := a.Line(span[0], span[1])
					if err != nil {
						t.Fatal(err)
					}
					checkUnclosedIsolateCoverage(t, text, line, span[0], span[1])
					logical = append(logical, slices.Collect(line.LogicalSegments())...)
					if line.ParagraphDirection() != dir {
						t.Fatal("isolate changed the scope's paragraph direction")
					}
					if span[0] == from {
						want := "cd12 א ef gh"
						if dir == RightToLeft {
							want = "ef gh 12 אcd"
						}
						if got := l1Visual(text, line.Reorder()); got != want {
							t.Fatalf("visual=%q, want %q", got, want)
						}
					}
				}
				if !slices.Equal(logical, before) {
					t.Fatal("analysis and extracted lines disagree")
				}
				// Check each visible byte's direction independently of both APIs.
				for _, s := range before {
					for at := s.From; at < s.To; at++ {
						want := LeftToRight
						if at < from || (at >= from+5 && at < from+8) || (dir == RightToLeft && at == from+10) {
							want = RightToLeft
						}
						if s.Dir != want {
							t.Fatalf("byte %d: direction %s, want %s", at, s.Dir, want)
						}
					}
				}
				// Extract wrapped suffixes with complete-input coordinates. This
				// also exercises cuts immediately before/after the control.
				for at := range text[len(prefix):] {
					start := from + uint64(at)
					line, err := a.Line(start, end)
					if err != nil {
						t.Fatal(err)
					}
					checkUnclosedIsolateCoverage(t, text, line, start, end)
				}
				if !slices.Equal(before, slices.Collect(a.LogicalSegments())) {
					t.Fatal("line extraction modified the analysis")
				}
			})
		}
	}
}

func TestUnmatchedPDIParagraph(t *testing.T) {
	for _, text := range []string{
		"\u2069",
		"\u2069\u2069",
		"\u2069abc אב 12 ef gh",
		"abc\u2069א 12 ef gh",
		"abc אב\u2069",
		"a\u2069\u2069א 12 ef gh",
		"a(\u2069אב) 12 ef gh",
		"a\u2069\u2067אב\u2066cd\u2069ה\u2069z 12 ef gh",
		"\u2067אב\u2069\u2069cd א 12 ef gh",
	} {
		for _, dir := range []Direction{LeftToRight, RightToLeft} {
			t.Run(fmt.Sprintf("%q/%s", text, dir), func(t *testing.T) {
				levels := ResolveParagraph(strings.NewReader(text), nil, DefaultDirection(dir))
				before := slices.Collect(levels.LogicalSegments())
				checkUnclosedIsolateCoverage(t, text, levels, 0, uint64(len(text)))
				for at := range text {
					left, right := levels.Clone().Split(uint64(at), true)
					checkUnclosedIsolateCoverage(t, text, left, 0, uint64(at))
					checkUnclosedIsolateCoverage(t, text[at:], right, 0, uint64(len(text)-at))
				}
				if !slices.Equal(before, slices.Collect(levels.LogicalSegments())) {
					t.Fatal("splitting/reordering a clone modified the original")
				}
			})
		}
	}
}

func TestUnmatchedPDIIsNeutral(t *testing.T) {
	// X6a leaves unmatched PDI in the current scope; W1 and N1/N2 treat it
	// as neutral. U+FFFC has class ON and the same UTF-8 length, so replacing
	// only the unmatched controls gives a direction oracle at unchanged offsets.
	for _, text := range []string{
		"א\u2069\u0301a 12 ef gh",
		"a\u2069\u0301א 12 ef gh",
		"ا\u206912 + 34 abc",
		"א 1\u2069+2 abc",
		"a (א\u2069ב) 12 ef gh",
	} {
		for _, dir := range []Direction{LeftToRight, RightToLeft} {
			t.Run(fmt.Sprintf("%q/%s", text, dir), func(t *testing.T) {
				levels := ResolveParagraph(strings.NewReader(text), nil, DefaultDirection(dir))
				checkUnclosedIsolateCoverage(t, text, levels, 0, uint64(len(text)))
				reference := ResolveParagraph(strings.NewReader(strings.ReplaceAll(text, "\u2069", "\ufffc")), nil, DefaultDirection(dir))
				want := make([]Direction, len(text))
				for s := range reference.LogicalSegments() {
					for at := s.From; at < s.To; at++ {
						want[at] = s.Dir
					}
				}
				for s := range levels.LogicalSegments() {
					for at := s.From; at < s.To; at++ {
						if s.Dir != want[at] {
							t.Fatalf("byte %d: direction %s, neutral reference %s", at, s.Dir, want[at])
						}
					}
				}
			})
		}
	}
}

func TestUnmatchedPDIKeepsScannerRoot(t *testing.T) {
	sc := newScanner(strings.NewReader("a\u2069(אב) 12 ef gh\u2069"), nil)
	pipe := make(chan scrap)
	go sc.Scan(pipe)
	for s := range pipe {
		if s.bidiclz == unicodebidi.PDI {
			t.Error("unmatched PDI posted as an IRS terminator")
		}
	}
	if len(sc.IRSStack) != 1 || sc.bd16 != sc.IRS[0] || len(sc.ctxstack) != 0 {
		t.Fatal("unmatched PDI popped or replaced the root context")
	}
}

func TestUnmatchedPDIMarkup(t *testing.T) {
	const text = "x\ncdאב 12 ef gh"
	for _, at := range []uint64{2, 4} {
		for _, code := range []int{MarkupPDI, MarkupPDILRI, MarkupPDIRLI} {
			for _, dir := range []Direction{LeftToRight, RightToLeft} {
				t.Run(fmt.Sprintf("at=%d/code=%d/%s", at, code, dir), func(t *testing.T) {
					markup := func(pos uint64) int {
						if pos == at {
							return code
						}
						if pos == uint64(len(text)) && code != MarkupPDI {
							return MarkupPDI
						}
						return 0
					}
					a, err := Analyze(strings.NewReader(text), markup, DefaultDirection(dir))
					if err != nil {
						t.Fatal(err)
					}
					line, err := a.Line(2, uint64(len(text)))
					if err != nil {
						t.Fatal(err)
					}
					checkUnclosedIsolateCoverage(t, text, line, 2, uint64(len(text)))
					want := "cd12 בא ef gh"
					if dir == RightToLeft || code == MarkupPDIRLI {
						want = "ef gh 12 באcd"
					}
					if code == MarkupPDILRI {
						want = "cd12 בא ef gh"
						if at == 4 && dir == RightToLeft {
							want = "12 בא ef ghcd"
						}
					} else if code == MarkupPDIRLI && at == 4 && dir == LeftToRight {
						want = "cdef gh 12 בא"
					}
					if got := l1Visual(text, line.Reorder()); got != want {
						t.Fatalf("markup visual=%q, want %q", got, want)
					}
				})
			}
		}
	}
}

func TestUnmatchedPDIWithL1(t *testing.T) {
	const text = "x\nabc אב \u2069  "
	for _, dir := range []Direction{LeftToRight, RightToLeft} {
		t.Run(dir.String(), func(t *testing.T) {
			a, err := Analyze(strings.NewReader(text), nil, DefaultDirection(dir))
			if err != nil {
				t.Fatal(err)
			}
			line, err := a.Line(2, uint64(len(text)))
			if err != nil {
				t.Fatal(err)
			}
			if err := line.ApplyL1(10, uint64(len(text))); err != nil {
				t.Fatal(err)
			}
			_, rebased := line.Split(2, true)
			checkUnclosedIsolateCoverage(t, text[2:], rebased, 0, uint64(len(text)-2))
			want := "abc בא   "
			if dir == RightToLeft {
				want = "   בא abc"
			}
			if got := l1Visual(text[2:], rebased.Reorder()); got != want {
				t.Fatalf("L1 visual=%q, want %q", got, want)
			}
		})
	}
}
