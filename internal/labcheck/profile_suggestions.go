package labcheck

import "fmt"

// ProfileSuggestions records sample evidence, not confirmed schema rules.
type ProfileSuggestions struct {
	Status     string                  `json:"status"`
	SampleSize int                     `json:"sample_size"`
	Caveat     string                  `json:"caveat"`
	Rules      []ProfileRuleSuggestion `json:"rules"`
}

type ProfileRuleSuggestion struct {
	Column     string `json:"column"`
	Rule       string `json:"rule"`
	SampleSize int    `json:"sample_size"`
	Evidence   string `json:"evidence"`
	Rationale  string `json:"rationale"`
	Caveat     string `json:"caveat"`
}

func newProfileSuggestions(rows int) *ProfileSuggestions {
	return &ProfileSuggestions{
		Status:     "unconfirmed",
		SampleSize: rows,
		Caveat:     profileSampleCaveat(rows),
		Rules:      []ProfileRuleSuggestion{},
	}
}

func (s *ProfileSuggestions) suggestColumn(cp ColumnProfile, seen int) Column {
	rows := s.SampleSize
	col := Column{
		Name:     cp.Name,
		Type:     cp.Type,
		Required: rows > 0 && cp.Missing == 0,
		Unique:   seen > 0 && cp.Unique == seen,
	}
	if col.Required {
		s.Rules = append(s.Rules, ProfileRuleSuggestion{
			Column: cp.Name, Rule: "required", SampleSize: rows,
			Evidence:  fmt.Sprintf("0 missing values in %d %s", rows, plural(rows, "row")),
			Rationale: "Consider requiring a value if the study needs one in every row.",
			Caveat:    s.Caveat,
		})
	}
	if col.Unique {
		s.Rules = append(s.Rules, ProfileRuleSuggestion{
			Column: cp.Name, Rule: "unique", SampleSize: seen,
			Evidence: fmt.Sprintf("%d distinct %s in %d non-missing %s",
				cp.Unique, plural(cp.Unique, "value"), seen, plural(seen, "row")),
			Rationale: "Consider requiring distinct values if repeats would be a data error.",
			Caveat:    profileSampleCaveat(seen),
		})
	}
	return col
}

func profileSampleCaveat(observations int) string {
	switch observations {
	case 0:
		return "Empty sample: no data rows were observed, so there is no evidence for required or unique rules."
	case 1:
		return "Very small sample: one observation cannot show whether this pattern repeats."
	case 2:
		return "Very small sample: two observations provide only one pair to compare."
	default:
		return "Based on this sample only; future rows may not follow the same pattern."
	}
}
