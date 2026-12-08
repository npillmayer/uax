package bidi_test

import (
	"fmt"
	"github.com/npillmayer/uax/bidi"
	"strings"
)

func ExampleAnalysis_Line() {
	text := "Go אבג  דה\n\nB"
	analysis, err := bidi.Analyze(strings.NewReader(text), nil)
	if err != nil {
		panic(err)
	}
	// A line breaker selected these intervals, including a soft wrap at 11.
	// The client identified each L1 interval using original character classes.
	lines := []struct{ from, to, resetFrom uint64 }{
		{0, 11, 9}, {11, 16, 15}, {16, 17, 16}, {17, 18, 18},
	}
	var paragraphLines []*bidi.Ordering
	for _, span := range lines {
		line, err := analysis.Line(span.from, span.to)
		if err != nil {
			panic(err)
		}
		if err := line.ApplyL1(span.resetFrom, span.to); err != nil {
			panic(err)
		}
		order := line.Reorder()
		// Retain the empty line as well. Layout supplies its metrics and combines
		// all four line boxes into one vlist for the document paragraph.
		paragraphLines = append(paragraphLines, order)
		fmt.Printf("[%d:%d] %d runs\n", span.from, span.to, len(order.Runs))
	}
	fmt.Printf("one layout paragraph: %d lines\n", len(paragraphLines))
	// Output:
	// [0:11] 3 runs
	// [11:16] 1 runs
	// [16:17] 0 runs
	// [17:18] 1 runs
	// one layout paragraph: 4 lines
}
