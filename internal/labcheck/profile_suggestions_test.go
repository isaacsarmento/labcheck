package labcheck

import (
	"reflect"
	"strings"
	"testing"
)

func TestProfileSuggestionEvidenceBySample(t *testing.T) {
	type ruleEvidence struct {
		column, rule string
		sampleSize   int
		evidence     string
	}

	for _, tc := range []struct {
		name, data string
		rows       int
		caveat     string
		want       []ruleEvidence
	}{
		{"header only", "", 0, "Empty sample", []ruleEvidence{}},
		{"one row", "A-01;controle;NA\n", 1, "one observation", []ruleEvidence{
			{"id", "required", 1, "0 missing values in 1 row"},
			{"id", "unique", 1, "1 distinct value in 1 non-missing row"},
			{"group", "required", 1, "0 missing values in 1 row"},
			{"group", "unique", 1, "1 distinct value in 1 non-missing row"},
		}},
		{"two rows", "A-01;controle;12,5\nA-02;controle;NA\n", 2, "two observations", []ruleEvidence{
			{"id", "required", 2, "0 missing values in 2 rows"},
			{"id", "unique", 2, "2 distinct values in 2 non-missing rows"},
			{"group", "required", 2, "0 missing values in 2 rows"},
			{"reading", "unique", 1, "1 distinct value in 1 non-missing row"},
		}},
		{"larger sample, one non-missing value", "A-01;controle;12,5\nA-02;controle;NA\nA-03;controle;\n", 3, "sample only", []ruleEvidence{
			{"id", "required", 3, "0 missing values in 3 rows"},
			{"id", "unique", 3, "3 distinct values in 3 non-missing rows"},
			{"group", "required", 3, "0 missing values in 3 rows"},
			{"reading", "unique", 1, "1 distinct value in 1 non-missing row"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTemp(t, "amostras.csv", "id;group;reading\n"+tc.data)
			profile, err := ProfileFile(path)
			if err != nil {
				t.Fatal(err)
			}
			meta := profile.Suggestions
			if meta == nil || meta.Status != "unconfirmed" || meta.SampleSize != tc.rows || profile.Rows != tc.rows || !strings.Contains(meta.Caveat, tc.caveat) {
				t.Fatalf("profile suggestions = %+v, want unconfirmed evidence and caveat %q for %d rows", meta, tc.caveat, tc.rows)
			}
			got := make([]ruleEvidence, 0, len(meta.Rules))
			for _, rule := range meta.Rules {
				got = append(got, ruleEvidence{rule.Column, rule.Rule, rule.SampleSize, rule.Evidence})
				if rule.Rationale == "" || rule.Caveat == "" {
					t.Errorf("missing rationale or caveat: %+v", rule)
				}
				if rule.SampleSize == 1 && !strings.Contains(rule.Caveat, "one observation") {
					t.Errorf("one-observation suggestion needs its own caveat: %+v", rule)
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("rule evidence = %+v, want %+v", got, tc.want)
			}
			for _, col := range profile.Schema.Columns {
				var required, unique bool
				for _, rule := range tc.want {
					if rule.column == col.Name {
						required = required || rule.rule == "required"
						unique = unique || rule.rule == "unique"
					}
				}
				if col.Required != required || col.Unique != unique {
					t.Errorf("schema column %+v, want required=%t and unique=%t", col, required, unique)
				}
			}
		})
	}
}
