package labcheck

import (
	"strings"
	"testing"
	"testing/iotest"
)

func TestInvalidUTF8LineAcrossReads(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		line       int
	}{
		{"valid accents and emoji", "João\r\n🧪\ufffd\n", 0},
		{"truncated rune at EOF", "João\n🧪\n\xf0\x9f", 3},
		{"invalid continuation", "João\n\n\xc3A\n\xff", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line, err := invalidUTF8Line(iotest.OneByteReader(strings.NewReader(tc.data)))
			if err != nil || line != tc.line {
				t.Fatalf("invalidUTF8Line = (%d, %v), want (%d, nil)", line, err, tc.line)
			}
		})
	}
}

func TestCSVEncodingErrorPrecedesSyntaxError(t *testing.T) {
	path := writeTemp(t, "bad.csv", "id;name\n1;bad\"quote\n2;\xff\n")
	if _, err := openCSVRows(path, ""); err == nil || !strings.Contains(err.Error(), "first invalid byte on line 3") {
		t.Fatalf("got %v, want invalid UTF-8 on line 3", err)
	}
}
