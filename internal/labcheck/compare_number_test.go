package labcheck

import "testing"

func TestExactCompareNumberIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, decimal, left, right string
		integer, equal             bool
	}{
		{"auto decimal comma", "", "  +1.234,50 ", "1234.5", false, true},
		{"auto dot not grouping", "", "1.234", "1234", false, false},
		{"comma decimal grouping", ",", "1.234", "1234,00", true, true},
		{"dot decimal grouping", ".", "1.234", "1.2340", false, true},
		{"Brazilian grouped large integer", ",", "9.007.199.254.740.993,00", "9007199254740993", true, true},
		{"spaces and underscores", ".", " +1_2.3_0 E+0_1 ", "123.", true, true},
		{"adjacent large integers", "", "9007199254740992", "9007199254740993", true, false},
		{"exact scientific integer", "", "9.007199254740993e15", "9007199254740993", true, true},
		{"same float different fraction", "", "1.0000000000000000000001", "1", false, false},
		{"decimal versus binary precision", "", "0.1", "0x1.999999999999ap-4", false, false},
		{"hexadecimal fraction", "", "0x_1.Ep+2", "7.5", false, true},
		{"hexadecimal exact integer", ".", "0x190p-4", "25.00", true, true},
		{"hexadecimal powers of five", ".", "0x19p-2", "6.25", false, true},
		{"uppercase hexadecimal", ".", "0X.8P-1", ".25", false, true},
		{"signed zero", "", "-0x0p+9999999999999999999999", "+0.000e-1000000", true, true},
		{"negative identity", "", "-0x5p-1", "-2.50", false, true},
		{"opposite signs", "", "-2.50", "+2.5", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := &Schema{Decimal: tc.decimal}
			left, leftOK := exactCompareNumber(schema, tc.left, tc.integer)
			right, rightOK := exactCompareNumber(schema, tc.right, tc.integer)
			if !leftOK || !rightOK || left == "" || right == "" || (left == right) != tc.equal {
				t.Errorf("identities of %q and %q = (%q, %t) and (%q, %t), want valid and equal=%t",
					tc.left, tc.right, left, leftOK, right, rightOK, tc.equal)
			}
		})
	}
}

func TestExactCompareNumberExtremeExponents(t *testing.T) {
	schema := &Schema{}
	for _, tc := range []struct{ raw, equivalent, distinct string }{
		{"1e-1000000", "10e-1000001", "0"},
		{"1e-9999999999999999999999", "10e-10000000000000000000000", "1e-9999999999999999999998"},
		{"0x1p-1000000", "0x.8p-999999", "0x1p-1000001"},
		{"0x1p-9999999999999999999999", "0x.8p-9999999999999999999998", "0"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			id, ok := exactCompareNumber(schema, tc.raw, false)
			equal, equalOK := exactCompareNumber(schema, tc.equivalent, false)
			distinct, distinctOK := exactCompareNumber(schema, tc.distinct, false)
			if !ok || !equalOK || !distinctOK || id != equal || id == distinct {
				t.Fatal("extreme exponents did not preserve exact equality and inequality")
			}
			if len(id) > 100 {
				t.Errorf("identity expanded the exponent: got %d bytes", len(id))
			}
		})
	}
}

func TestExactCompareNumberInvalid(t *testing.T) {
	for _, tc := range []struct {
		decimal, raw string
		integer      bool
	}{
		{"", "", false}, {"", "NaN", false}, {"", "-Inf", false},
		{"", "1e309", false}, {"", "0x1p1024", false},
		{"", "1__0", false}, {"", "0x1", false}, {"", "1e", false},
		{"", "1,234.5", false}, {"", "1,2e1", false}, {".", "1,2", false},
		{",", "1.23,4", false}, {",", "1e1", false}, {",", "0x1p0", false},
		{"", "0.2", true}, {"", "0.5", true}, {"", "0x1p-1", true},
		{"", "9007199254740993.1", true}, {"", "1e-1000000", true},
	} {
		schema := &Schema{Decimal: tc.decimal}
		if got, ok := exactCompareNumber(schema, tc.raw, tc.integer); ok {
			t.Errorf("exactCompareNumber(decimal=%q, %q, integer=%t) = %q, want invalid", tc.decimal, tc.raw, tc.integer, got)
		}
	}
}

func TestParseBoolValue(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{" TRUE ", true}, {"Sim", true}, {"1", true}, {"YES", true},
		{" False ", false}, {"NÃO", false}, {"NAO", false}, {"0", false}, {"No", false},
	} {
		got, err := parseBoolValue(tc.raw)
		if err != nil || got != tc.want || parseBool(tc.raw) != nil {
			t.Errorf("parseBoolValue(%q) = %t, %v, want %t, nil", tc.raw, got, err, tc.want)
		}
	}
	for _, raw := range []string{"", "t", "01", "verdadeiro"} {
		if _, err := parseBoolValue(raw); err == nil || err.Error() != "not a boolean" || parseBool(raw) == nil {
			t.Errorf("parseBoolValue(%q) error = %v, want not a boolean", raw, err)
		}
	}
}
