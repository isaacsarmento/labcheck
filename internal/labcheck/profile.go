package labcheck

import (
	"math"
	"sort"
	"strings"
)

// Profile is the zero-config first look at a file. It also suggests a
// schema the user can save, edit and then enforce with `labcheck check`.
type Profile struct {
	File    string          `json:"file"`
	Rows    int             `json:"rows"`
	Columns []ColumnProfile `json:"columns"`
	Schema  *Schema         `json:"suggested_schema"`
}

type ColumnProfile struct {
	Name       string   `json:"name"`
	Type       string   `json:"inferred_type"`
	Missing    int      `json:"missing"`
	MissingPct float64  `json:"missing_percent"`
	Unique     int      `json:"unique_values"`
	Min        *float64 `json:"min,omitempty"`
	Max        *float64 `json:"max,omitempty"`
	Mean       *float64 `json:"mean,omitempty"`
	TopValues  []string `json:"top_values,omitempty"`
}

func ProfileFile(path string) (*Profile, error) {
	return ProfileFileSheet(path, "")
}

func ProfileFileSheet(path, sheet string) (*Profile, error) {
	t, err := readTable(path, "", "", sheet)
	if err != nil {
		return nil, err
	}

	// An empty schema gives us the default missing values and
	// Brazilian decimal comma handling for inference.
	probe := &Schema{}
	profile := &Profile{File: path, Rows: len(t.rows)}
	suggested := &Schema{}

	for c, name := range t.header {
		cp := ColumnProfile{Name: name}
		counts := make(map[string]int)
		var numbers []float64
		allNumber, allInteger, allDate, allBool := true, true, true, true
		seen := 0

		for r, row := range t.rows {
			if c >= len(row) {
				cp.Missing++
				continue
			}
			value := strings.TrimSpace(row[c])
			if probe.isMissing(value) {
				cp.Missing++
				continue
			}
			seen++
			counts[value]++
			if n, err := probe.parseNumber(value); err == nil {
				numbers = append(numbers, n)
				if n != math.Trunc(n) {
					allInteger = false
				}
			} else {
				allNumber, allInteger = false, false
			}
			if _, typedDate := t.dateAt(r, c); !typedDate && parseDate(value, nil) != nil {
				allDate = false
			}
			if parseBool(value) != nil {
				allBool = false
			}
		}

		cp.Unique = len(counts)
		if len(t.rows) > 0 {
			cp.MissingPct = 100 * float64(cp.Missing) / float64(len(t.rows))
		}

		switch {
		case seen > 0 && allInteger:
			cp.Type = "integer"
		case seen > 0 && allNumber:
			cp.Type = "number"
		case seen > 0 && allDate:
			cp.Type = "date"
		case seen > 0 && allBool:
			cp.Type = "boolean"
		default:
			cp.Type = "string"
		}

		if len(numbers) > 0 && (cp.Type == "number" || cp.Type == "integer") {
			min, max, sum := numbers[0], numbers[0], 0.0
			for _, n := range numbers {
				min = math.Min(min, n)
				max = math.Max(max, n)
				sum += n
			}
			mean := sum / float64(len(numbers))
			cp.Min, cp.Max, cp.Mean = &min, &max, &mean
		}

		type kv struct {
			value string
			count int
		}
		var ranked []kv
		for value, count := range counts {
			ranked = append(ranked, kv{value, count})
		}
		sort.Slice(ranked, func(i, j int) bool {
			if ranked[i].count != ranked[j].count {
				return ranked[i].count > ranked[j].count
			}
			return ranked[i].value < ranked[j].value
		})
		for i, item := range ranked {
			if i == 5 {
				break
			}
			cp.TopValues = append(cp.TopValues, item.value)
		}

		profile.Columns = append(profile.Columns, cp)
		suggested.Columns = append(suggested.Columns, Column{
			Name:     name,
			Type:     cp.Type,
			Required: cp.Missing == 0,
			Unique:   seen > 0 && cp.Unique == seen,
		})
	}

	profile.Schema = suggested
	return profile, nil
}
