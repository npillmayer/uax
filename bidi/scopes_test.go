package bidi

import (
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestScopeInputBoundaries(t *testing.T) {
	for _, tc := range []struct {
		text       string
		contents   []string
		ends       []uint64
		separators []scopeBoundary
	}{
		{"", nil, nil, nil},
		{"A\n\nB", []string{"A", "", "B"}, []uint64{2, 3, 4}, []scopeBoundary{{1, 2}, {2, 3}, {}}},
		{"\n", []string{""}, []uint64{1}, []scopeBoundary{{0, 1}}},
		{"A\r\n\rB\u2029", []string{"A", "", "B"}, []uint64{3, 4, 8}, []scopeBoundary{{1, 3}, {3, 4}, {5, 8}}},
		{"אב\ncd", []string{"אב", "cd"}, []uint64{5, 7}, []scopeBoundary{{4, 5}, {}}},
	} {
		t.Run(tc.text, func(t *testing.T) {
			input := newScopeInput(strings.NewReader(tc.text))
			var start uint64
			for i, want := range tc.contents {
				got, err := input.next()
				if err != nil {
					t.Fatal(err)
				}
				if string(got.text) != want || got.from != start || got.to != tc.ends[i] || got.separator != tc.separators[i] {
					t.Fatalf("scope %d: %+v", i, got)
				}
				start = got.to
			}
			for range 2 {
				if _, err := input.next(); err != io.EOF {
					t.Fatalf("expected EOF, got %v", err)
				}
			}
		})
	}
}

func TestScopesResolveIndependently(t *testing.T) {
	for _, dir := range []Direction{LeftToRight, RightToLeft} {
		for _, text := range []string{"אב\n123 - abc", "اب\n123", "(אב\nabc)", "a\u2067אב\ncd\u2069z", "\n\n", "a\r\n\nאב"} {
			t.Run(text+dir.String(), func(t *testing.T) {
				input := newScopeInput(strings.NewReader(text))
				for {
					scope, err := input.resolveNext(nil, DefaultDirection(dir))
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatal(err)
					}
					end := scope.to
					if scope.separator.to > scope.separator.from {
						end = scope.separator.from
					}
					want := ResolveParagraph(strings.NewReader(text[scope.from:end]), nil, DefaultDirection(dir))
					if !reflect.DeepEqual(scope.levels, want) {
						t.Fatalf("scope [%d,%d) inherited state", scope.from, scope.to)
					}
					if scope.levels.ParagraphDirection() != dir {
						t.Fatal("lost supplied direction")
					}
				}
			})
		}
	}
}

func TestScopeMarkupCoordinates(t *testing.T) {
	input := newScopeInput(strings.NewReader("x\naאבz"))
	var calls []uint64
	markup := func(at uint64) int { calls = append(calls, at); return map[uint64]int{3: MarkupRLI, 7: MarkupPDI}[at] }
	if _, err := input.resolveNext(markup); err != nil {
		t.Fatal(err)
	}
	scope, err := input.resolveNext(markup)
	if err != nil {
		t.Fatal(err)
	}
	want := ResolveParagraph(strings.NewReader("aאבz"), func(at uint64) int { return map[uint64]int{1: MarkupRLI, 5: MarkupPDI}[at] })
	if !reflect.DeepEqual(scope.levels, want) || !slices.Contains(calls, uint64(7)) {
		t.Fatalf("markup not translated: %v", calls)
	}
}

func TestResolveParagraphSeparatorCompatibility(t *testing.T) {
	for _, text := range []string{"A\n\nB", "A\r\nB", "A\u2029B"} {
		got := ResolveParagraph(strings.NewReader(text), nil)
		want := ResolveParagraph(strings.NewReader("A"), nil)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("legacy stop changed for %q", text)
		}
	}
	got := ResolveParagraph(strings.NewReader("a\nb"), nil, IgnoreParagraphSeparators(true))
	want := ResolveParagraph(strings.NewReader("a b"), nil)
	if !reflect.DeepEqual(got, want) {
		t.Fatal("legacy ignore option changed")
	}
}

type scopeErrorReader struct{}

func (scopeErrorReader) Read([]byte) (int, error) { return 0, errScopeRead }

var errScopeRead = errors.New("read failed")

func TestScopeInputErrors(t *testing.T) {
	input := newScopeInput(io.MultiReader(strings.NewReader("A\nB"), scopeErrorReader{}))
	if _, err := input.resolveNext(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := input.resolveNext(nil); !errors.Is(err, errScopeRead) {
		t.Fatalf("error lost: %v", err)
	}
	if _, err := newScopeInput(strings.NewReader("\xff")).next(); err == nil {
		t.Fatal("invalid UTF-8 accepted")
	}
}

func TestScopeStartMarkup(t *testing.T) {
	input := newScopeInput(strings.NewReader("  \n  "))
	markup := func(at uint64) int {
		switch at {
		case 0, 3:
			return MarkupRLI
		case 2, 5:
			return MarkupPDI
		}
		return 0
	}
	for range 2 {
		scope, err := input.resolveNext(markup)
		if err != nil {
			t.Fatal(err)
		}
		segments := slices.Collect(scope.levels.LogicalSegments())
		if len(segments) != 1 || segments[0].Dir != RightToLeft || segments[0].From != 0 || segments[0].To != 2 {
			t.Fatalf("start markup lost: %v", segments)
		}
	}
}

// A reader delivering one byte at a time forces CRLF and multibyte runes to
// cross read boundaries, independently of the scope scanner's own buffering.
type scopeByteReader struct{ io.Reader }

func (r scopeByteReader) Read(p []byte) (int, error) {
	if len(p) > 1 {
		p = p[:1]
	}
	return r.Reader.Read(p)
}
func TestScopeFragmentedInput(t *testing.T) {
	input := newScopeInput(scopeByteReader{strings.NewReader("אב\r\n\nB")})
	for i, want := range []string{"אב", "", "B"} {
		scope, err := input.next()
		if err != nil || string(scope.text) != want {
			t.Fatalf("scope %d: %+v, %v", i, scope, err)
		}
		if i == 0 && scope.separator != (scopeBoundary{4, 6}) {
			t.Fatal("CRLF split")
		}
	}
	if _, err := input.next(); err != io.EOF {
		t.Fatalf("expected EOF: %v", err)
	}
}
