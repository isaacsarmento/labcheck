package labcheck

import (
	"bytes"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// The fuzz targets below run their seed corpus during `go test ./...`.
// Run a bounded fuzzing session with, for example:
//
//	go test -fuzz=FuzzParseNumber -fuzztime=30s ./internal/labcheck
//
// Failing inputs are saved under testdata/fuzz and become regression seeds.

func FuzzParseNumber(f *testing.F) {
	for _, seed := range []string{
		"24,5",
		"1.234,56",
		"-1.234,56",
		"+0,001",
		"1234",
		"12.5",
		"1.23,4",
		"1.234",
		"0,0001",
		"1e3",
		"1E-3",
		"NaN",
		"Inf",
		"-Infinity",
		"",
		"   ",
		"1 234,56",
		"1\x002",
		"１２３",
		"999999999999999999999999999999999999",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		for _, decimal := range []string{"", ".", ","} {
			schema := &Schema{Decimal: decimal}
			n, err := schema.parseNumber(value)
			if err != nil {
				continue
			}
			if math.IsNaN(n) || math.IsInf(n, 0) {
				t.Fatalf("parseNumber(%q) with decimal %q returned non-finite %v", value, decimal, n)
			}
			canonical := strconv.FormatFloat(n, 'f', -1, 64)
			roundTripInput := canonical
			if decimal == "," {
				roundTripInput = strings.Replace(canonical, ".", ",", 1)
			}
			again, err := schema.parseNumber(roundTripInput)
			if err != nil {
				t.Fatalf("parseNumber(%q) succeeded with %v; round-trip input %q failed: %v", value, n, roundTripInput, err)
			}
			if again != n {
				t.Fatalf("parseNumber(%q) = %v; round-trip %q parsed as %v", value, n, roundTripInput, again)
			}
		}
	})
}

