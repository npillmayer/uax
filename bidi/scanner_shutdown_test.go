package bidi

import (
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/npillmayer/schuko/tracing"
)

// Delay the first scanner's final trace without delaying later scopes. Tests
// can observe whether EOF/resolution incorrectly overtakes that trace call.
type scannerShutdownTrace struct {
	tracing.Trace
	entered, release chan struct{}
	blocked          atomic.Bool
}

func (s *scannerShutdownTrace) Select(string) tracing.Trace { return s }

func (s *scannerShutdownTrace) Infof(message string, _ ...interface{}) {
	if message == "stopped bidi scanner" && s.blocked.CompareAndSwap(false, true) {
		close(s.entered)
		<-s.release
	}
}

func installScannerShutdownTrace(t *testing.T) *scannerShutdownTrace {
	t.Helper()
	trace := &scannerShutdownTrace{
		Trace:   tracing.Select("uax.bidi"),
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	tracing.SetTraceSelector(trace)
	t.Cleanup(func() { tracing.SetTraceSelector(nil) })
	return trace
}

func TestScannerEOFWaitsForFinalTrace(t *testing.T) {
	for _, text := range []string{"", "\n", "abc", "a\u2067\u05d0\u05d1"} {
		t.Run(text, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				trace := installScannerShutdownTrace(t)
				pipe := make(chan scrap)
				eof, done := make(chan struct{}), make(chan struct{})
				count := 0
				go newScanner(strings.NewReader(text), nil).Scan(pipe)
				go func() {
					for s := range pipe {
						if s.bidiclz == cNULL {
							count++
							if count == 1 {
								close(eof)
							}
						}
					}
					close(done)
				}()
				<-trace.entered
				synctest.Wait()
				select {
				case <-eof:
					t.Error("scanner signaled EOF before its final trace completed")
				default:
				}
				close(trace.release)
				<-done
				if count != 1 {
					t.Errorf("scanner sent %d EOF scraps, want one", count)
				}
			})
		})
	}
}

func TestResolutionWaitsForFinalTrace(t *testing.T) {
	for _, tc := range []struct {
		name    string
		resolve func() error
		wantErr error
	}{
		{"ResolveParagraph", func() error {
			ResolveParagraph(strings.NewReader("abc"), nil)
			return nil
		}, nil},
		{"Analyze", func() error {
			_, err := Analyze(strings.NewReader("abc\n\u05d0\u05d1"), nil)
			return err
		}, nil},
		{"Analyze error after completed scope", func() error {
			_, err := Analyze(io.MultiReader(strings.NewReader("a\nb"), scopeErrorReader{}), nil)
			return err
		}, errScopeRead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				trace := installScannerShutdownTrace(t)
				done := make(chan struct{})
				var err error
				go func() {
					err = tc.resolve()
					close(done)
				}()
				<-trace.entered
				synctest.Wait()
				select {
				case <-done:
					t.Error("resolution returned while the scanner was still tracing")
				default:
				}
				close(trace.release)
				<-done
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("resolution error=%v, want %v", err, tc.wantErr)
				}
			})
		})
	}
}

func TestResolutionStopsScanner(t *testing.T) {
	for _, text := range []string{"", "\n", "\r\n", "abc", "a\u2069b", "a\u2069b \u05d0\u05d1 c"} {
		t.Run(text, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, err := newParser(newScanner(strings.NewReader(text), nil))
				if err != nil {
					t.Fatal(err)
				}
				p.ResolveLevels()
				synctest.Wait()
				select {
				case _, open := <-p.pipe:
					if open {
						t.Error("scanner was blocked sending a scrap after resolution returned")
					}
				default:
					t.Error("scanner did not close its output after resolution")
				}
				// Drain even on failure, so a duplicate EOF cannot leak a worker.
				for range p.pipe {
				}
			})
		})
	}
}
