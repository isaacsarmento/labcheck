package labcheck

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestRenderProfileSuggestions(t *testing.T) {
	for _, tc := range []struct {
		name, data, caveat string
		rows               int
		observed           []string
	}{
		{
			name: "one row", data: "24,5;controle\n", caveat: "Very small sample: one observation", rows: 1,
			observed: []string{
				"peso (number): 1 unique, 0.0% missing, min 24.5, max 24.5, mean 24.50",
				"grupo (string): 1 unique, 0.0% missing, top: controle",
			},
		},
		{
			name: "headers only", caveat: "Empty sample: no data rows were observed",
			observed: []string{"peso (string): 0 unique, 0.0% missing", "grupo (string): 0 unique, 0.0% missing"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTemp(t, "dados.csv", "peso;grupo\n"+tc.data)
			profile, err := ProfileFile(path)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := RenderProfile(profile, "json")
			if err != nil {
				t.Fatal(err)
			}
			var output struct {
				File    string          `json:"file"`
				Rows    *int            `json:"rows"`
				Columns []ColumnProfile `json:"columns"`
				Schema  json.RawMessage `json:"suggested_schema"`
				Details *struct {
					Status     string `json:"status"`
					SampleSize *int   `json:"sample_size"`
					Caveat     string `json:"caveat"`
					Rules      []struct {
						Column     string `json:"column"`
						Rule       string `json:"rule"`
						SampleSize int    `json:"sample_size"`
						Evidence   string `json:"evidence"`
						Rationale  string `json:"rationale"`
						Caveat     string `json:"caveat"`
					} `json:"rules"`
				} `json:"schema_suggestions"`
			}
			if err := json.Unmarshal([]byte(encoded), &output); err != nil {
				t.Fatal(err)
			}
			if output.File != path || output.Rows == nil || *output.Rows != tc.rows || len(output.Columns) != 2 {
				t.Fatalf("profile JSON lost observed fields:\n%s", encoded)
			}
			schema, err := LoadSchema(writeTemp(t, "suggested.json", string(output.Schema)))
			if err != nil {
				t.Fatalf("LoadSchema(suggested_schema): %v", err)
			}
			if len(schema.Columns) != 2 {
				t.Fatalf("suggested schema should include both columns, got %+v", schema.Columns)
			}
			wantRules := make(map[[2]string]bool)
			for _, col := range schema.Columns {
				if col.Required != (tc.rows == 1) || col.Unique != (tc.rows == 1) {
					t.Errorf("suggested schema has unexpected required/unique flags: %+v", col)
				}
				if tc.rows == 1 {
					wantRules[[2]string{col.Name, "required"}] = true
					wantRules[[2]string{col.Name, "unique"}] = true
				}
			}
			details := output.Details
			if details == nil || details.Status != "unconfirmed" || details.SampleSize == nil || *details.SampleSize != tc.rows ||
				!strings.Contains(details.Caveat, tc.caveat) || len(details.Rules) != len(wantRules) {
				t.Fatalf("unexpected JSON suggestion metadata:\n%s", encoded)
			}

			text, err := RenderProfile(profile, "text")
			if err != nil {
				t.Fatal(err)
			}
			observed, suggested, ok := strings.Cut(text, "Suggested schema rules (unconfirmed):\n")
			if !ok || !strings.Contains(observed, "Observed characteristics:\n") {
				t.Fatalf("text did not separate observations and suggestions:\n%s", text)
			}
			for _, line := range tc.observed {
				if !strings.Contains(observed, line+"\n") {
					t.Errorf("observed section missing %q:\n%s", line, observed)
				}
			}
			for _, line := range []string{"Caveat: " + details.Caveat, "Review it and decide which rules to keep"} {
				if !strings.Contains(suggested, line) {
					t.Errorf("suggestion section missing %q:\n%s", line, suggested)
				}
			}
			if tc.rows == 0 && (!strings.Contains(suggested, "No rule suggestions.\n") || strings.Contains(suggested, "\n- ")) {
				t.Errorf("headers-only profile should explicitly report no suggestions:\n%s", suggested)
			}
			for _, rule := range details.Rules {
				key := [2]string{rule.Column, rule.Rule}
				if !wantRules[key] || rule.SampleSize != 1 || rule.Evidence == "" || rule.Rationale == "" || rule.Caveat == "" {
					t.Errorf("unexpected JSON rule details: %+v", rule)
				}
				delete(wantRules, key)
				block := fmt.Sprintf("- %q: %s\n  Sample size: 1 row\n  Evidence: %s\n  Rationale: %s\n  Caveat: %s\n",
					rule.Column, rule.Rule, rule.Evidence, rule.Rationale, rule.Caveat)
				if !strings.Contains(suggested, block) || strings.Contains(observed, block) {
					t.Errorf("rule %s for %s should appear only in the suggestion section:\n%s", rule.Rule, rule.Column, text)
				}
			}
		})
	}
}

func TestRenderProfileJSONOmitsNilSuggestions(t *testing.T) {
	encoded, err := RenderProfile(&Profile{}, "json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(encoded, `"schema_suggestions"`) {
		t.Errorf("nil suggestions should leave the original JSON shape unchanged:\n%s", encoded)
	}
}