var canonicalNormalizedNumber = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?$`)

func FuzzNormalizeCommaDecimal(f *testing.F) {
	for _, seed := range []string{
		"24,5",
		"1.234,56",
		"-1.234,56",
		"+0,001",
		"1234",
		",5",
		"1,",
		"1,2,3",
		"12.5",
		"1.23,4",
		"1.234",
		" 1,5",
		"",
		"1,2\x00",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		out, err := normalizeCommaDecimal(value)
		if err != nil {
			return
		}
		if !canonicalNormalizedNumber.MatchString(out) {
			t.Fatalf("normalizeCommaDecimal(%q) returned non-canonical %q", value, out)
		}
		if strings.Contains(out, ",") {
			t.Fatalf("normalizeCommaDecimal(%q) left a comma in %q", value, out)
		}
		n, err := strconv.ParseFloat(out, 64)
		if err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
			again, err := strconv.ParseFloat(strconv.FormatFloat(n, 'f', -1, 64), 64)
			if err != nil || again != n {
				t.Fatalf("normalizeCommaDecimal(%q) = %q does not round-trip: %v, %v", value, out, again, err)
			}
		}
	})
}

func FuzzNormalizeAutoDecimal(f *testing.F) {
	for _, seed := range []string{
		"24,5",
		"1.234,56",
		"-1.234,56",
		"1234",
		"1.234",
		"1,234.56",
		"12.5",
		"1.23,4",
		"1,2,3",
		"",
		"abc",
		"1,2\x00",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		out, err := normalizeAutoDecimal(value)
		if !strings.Contains(value, ",") {
			if err != nil || out != value {
				t.Fatalf("normalizeAutoDecimal(%q) = %q, %v; want unchanged value", value, out, err)
			}
			return
		}
		if err != nil {
			return
		}
		want, wantErr := normalizeCommaDecimal(value)
		if wantErr != nil {
			t.Fatalf("normalizeAutoDecimal(%q) succeeded with %q but normalizeCommaDecimal failed: %v", value, out, wantErr)
		}
		if out != want {
			t.Fatalf("normalizeAutoDecimal(%q) = %q, normalizeCommaDecimal = %q", value, out, want)
		}
	})
}

func FuzzValidThousandsGrouping(f *testing.F) {
	for _, seed := range []string{
		"1.234",
		"12.345",
		"123.456",
		"1.234.567",
		"1234.567",
		"0.123",
		"01.234",
		"1.23",
		"1.2345",
		"1..234",
		"abc",
		".123",
		"1.",
		"",
		"1.234\x00",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, part string) {
		if !validThousandsGrouping(part) {
			return
		}
		groups := strings.Split(part, ".")
		if len(groups) < 2 {
			t.Fatalf("validThousandsGrouping(%q) = true without separators", part)
		}
		first := groups[0]
		if len(first) < 1 || len(first) > 3 || first[0] == '0' || !isASCIIDigits(first) {
			t.Fatalf("validThousandsGrouping(%q) accepted invalid leading group %q", part, first)
		}
		for _, group := range groups[1:] {
			if len(group) != 3 || !isASCIIDigits(group) {
				t.Fatalf("validThousandsGrouping(%q) accepted invalid group %q", part, group)
			}
		}
	})
}

func isASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

var defaultDateLayouts = []string{
	"2006-01-02",
	"02/01/2006",
	"02/01/2006 15:04:05",
	"2006-01-02 15:04:05",
	time.RFC3339,
}

func parseDateWithLayouts(value string, layouts []string) (time.Time, bool) {
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func FuzzParseDateValue(f *testing.F) {
	for _, seed := range []struct {
		value  string
		layout string
	}{
		{"2026-12-01", ""},
		{"01/12/2026", ""},
		{"01/12/2026 14:30:00", ""},
		{"2026-12-01 14:30:00", ""},
		{"2026-12-01T14:30:00-03:00", ""},
		{" 01/12/2026 ", ""},
		{"31/02/2026", ""},
		{"2026-13-01", ""},
		{"01/12/2026", "02/01/2006"},
		{"2026-12-01", "2006-01-02"},
		{"01/12/2026 14:30", "02/01/2006 15:04"},
		{"2026-12-01", "02/01/2006"},
		{"", "2006-01-02"},
		{"2026-12-01\x00", "2006-01-02"},
	} {
		f.Add(seed.value, seed.layout)
	}
	f.Fuzz(func(t *testing.T, value, layout string) {
		trimmed := strings.TrimSpace(value)
		formats := defaultDateLayouts
		if layout != "" {
			formats = []string{layout}
		}
		parsed, err := parseDateValue(value, formats)
		expected, ok := parseDateWithLayouts(trimmed, formats)
		if (err == nil) != ok {
			t.Fatalf("parseDateValue(%q, %q) error = %v, reference matched = %v", value, layout, err, ok)
		}
		if err != nil {
			return
		}
		if !parsed.Equal(expected) {
			t.Fatalf("parseDateValue(%q, %q) = %v, reference = %v", value, layout, parsed, expected)
		}
		if layout != "" {
			// Arbitrary layouts can be ambiguous by Go's design (a 12-hour
			// clock layout without AM/PM cannot round-trip midnight). The
			// strict round-trip below applies to the supported default layouts.
			return
		}
		for _, candidate := range defaultDateLayouts {
			if _, err := time.Parse(candidate, trimmed); err != nil {
				continue
			}
			formatted := parsed.Format(candidate)
			again, err := parseDateValue(formatted, []string{candidate})
			if err != nil {
				t.Fatalf("parseDateValue(%q) = %v; formatted %q failed to parse: %v", value, parsed, formatted, err)
			}
			if !again.Equal(parsed) {
				t.Fatalf("parseDateValue(%q) = %v; round-trip through %q gave %v", value, parsed, formatted, again)
			}
			break
		}
	})
}

func FuzzParseBool(f *testing.F) {
	for _, seed := range []string{
		"true", "FALSE", "sim", "não", "nao", "1", "0", "yes", "no",
		" true ", "Sim", "NÃO", "verdadeiro", "", "\xff", "1\x00",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		err1 := parseBool(value)
		err2 := parseBool(value)
		if (err1 == nil) != (err2 == nil) {
			t.Fatalf("parseBool(%q) is not deterministic: %v vs %v", value, err1, err2)
		}
		normalized := strings.ToLower(strings.TrimSpace(value))
		accepted := false
		switch normalized {
		case "true", "false", "sim", "não", "nao", "1", "0", "yes", "no":
			accepted = true
		}
		if (err1 == nil) != accepted {
			t.Fatalf("parseBool(%q) error = %v, accepted = %v", value, err1, accepted)
		}
	})
}

func FuzzIsMissing(f *testing.F) {
	for _, seed := range []string{
		"", "  ", "NA", "n/a", "null", "nil", "-", "ND", "sem dado",
		"não coletado", "0", "false", "NA ", "\u00a0", "dado", "\xff",
	} {
		f.Add(seed)
	}
	schema := &Schema{MissingValues: []string{"ND", "sem dado", "não coletado", " na "}}
	f.Fuzz(func(t *testing.T, value string) {
		got := schema.isMissing(value)
		if again := schema.isMissing(value); again != got {
			t.Fatalf("isMissing(%q) is not deterministic: %v vs %v", value, got, again)
		}
		if padded := schema.isMissing(" \t" + value + "\r\n"); padded != got {
			t.Fatalf("isMissing(%q) = %v but padded value = %v", value, got, padded)
		}
		for _, base := range []string{"", "NA", "n/a", "null", "nil", "-"} {
			if !schema.isMissing(base) {
				t.Fatalf("isMissing(%q) = false, want true", base)
			}
		}
	})
}

func FuzzFirstInvalidUTF8Line(f *testing.F) {
	for _, seed := range [][]byte{
		{},
		[]byte("id,valor\n1,2\n"),
		[]byte("id;valor\r\n1;2\r\n"),
		[]byte("\xef\xbb\xbfid,valor\n"),
		[]byte("id,nome\n1,João\n"),
		[]byte("id,nome\n1,\xff\n"),
		[]byte("id,nome\n\xff\n1,ok\n"),
		{'\xff', '\n', 'a'},
		[]byte("a\x1fb\r\n\xfe"),
		[]byte("ok\x00text\n"),
		{0xc3},
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		line, err := invalidUTF8Line(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if utf8.Valid(data) {
			if line != 0 {
				t.Fatalf("invalidUTF8Line(%q) = %d for valid UTF-8", data, line)
			}
			return
		}
		if line < 1 || line > bytes.Count(data, []byte{'\n'})+1 {
			t.Fatalf("invalidUTF8Line(%q) = %d, outside 1..%d", data, line, bytes.Count(data, []byte{'\n'})+1)
		}
		if again, err := invalidUTF8Line(bytes.NewReader(data)); err != nil || again != line {
			t.Fatalf("invalidUTF8Line(%q) is not deterministic: %d vs (%d, %v)", data, line, again, err)
		}
	})
}

func FuzzSniffDelimiter(f *testing.F) {
	for _, seed := range []struct {
		text       string
		configured string
	}{
		{"id;nome;valor\n1;Ana;24,5\n", ""},
		{"id,nome,valor\n1,Ana,24.5\n", ""},
		{"id\tnome\tvalor\n1\tAna\t24,5\n", ""},
		{"id;nome;valor\n1;Ana;24,5\n", ";"},
		{"id,nome\n1,Ana\n", ","},
		{"id\tnome\n1\tAna\n", "tab"},
		{"id;\"nome;completo\";valor\n1;\"Ana; Bia\";24,5\n", ""},
		{"\"a;b\",c\n\"x;y\",z\n", ""},
		{"id;valor\n'quoted'\n", ""},
		{"", ""},
		{"id,nome\n1,João\r\n2,Ana\r\n", ""},
		{"id\x1fvalor\n1\x1f2\n", ""},
		{"id;valor\n1;\xff\n", ""},
	} {
		f.Add(seed.text, seed.configured)
	}
	f.Fuzz(func(t *testing.T, text, configured string) {
		start := func() io.Reader { return strings.NewReader(text) }
		got := sniffCSVDelimiter(start, configured)
		switch configured {
		case ",":
			if got != ',' {
				t.Fatalf("sniffDelimiter(configured=%q) = %q", configured, got)
			}
		case ";":
			if got != ';' {
				t.Fatalf("sniffDelimiter(configured=%q) = %q", configured, got)
			}
		case "\t", "tab":
			if got != '\t' {
				t.Fatalf("sniffDelimiter(configured=%q) = %q", configured, got)
			}
		default:
			if got != ',' && got != ';' && got != '\t' {
				t.Fatalf("sniffDelimiter(%q, %q) returned invalid delimiter %q", text, configured, got)
			}
		}
		if again := sniffCSVDelimiter(start, configured); again != got {
			t.Fatalf("sniffDelimiter(%q, %q) is not deterministic: %q vs %q", text, configured, got, again)
		}
	})
}

func FuzzLoadSchema(f *testing.F) {
	for _, seed := range []string{
		`{"columns":[{"name":"amostra_id","type":"string","required":true,"unique":true}]}`,
		`{"delimiter":";","decimal":",","columns":[{"name":"amostra_id","type":"string"},{"name":"temperatura_c","type":"number","min":-10,"max":60}]}`,
		`{"columns":[{"name":"coleta","type":"date","formats":["2006-01-02","02/01/2006"]}],"unique_keys":[["coleta"]],"cross_field_rules":[{"left":"coleta","operator":">=","right":"coleta"}]}`,
		`{"columns":[]}`,
		`{"columns":[{"name":"x","type":"number","min":1,"max":0}]}`,
		`{"columns":[{"name":"x","type":"string","pattern":"["}]}`,
		`{"columns":[{"name":"x","type":"string"}],"unknown":true}`,
		`{"columns":[{"name":"x","type":"string"}]}{"columns":[]}`,
		`{`,
		`null`,
		`{"columns":[{"name":"x","type":"string","min":1e999}]}`,
		`{"columns":[{"name":"x","type":"string"}],"delimiter":"|"}`,
		"columns:\n  - name: amostra_id\n    type: string\n    required: true\ndelimiter: \";\"\ndecimal: \",\"\n",
		"columns:\n  - name: temperatura_c\n    type: number\n    min: -10\n    max: 60\nunique_keys:\n  - [amostra_id]\n",
		"columns: []\n",
		"columns:\n  - name: x\n    type: string\n    requird: true\n",
		"columns:\n  - name: x\n    type: string\n---\ncolumns: []\n",
		"columns:\n  - name: x\n    type: string\n\tbad: true\n",
		"columns:\n  - name: x\n    type: number\n    min: .nan\n",
		"columns:\n  - name: x\n    type: number\n    min: .inf\n",
		"columns:\n  - name: x\n    type: string\n    pattern: \"[\"\n",
		"columns:\n  - name: x\n    type: date\n    formats: [02/01/2006]\ncross_field_rules:\n  - left: x\n    operator: \">=\"\n    right: x\n",
		"\xef\xbb\xbf{\"columns\":[{\"name\":\"x\",\"type\":\"string\"}]}",
		"\xff\xfe",
		"",
	} {
		f.Add([]byte(seed))
	}
	jsonPath := filepath.Join(f.TempDir(), "schema.json")
	yamlPath := filepath.Join(f.TempDir(), "schema.yaml")
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, path := range []string{jsonPath, yamlPath} {
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
			schema, err := LoadSchema(path)
			if err != nil {
				if schema != nil {
					t.Fatalf("LoadSchema(%s) returned schema %+v with error %v", path, schema, err)
				}
				continue
			}
			if schema == nil {
				t.Fatalf("LoadSchema(%s) returned nil schema without error", path)
			}
			if err := validateSchema(schema); err != nil {
				t.Fatalf("LoadSchema(%s) returned a schema that fails validation: %v", path, err)
			}
		}
	})
}

func FuzzCheckFile(f *testing.F) {
	for _, seed := range []string{
		"amostra_id;coleta;temperatura_c;grupo;ativo;observacao;peso_inicial;peso_final\n" +
			"A-001;01/12/2026;24,5;controle;sim;\"ok; tudo certo\";10,5;11,2\n",
		"\xef\xbb\xbfamostra_id;coleta;temperatura_c;grupo;ativo;observacao;peso_inicial;peso_final\r\n" +
			"A-001;2026-12-01;1.234,56;tratamento;não;\"linha1\r\nlinha2\";100;90\r\n" +
			"A-002;02/12/2026;25,0;controle;sim;Ana;20;21,5\r\n",
		"amostra_id;coleta;temperatura_c;grupo;ativo;observacao;peso_inicial;peso_final\n" +
			"A-001;2026-12-01;0,5;controle;true;João;1;2\n" +
			"A-001;2026-12-01;999,9;outro;talvez;\"aspas \"\"ok\"\"\";2;1\n" +
			"A-003;31/02/2026;NaN;controle;0;x\x1fy;3\n",
		"id,valor\n1,10\n2,20\n",
		"",
		"\xef\xbb\xbf",
		"\xff\xfe\x00",
		"amostra_id;coleta\n\"abertura;sem;fim\n",
		"amostra_id;coleta\nA-001;2026-12-01\x00\n",
	} {
		f.Add([]byte(seed))
	}
	schema := &Schema{
		Columns: []Column{
			{Name: "amostra_id", Type: "string", Required: true, Unique: true, Pattern: `^A-[0-9]+$`},
			{Name: "coleta", Type: "date", Required: true, Formats: []string{"2006-01-02", "02/01/2006"}},
			{Name: "temperatura_c", Type: "number", Min: floatPtr(-10), Max: floatPtr(60)},
			{Name: "grupo", Type: "string", Allowed: []string{"controle", "tratamento"}},
			{Name: "ativo", Type: "boolean"},
			{Name: "observacao", Type: "string"},
			{Name: "peso_inicial", Type: "number"},
			{Name: "peso_final", Type: "number"},
		},
		UniqueKeys: [][]string{{"amostra_id", "coleta"}},
		CrossFieldRules: []CrossFieldRule{
			{Name: "final_not_lower", Left: "peso_final", Operator: ">=", Right: "peso_inicial"},
		},
	}
	path := filepath.Join(f.TempDir(), "data.csv")
	f.Fuzz(func(t *testing.T, data []byte) {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := CheckFile(path, schema)
		if err != nil {
			if result != nil {
				t.Fatalf("CheckFile returned result %+v with error %v", result, err)
			}
			return
		}
		if result == nil {
			t.Fatal("CheckFile returned nil result without error")
		}
		if result.Rows < 0 || result.Columns < 0 || result.Errors < 0 || result.Warnings < 0 {
			t.Fatalf("CheckFile returned negative counts: %+v", result)
		}
		if len(result.Issues) != result.Errors+result.Warnings {
			t.Fatalf("issue count %d != errors %d + warnings %d", len(result.Issues), result.Errors, result.Warnings)
		}
		if result.Issues == nil {
			t.Fatal("CheckFile returned nil issues slice")
		}
		if math.IsNaN(result.Conformance) || math.IsInf(result.Conformance, 0) ||
			result.Conformance < 0 || result.Conformance > 100 {
			t.Fatalf("CheckFile returned invalid conformance %v", result.Conformance)
		}
		for _, issue := range result.Issues {
			if issue.Severity != "error" && issue.Severity != "warning" {
				t.Fatalf("issue has invalid severity: %+v", issue)
			}
			if issue.Rule == "" || issue.Line < 1 || issue.Message == "" {
				t.Fatalf("issue is missing required fields: %+v", issue)
			}
		}
	})
}

func FuzzProfileFile(f *testing.F) {
	for _, seed := range []string{
		"id;nome;valor\n1;Ana;24,5\n2;João;25,0\n",
		"\xef\xbb\xbfid;nome;valor\r\n1;\"Ana; Bia\";1.234,56\r\n2;\"linha1\r\nlinha2\";0,5\r\n",
		"id,data,ativo\n1,01/12/2026,sim\n2,2026-12-02,não\n3,31/02/2026,0\n",
		"id,valor\n1,NaN\n2,Inf\n3,1e308\n4,1e308\n",
		",,\n,,\n",
		"id\x1fvalor\n1\x1f2\n",
		"id;valor\n\"abertura\n",
		"",
		"\xff\xfe",
	} {
		f.Add([]byte(seed))
	}
	path := filepath.Join(f.TempDir(), "data.csv")
	f.Fuzz(func(t *testing.T, data []byte) {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		profile, err := ProfileFile(path)
		if err != nil {
			if profile != nil {
				t.Fatalf("ProfileFile returned profile %+v with error %v", profile, err)
			}
			return
		}
		if profile == nil {
			t.Fatal("ProfileFile returned nil profile without error")
		}
		if profile.Rows < 0 {
			t.Fatalf("ProfileFile returned negative rows: %d", profile.Rows)
		}
		if profile.Schema == nil {
			t.Fatal("ProfileFile returned nil suggested schema")
		}
		if len(profile.Columns) != len(profile.Schema.Columns) {
			t.Fatalf("profile has %d columns, suggested schema has %d", len(profile.Columns), len(profile.Schema.Columns))
		}
		for i, col := range profile.Columns {
			switch col.Type {
			case "string", "number", "integer", "date", "boolean":
			default:
				t.Fatalf("column %d has invalid inferred type %q", i, col.Type)
			}
			if col.Missing < 0 || col.Missing > profile.Rows {
				t.Fatalf("column %d missing %d out of %d rows", i, col.Missing, profile.Rows)
			}
			if math.IsNaN(col.MissingPct) || math.IsInf(col.MissingPct, 0) ||
				col.MissingPct < 0 || col.MissingPct > 100 {
				t.Fatalf("column %d has invalid missing percent %v", i, col.MissingPct)
			}
			if col.Unique < 0 {
				t.Fatalf("column %d has negative unique count %d", i, col.Unique)
			}
			if col.Min != nil && col.Max != nil && *col.Min > *col.Max {
				t.Fatalf("column %d has min %v greater than max %v", i, *col.Min, *col.Max)
			}
			if profile.Schema.Columns[i].Name != col.Name || profile.Schema.Columns[i].Type != col.Type {
				t.Fatalf("suggested schema column %d does not match profile: %+v vs %+v",
					i, profile.Schema.Columns[i], col)
			}
		}
	})
}

func FuzzCompareFiles(f *testing.F) {
	for _, seed := range []struct {
		oldData string
		newData string
	}{
		{
			"id;valor\n1;10\n2;20\n",
			"id;valor\n1;10\n2;21\n3;30\n",
		},
		{
			"\xef\xbb\xbfid;nome;valor\r\n1;\"Ana; Bia\";1.234,56\r\n2;João;24,5\r\n",
			"id;nome;valor\r\n1;\"Ana; Bia\";1.234,57\r\n2;João;24,5\r\n",
		},
		{
			"id,valor\n1,\"linha1\nlinha2\"\n",
			"id,valor\n1,\"linha1\nlinha2\"\n",
		},
		{
			"id,valor\n1,10\n",
			"id,valor\n1,10\n1,20\n",
		},
		{
			"id,valor\n1,10\n",
			"id;valor\n1;10\n",
		},
		{
			"valor\n10\n",
			"valor\n20\n",
		},
		{
			"id,valor\n",
			"id,valor\n1,10\n",
		},
		{
			"id,valor\n1,\xff\n",
			"id,valor\n1,10\n",
		},
		{
			"",
			"",
		},
		{
			"id,valor\n1,10\x00\n",
			"id,valor\n1,10\n",
		},
	} {
		f.Add([]byte(seed.oldData), []byte(seed.newData))
	}
	oldPath := filepath.Join(f.TempDir(), "old.csv")
	newPath := filepath.Join(f.TempDir(), "new.csv")
	schema := &Schema{Columns: []Column{
		{Name: "id", Type: "string", Unique: true},
		{Name: "valor", Type: "number"},
	}}
	f.Fuzz(func(t *testing.T, oldData, newData []byte) {
		if err := os.WriteFile(oldPath, oldData, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(newPath, newData, 0o644); err != nil {
			t.Fatal(err)
		}
		cmp, err := CompareFiles(oldPath, newPath, schema, nil, "")
		if err != nil {
			if cmp != nil {
				t.Fatalf("CompareFiles returned comparison %+v with error %v", cmp, err)
			}
			return
		}
		if cmp == nil {
			t.Fatal("CompareFiles returned nil comparison without error")
		}
		if cmp.OldRows < 0 || cmp.NewRows < 0 || cmp.Unchanged < 0 {
			t.Fatalf("CompareFiles returned negative counts: %+v", cmp)
		}
		if len(cmp.Key) == 0 {
			t.Fatalf("CompareFiles returned an empty key: %+v", cmp)
		}
		if got, want := len(cmp.Removed)+len(cmp.Changed)+cmp.Unchanged, cmp.OldRows; got != want {
			t.Fatalf("old rows %d do not add up: removed %d + changed %d + unchanged %d = %d",
				want, len(cmp.Removed), len(cmp.Changed), cmp.Unchanged, got)
		}
		if got, want := len(cmp.Added)+len(cmp.Changed)+cmp.Unchanged, cmp.NewRows; got != want {
			t.Fatalf("new rows %d do not add up: added %d + changed %d + unchanged %d = %d",
				want, len(cmp.Added), len(cmp.Changed), cmp.Unchanged, got)
		}
	})
}

func FuzzAnalyzeXLSXFormat(f *testing.F) {
	for _, seed := range []string{
		"dd/mm/yyyy",
		"dd/mm/aaaa",
		"[$-pt-BR]dd/mm/yyyy;@",
		"yyyy-mm-dd hh:mm:ss",
		"hh:mm",
		"[h]:mm:ss",
		"[m]:ss",
		"0.00",
		"#,##0.00",
		"\"R$\" #,##0.00",
		"\"dd/mm/yyyy\"",
		"\\d0",
		"[$-409]mmmm d, yyyy",
		"mmm-yy",
		"am/pm h:mm",
		"a/p h:mm",
		"[Red][>=100]0.0",
		"[",
		"\"",
		"\\",
		"_",
		"*",
		"\x00",
		"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, format string) {
		kind := analyzeXLSXFormat(format)
		if kind.timeOnly && !kind.date {
			t.Fatalf("analyzeXLSXFormat(%q) returned timeOnly without date: %+v", format, kind)
		}
		if again := analyzeXLSXFormat(format); again != kind {
			t.Fatalf("analyzeXLSXFormat(%q) is not deterministic: %+v vs %+v", format, kind, again)
		}
	})
}

func FuzzBuiltInXLSXFormat(f *testing.F) {
	for _, seed := range []int{-1, 0, 13, 14, 18, 21, 22, 27, 36, 45, 47, 50, 58, 59, 70, 71, 75, 79, 80, 81, 16384} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, id int) {
		kind := builtInXLSXFormat(id)
		if kind.timeOnly && !kind.date {
			t.Fatalf("builtInXLSXFormat(%d) returned timeOnly without date: %+v", id, kind)
		}
		if again := builtInXLSXFormat(id); again != kind {
			t.Fatalf("builtInXLSXFormat(%d) is not deterministic: %+v vs %+v", id, kind, again)
		}
	})
}

func FuzzExcelSerialDate(f *testing.F) {
	for _, seed := range []struct {
		serial   float64
		date1904 bool
		timeOnly bool
	}{
		{0, false, false},
		{1, false, false},
		{59, false, false},
		{60, false, false},
		{61, false, false},
		{45000.5, false, false},
		{45000.5, true, false},
		{0.5, false, false},
		{0.5, false, true},
		{0.5, true, true},
		{-1, false, false},
		{3000000, false, false},
		{3000001, false, false},
		{math.SmallestNonzeroFloat64, false, false},
		{math.MaxFloat64, false, false},
	} {
		f.Add(seed.serial, seed.date1904, seed.timeOnly)
	}
	f.Fuzz(func(t *testing.T, serial float64, date1904, timeOnly bool) {
		date, ok := excelSerialDate(serial, date1904, timeOnly)
		if !ok {
			return
		}
		if math.IsNaN(serial) || math.IsInf(serial, 0) || serial < 0 || serial > xlsxMaxSerial {
			t.Fatalf("excelSerialDate(%v, %v, %v) accepted invalid serial", serial, date1904, timeOnly)
		}
		if year := date.value.Year(); year < 0 || year > 9999 {
			t.Fatalf("excelSerialDate(%v) returned out-of-range year %d", serial, year)
		}
		if timeOnly && !date.timeOnly {
			t.Fatalf("excelSerialDate(%v, ..., timeOnly=true) returned a date: %+v", serial, date)
		}
	})
}

func FuzzParseXLSXISODate(f *testing.F) {
	for _, seed := range []string{
		"2026-12-01",
		"2026-12-01T14:30:00",
		"2026-12-01T14:30:00.123456789",
		"2026-12-01 14:30:00",
		"2026-12-01 14:30:00,5",
		"20261201T143000",
		"20261201T143000.5",
		"2026-12-01T14:30:00-03:00",
		"2026-12-01T14:30:00Z",
		"2026-12-01T14:30:00+0300",
		"31/02/2026",
		"",
		"2026-12-01\x00",
		"\xff",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		date, ok := parseXLSXISODate(raw)
		if !ok {
			return
		}
		if date.timeOnly {
			t.Fatalf("parseXLSXISODate(%q) returned timeOnly: %+v", raw, date)
		}
		formatted := date.value.Format(time.RFC3339Nano)
		again, ok := parseXLSXISODate(formatted)
		if !ok {
			t.Fatalf("parseXLSXISODate(%q) = %v; formatted %q did not parse", raw, date, formatted)
		}
		if !again.value.Equal(date.value) {
			t.Fatalf("parseXLSXISODate(%q) = %v; round-trip gave %v", raw, date.value, again.value)
		}
	})
}
