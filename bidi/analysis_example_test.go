package bidi_test

import (
	"fmt"
	"github.com/npillmayer/uax/bidi"
	"strings"
)

func ExampleAnalyze() {
	text := "A\n\nB"
	analysis, err := bidi.Analyze(strings.NewReader(text), nil)
	if err != nil {
		panic(err)
	}
	for segment := range analysis.LogicalSegments() {
		fmt.Printf("text [%d:%d] %q\n", segment.From, segment.To, text[segment.From:segment.To])
	}
	for separator := range analysis.Separators() {
		fmt.Printf("separator [%d:%d] %q\n", separator.From, separator.To, text[separator.From:separator.To])
	}
	// Output:
	// text [0:1] "A"
	// text [3:4] "B"
	// separator [1:2] "\n"
	// separator [2:3] "\n"
}
