package labcheck

import (
	"testing"
	"time"
)

// Regression for the seed saved by fuzzing at
// testdata/fuzz/FuzzParseDateValue/b845d3b2a9f9d907. A 12-hour clock layout
// without AM/PM is ambiguous: midnight parses as hour 0 but formats as "12",
// which parses back as noon. Parsing must stay deterministic and safe.
func TestParseDateValueFuzzRegressionTwelveHourLayout(t *testing.T) {
	parsed, err := parseDateValue("0", []string{"3"})
	if err != nil {
		t.Fatalf("parseDateValue(\"0\", 12-hour layout) returned error: %v", err)
	}
	want := time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)
	if !parsed.Equal(want) {
		t.Fatalf("parseDateValue(\"0\", 12-hour layout) = %v, want %v", parsed, want)
	}
	if formatted := parsed.Format("3"); formatted != "12" {
		t.Fatalf("midnight formatted with 12-hour layout = %q, want \"12\"", formatted)
	}
	again, err := parseDateValue(parsed.Format("3"), []string{"3"})
	if err != nil {
		t.Fatalf("parseDateValue of formatted 12-hour layout returned error: %v", err)
	}
	if again.Hour() != 12 {
		t.Fatalf("formatted 12-hour layout parsed as hour %d, want 12", again.Hour())
	}
}
