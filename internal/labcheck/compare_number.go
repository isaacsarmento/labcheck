package labcheck

import (
	"math/big"
	"strings"
)

// exactCompareNumber identifies a nonzero number as a signed coefficient
// coprime to 10 times powers of 2 and 5, without expanding either exponent.
func exactCompareNumber(schema *Schema, raw string, integer bool) (string, bool) {
	// Use the same syntax, locale and finite admission as validation, but derive
	// the identity from the admitted literal, not from its rounded float64.
	_, literal, err := schema.parseNumberAndLiteral(raw)
	if err != nil {
		return "", false
	}
	literal = strings.ReplaceAll(literal, "_", "")
	negative := literal[0] == '-'
	if negative || literal[0] == '+' {
		literal = literal[1:]
	}

	base, exponentMarker := 10, "eE"
	if strings.HasPrefix(literal, "0x") || strings.HasPrefix(literal, "0X") {
		base, exponentMarker = 16, "pP"
		literal = literal[2:]
	}
	mantissa, exponent := literal, "0"
	if i := strings.IndexAny(literal, exponentMarker); i >= 0 {
		mantissa, exponent = literal[:i], literal[i+1:]
	}
	var fractionalDigits int64
	if dot := strings.IndexByte(mantissa, '.'); dot >= 0 {
		fractionalDigits = int64(len(mantissa) - dot - 1)
		mantissa = mantissa[:dot] + mantissa[dot+1:]
	}
	// Shift trailing zero digits into the exponent before factoring.
	digits := strings.TrimRight(mantissa, "0")
	if digits == "" {
		return "0", true
	}
	shift := int64(len(mantissa)-len(digits)) - fractionalDigits

	coefficient, ok := new(big.Int).SetString(digits, base)
	if !ok {
		return "", false
	}
	exp2, ok := new(big.Int).SetString(exponent, 10)
	if !ok {
		return "", false
	}
	var exp5, offset big.Int
	if base == 16 {
		exp2.Add(exp2, offset.SetInt64(4*shift))
	} else {
		exp2.Add(exp2, offset.SetInt64(shift))
		exp5.Set(exp2)
	}

	twos := coefficient.TrailingZeroBits()
	coefficient.Rsh(coefficient, twos)
	exp2.Add(exp2, offset.SetUint64(uint64(twos)))

	five, quotient := big.NewInt(5), new(big.Int)
	var remainder big.Int
	var fives int64
	for {
		quotient.QuoRem(coefficient, five, &remainder)
		if remainder.Sign() != 0 {
			break
		}
		coefficient, quotient = quotient, coefficient
		fives++
	}
	exp5.Add(&exp5, offset.SetInt64(fives))
	if integer && (exp2.Sign() < 0 || exp5.Sign() < 0) {
		return "", false
	}
	if negative {
		coefficient.Neg(coefficient)
	}
	return coefficient.Text(16) + ":" + exp2.String() + ":" + exp5.String(), true
}
