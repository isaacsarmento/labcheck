package labcheck

import (
	"math"
	"sort"
	"strings"
)

// Profile is the zero-config first look at a file. It also suggests a
// schema the user can save, edit and then enforce with `labcheck check`.
type Profile struct {
	File        string              `json:"file"`
	Rows        int                 `json:"rows"`
	Columns     []ColumnProfile     `json:"columns"`
	Schema      *Schema             `json:"suggested_schema"`
	Suggestions *ProfileSuggestions `json:"schema_suggestions,omitempty"`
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
	source, err := openRowSource(path, "", "", sheet)
	if err != nil {
		return nil, err
	}
	defer source.close()

	// An empty schema gives us the default missing values and
	// Brazilian decimal comma handling for inference.
	probe := &Schema{}
	stats := make([]profileColumnStats, len(source.header))
	for c := range stats {
		stats[c] = profileColumnStats{
			counts:     make(map[string]int),
			allNumber:  true,
			allInteger: true,
			allDate:    true,
			allBool:    true,
		}
	}

	profile := &Profile{File: path}
	for row, err := range source.rows {
		if err != nil {
			return nil, err
		}
		profile.Rows++
		for c := range stats {
			stats[c].observe(probe, row, c)
		}
	}

	profile.Schema = &Schema{}
	profile.Suggestions = newProfileSuggestions(profile.Rows)
	for c, name := range source.header {
		cp := stats[c].profile(name, profile.Rows)
		profile.Columns = append(profile.Columns, cp)
		column := profile.Suggestions.suggestColumn(cp, stats[c].seen)
		profile.Schema.Columns = append(profile.Schema.Columns, column)
	}
	return profile, nil
}

type profileColumnStats struct {
	counts                                  map[string]int
	missing, seen                           int
	min, max, sum                           float64
	allNumber, allInteger, allDate, allBool bool
}

func (s *profileColumnStats) observe(probe *Schema, row dataRow, col int) {
	if col >= len(row.values) {
		s.missing++
		return
	}
	value := strings.TrimSpace(row.values[col])
	if probe.isMissing(value) {
		s.missing++
		return
	}
	s.seen++
	s.counts[value]++
	if s.allNumber {
		if n, err := probe.parseNumber(value); err == nil {
			if s.seen == 1 {
				// Seed the extrema from the first number, but sum from +0.
				s.min, s.max = n, n
			}
			s.min = math.Min(s.min, n)
			s.max = math.Max(s.max, n)
			s.sum += n
			if n != math.Trunc(n) {
				s.allInteger = false
			}
		} else {
			s.allNumber, s.allInteger = false, false
		}
	}
	if s.allDate {
		if _, typedDate := row.dateAt(col); !typedDate && parseDate(value, nil) != nil {
			s.allDate = false
		}
	}
	if s.allBool && parseBool(value) != nil {
		s.allBool = false
	}
}

func (s *profileColumnStats) profile(name string, rows int) ColumnProfile {
	cp := ColumnProfile{Name: name, Missing: s.missing, Unique: len(s.counts)}
	if rows > 0 {
		cp.MissingPct = 100 * float64(cp.Missing) / float64(rows)
	}

	switch {
	case s.seen > 0 && s.allInteger:
		cp.Type = "integer"
	case s.seen > 0 && s.allNumber:
		cp.Type = "number"
	case s.seen > 0 && s.allDate:
		cp.Type = "date"
	case s.seen > 0 && s.allBool:
		cp.Type = "boolean"
	default:
		cp.Type = "string"
	}

	if cp.Type == "number" || cp.Type == "integer" {
		min, max, mean := s.min, s.max, s.sum/float64(s.seen)
		cp.Min, cp.Max, cp.Mean = &min, &max, &mean
	}

	type kv struct {
		value string
		count int
	}
	var ranked []kv
	for value, count := range s.counts {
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
	return cp
}
