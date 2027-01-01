package labcheck

import (
	"bufio"
	"encoding/csv"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

// Benchmark fixtures use fixed seeds and row-indexed values so runs before
// and after an optimization read exactly the same data.
const (
	benchSeed1 = 0x1ab0c4ec
	benchSeed2 = 0x5eed2026
)

var benchDatePool = makeBenchDatePool()

func makeBenchDatePool() []string {
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	pool := make([]string, 0, 400)
	for i := 0; i < 400; i++ {
		pool = append(pool, base.AddDate(0, 0, i).Format("2006-01-02"))
	}
	return pool
}

func benchRand() *rand.Rand {
	return rand.New(rand.NewPCG(benchSeed1, benchSeed2))
}

func benchFloat(v float64) *float64 {
	return &v
}

func benchPadInt(v, width int) string {
	s := strconv.Itoa(v)
	if len(s) < width {
		s = strings.Repeat("0", width-len(s)) + s
	}
	return s
}

func benchCommaDecimal(units, decimals int) string {
	div := 1
	for i := 0; i < decimals; i++ {
		div *= 10
	}
	whole := strconv.Itoa(units / div)
	if decimals == 0 {
		return whole
	}
	frac := strconv.Itoa(units % div)
	if len(frac) < decimals {
		frac = strings.Repeat("0", decimals-len(frac)) + frac
	}
	return whole + "," + frac
}

func benchCheckHeader(wide bool) []string {
	header := []string{
		"sample_id", "plate", "well", "collection_date",
		"start_weight_g", "end_weight_g", "temperature_c", "group",
	}
	if wide {
		header = append(header, "storage_date", "ph", "volume_ml", "notes")
	}
	return header
}

func benchCheckSchema(wide bool) *Schema {
	schema := &Schema{
		Delimiter: ";",
		Decimal:   ",",
		Columns: []Column{
			{Name: "sample_id", Type: "string", Required: true, Unique: true, Pattern: `^S-[0-9]+$`},
			{Name: "plate", Type: "string", Required: true, Pattern: `^P-[0-9]+$`},
			{Name: "well", Type: "integer", Required: true, Min: benchFloat(1), Max: benchFloat(8)},
			{Name: "collection_date", Type: "date", Required: true, Formats: []string{"2006-01-02"}},
			{Name: "start_weight_g", Type: "number", Required: true, Min: benchFloat(0), Max: benchFloat(1000)},
			{Name: "end_weight_g", Type: "number", Required: true, Min: benchFloat(0), Max: benchFloat(1000)},
			{Name: "temperature_c", Type: "number", Required: true, Min: benchFloat(-10), Max: benchFloat(60)},
			{Name: "group", Type: "string", Required: true, Allowed: []string{"control", "treatment"}},
		},
		UniqueKeys: [][]string{{"plate", "well"}},
		CrossFieldRules: []CrossFieldRule{
			{Name: "end_not_lower", Left: "end_weight_g", Operator: ">=", Right: "start_weight_g"},
		},
	}
	if wide {
		schema.Columns = append(schema.Columns,
			Column{Name: "storage_date", Type: "date", Required: true, Formats: []string{"2006-01-02"}},
			Column{Name: "ph", Type: "number", Required: true, Min: benchFloat(0), Max: benchFloat(14)},
			Column{Name: "volume_ml", Type: "number", Required: true, Min: benchFloat(0), Max: benchFloat(500)},
			Column{Name: "notes", Type: "string"},
		)
		schema.CrossFieldRules = append(schema.CrossFieldRules, CrossFieldRule{
			Name: "storage_after_collection", Left: "storage_date", Operator: ">=", Right: "collection_date",
		})
	}
	return schema
}

var benchNotes = []string{"ok", "checked", "rerun"}

type benchCheckRowState struct {
	prevID    string
	prevPlate string
	prevWell  string
}

func (s *benchCheckRowState) next(dst []string, rng *rand.Rand, i int, dirty, wide bool) []string {
	dst = dst[:0]
	id := "S-" + benchPadInt(i+1, 7)
	plate := "P-" + benchPadInt(i/8, 6)
	well := strconv.Itoa(i%8 + 1)
	dateIdx := rng.IntN(365)
	collection := benchDatePool[dateIdx]
	startCents := 1000 + rng.IntN(4001)
	endCents := startCents + 1 + rng.IntN(2000)
	tempTenths := 200 + rng.IntN(101)
	group := "control"
	if rng.IntN(2) == 1 {
		group = "treatment"
	}

	storage, ph, volume, notes := "", "", "", ""
	if wide {
		storage = benchDatePool[dateIdx+rng.IntN(31)]
		ph = benchCommaDecimal(600+rng.IntN(200), 2)
		volume = benchCommaDecimal(500+rng.IntN(9501), 2)
		notes = benchNotes[rng.IntN(len(benchNotes))]
	}

	if dirty {
		if i > 0 && i%997 == 0 {
			id = s.prevID
		}
		if i > 0 && i%1009 == 0 {
			plate, well = s.prevPlate, s.prevWell
		}
		if i > 0 && i%1013 == 0 {
			endCents = startCents - 500
		}
		if i > 0 && i%1019 == 0 {
			tempTenths = 50000
		}
		if i > 0 && i%1031 == 0 {
			tempTenths = -1
		}
		if wide {
			if i > 0 && i%1051 == 0 {
				ph = "bad"
			}
			if i > 0 && i%1061 == 0 {
				volume = "-5,00"
			}
			if i > 0 && i%1069 == 0 {
				storage = "2020-01-01"
			}
		}
	}

	temp := ""
	if tempTenths >= 0 {
		temp = benchCommaDecimal(tempTenths, 1)
	}
	dst = append(dst,
		id, plate, well, collection,
		benchCommaDecimal(startCents, 2), benchCommaDecimal(endCents, 2), temp, group,
	)
	if wide {
		dst = append(dst, storage, ph, volume, notes)
	}
	s.prevID, s.prevPlate, s.prevWell = id, plate, well
	return dst
}

func writeBenchCheckCSV(dir string, rows int, dirty, wide bool) (string, error) {
	path := filepath.Join(dir, "check.csv")
	file, err := os.Create(path)
	if err != nil {
		return "", err
	}
	buffered := bufio.NewWriterSize(file, 1<<20)
	writer := csv.NewWriter(buffered)
	writer.Comma = ';'
	if err := writer.Write(benchCheckHeader(wide)); err != nil {
		file.Close()
		return "", err
	}
	rng := benchRand()
	state := benchCheckRowState{}
	row := make([]string, 0, 12)
	for i := 0; i < rows; i++ {
		row = state.next(row, rng, i, dirty, wide)
		if err := writer.Write(row); err != nil {
			file.Close()
			return "", err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		file.Close()
		return "", err
	}
	if err := buffered.Flush(); err != nil {
		file.Close()
		return "", err
	}
	return path, file.Close()
}

func benchCheckRows(rows int, dirty, wide bool) [][]string {
	rng := benchRand()
	state := benchCheckRowState{}
	out := make([][]string, 0, rows)
	for i := 0; i < rows; i++ {
		out = append(out, state.next(nil, rng, i, dirty, wide))
	}
	return out
}

func benchProfileHeader(highCard bool) []string {
	if highCard {
		return []string{"sample_id", "reading_id", "measurement", "collection_date", "notes"}
	}
	return []string{"group", "site", "status", "operator", "temperature_c", "reading"}
}

func writeBenchProfileCSV(dir string, rows int, highCard bool) (string, error) {
	path := filepath.Join(dir, "profile.csv")
	file, err := os.Create(path)
	if err != nil {
		return "", err
	}
	buffered := bufio.NewWriterSize(file, 1<<20)
	writer := csv.NewWriter(buffered)
	writer.Comma = ';'
	if err := writer.Write(benchProfileHeader(highCard)); err != nil {
		file.Close()
		return "", err
	}

	groups := []string{"control", "treatment"}
	sites := []string{"site-1", "site-2", "site-3", "site-4", "site-5"}
	statuses := []string{"ok", "review", "failed"}
	operators := []string{"op-1", "op-2", "op-3", "op-4", "op-5", "op-6", "op-7", "op-8"}
	temps := []string{"20,0", "21,0", "22,0", "23,0", "24,0"}

	rng := benchRand()
	row := make([]string, 0, 6)
	for i := 0; i < rows; i++ {
		row = row[:0]
		if highCard {
			measurement := benchCommaDecimal(1000+rng.IntN(90001), 2)
			date := benchDatePool[rng.IntN(365)]
			row = append(row,
				"S-"+benchPadInt(i+1, 8),
				"R-"+strconv.Itoa((i+1)*37),
				measurement,
				date,
				"note-"+benchPadInt(i+1, 8),
			)
		} else {
			row = append(row,
				groups[rng.IntN(len(groups))],
				sites[rng.IntN(len(sites))],
				statuses[rng.IntN(len(statuses))],
				operators[rng.IntN(len(operators))],
				temps[rng.IntN(len(temps))],
				strconv.Itoa(rng.IntN(10)+1),
			)
		}
		if err := writer.Write(row); err != nil {
			file.Close()
			return "", err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		file.Close()
		return "", err
	}
	if err := buffered.Flush(); err != nil {
		file.Close()
		return "", err
	}
	return path, file.Close()
}

func benchCompareHeader() []string {
	return []string{"sample_id", "group", "collection_date", "start_weight_g", "end_weight_g", "temperature_c"}
}

func benchCompareSchema() *Schema {
	return &Schema{
		Delimiter: ";",
		Decimal:   ",",
		Columns: []Column{
			{Name: "sample_id", Type: "string", Required: true, Unique: true},
			{Name: "group", Type: "string", Required: true},
			{Name: "collection_date", Type: "date", Required: true},
			{Name: "start_weight_g", Type: "number", Required: true},
			{Name: "end_weight_g", Type: "number", Required: true},
			{Name: "temperature_c", Type: "number", Required: true},
		},
	}
}

func benchCompareRow(rng *rand.Rand, i int) []string {
	group := "control"
	if rng.IntN(2) == 1 {
		group = "treatment"
	}
	dateIdx := rng.IntN(365)
	startCents := 1000 + rng.IntN(4001)
	endCents := startCents + 1 + rng.IntN(2000)
	tempTenths := 200 + rng.IntN(101)
	return []string{
		"S-" + benchPadInt(i+1, 7),
		group,
		benchDatePool[dateIdx],
		benchCommaDecimal(startCents, 2),
		benchCommaDecimal(endCents, 2),
		benchCommaDecimal(tempTenths, 1),
	}
}

func benchCompareVersions(rows int, many bool) (header []string, oldRows, newRows [][]string) {
	header = benchCompareHeader()
	rng := benchRand()
	oldRows = make([][]string, rows)
	for i := range oldRows {
		oldRows[i] = benchCompareRow(rng, i)
	}

	changedEvery := 1000
	removed := rows / 1000
	if many {
		changedEvery = 4
		removed = rows / 10
	}
	if removed < 1 {
		removed = 1
	}
	added := removed

	newRows = make([][]string, 0, rows-removed+added)
	for i := 0; i < rows-removed; i++ {
		if i%changedEvery == 0 {
			changed := append([]string(nil), oldRows[i]...)
			changed[5] = "37,5"
			newRows = append(newRows, changed)
			continue
		}
		newRows = append(newRows, oldRows[i])
	}
	for j := 0; j < added; j++ {
		newRows = append(newRows, benchCompareRow(rng, rows+j))
	}
	return header, oldRows, newRows
}

func writeBenchCSV(dir, name string, header []string, rows [][]string) (string, error) {
	path := filepath.Join(dir, name)
	file, err := os.Create(path)
	if err != nil {
		return "", err
	}
	buffered := bufio.NewWriterSize(file, 1<<20)
	writer := csv.NewWriter(buffered)
	writer.Comma = ';'
	if err := writer.Write(header); err != nil {
		file.Close()
		return "", err
	}
	for _, row := range rows {
		if err := writer.Write(row); err != nil {
			file.Close()
			return "", err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		file.Close()
		return "", err
	}
	if err := buffered.Flush(); err != nil {
		file.Close()
		return "", err
	}
	return path, file.Close()
}

func writeBenchXLSX(dir, name string, header []string, rows [][]string) (string, error) {
	path := filepath.Join(dir, name)
	file := excelize.NewFile()
	defer file.Close()
	sheet := "Sheet1"
	if err := setBenchXLSXRow(file, sheet, 1, header); err != nil {
		return "", err
	}
	for i, row := range rows {
		if err := setBenchXLSXRow(file, sheet, i+2, row); err != nil {
			return "", err
		}
	}
	if err := file.SaveAs(path); err != nil {
		return "", err
	}
	return path, nil
}

func setBenchXLSXRow(file *excelize.File, sheet string, row int, values []string) error {
	cellValues := make([]any, len(values))
	for i, value := range values {
		cellValues[i] = value
	}
	return file.SetSheetRow(sheet, "A"+strconv.Itoa(row), &cellValues)
}

func TestBenchmarkFixtures(t *testing.T) {
	cleanPath, err := writeBenchCheckCSV(t.TempDir(), 100, false, false)
	if err != nil {
		t.Fatal(err)
	}
	cleanAgain, err := writeBenchCheckCSV(t.TempDir(), 100, false, false)
	if err != nil {
		t.Fatal(err)
	}
	cleanBytes, err := os.ReadFile(cleanPath)
	if err != nil {
		t.Fatal(err)
	}
	againBytes, err := os.ReadFile(cleanAgain)
	if err != nil {
		t.Fatal(err)
	}
	if string(cleanBytes) != string(againBytes) {
		t.Fatal("check CSV fixture is not deterministic")
	}

	for _, wide := range []bool{false, true} {
		if err := validateSchema(benchCheckSchema(wide)); err != nil {
			t.Fatalf("check schema wide=%v is invalid: %v", wide, err)
		}
		path, err := writeBenchCheckCSV(t.TempDir(), 100, false, wide)
		if err != nil {
			t.Fatal(err)
		}
		result, err := CheckFile(path, benchCheckSchema(wide))
		if err != nil {
			t.Fatal(err)
		}
		if result.Errors != 0 || result.Warnings != 0 {
			t.Fatalf("clean fixture wide=%v has issues: %+v", wide, result.Issues)
		}
	}

	dirtyPath, err := writeBenchCheckCSV(t.TempDir(), 1200, true, true)
	if err != nil {
		t.Fatal(err)
	}
	dirtyResult, err := CheckFile(dirtyPath, benchCheckSchema(true))
	if err != nil {
		t.Fatal(err)
	}
	dirtyRules := rulesOf(dirtyResult)
	for _, rule := range []string{
		"duplicate_value", "duplicate_key", "cross_field_violation",
		"possible_outlier", "possible_unit_mixup", "missing_required",
		"invalid_number", "below_min",
	} {
		if !dirtyRules[rule] {
			t.Errorf("dirty fixture does not trigger rule %q", rule)
		}
	}

	xlsxPath, err := writeBenchXLSX(t.TempDir(), "check.xlsx", benchCheckHeader(false), benchCheckRows(50, false, false))
	if err != nil {
		t.Fatal(err)
	}
	xlsxResult, err := CheckFile(xlsxPath, benchCheckSchema(false))
	if err != nil {
		t.Fatal(err)
	}
	if xlsxResult.Errors != 0 || xlsxResult.Warnings != 0 {
		t.Fatalf("clean XLSX fixture has issues: %+v", xlsxResult.Issues)
	}

	lowPath, err := writeBenchProfileCSV(t.TempDir(), 200, false)
	if err != nil {
		t.Fatal(err)
	}
	lowProfile, err := ProfileFile(lowPath)
	if err != nil {
		t.Fatal(err)
	}
	if lowProfile.Columns[0].Unique > 2 {
		t.Errorf("low cardinality fixture has %d unique groups, want at most 2", lowProfile.Columns[0].Unique)
	}
	highPath, err := writeBenchProfileCSV(t.TempDir(), 200, true)
	if err != nil {
		t.Fatal(err)
	}
	highProfile, err := ProfileFile(highPath)
	if err != nil {
		t.Fatal(err)
	}
	if highProfile.Columns[0].Unique != 200 {
		t.Errorf("high cardinality fixture has %d unique sample IDs, want 200", highProfile.Columns[0].Unique)
	}

	for _, tc := range []struct {
		name     string
		many     bool
		changed  int
		replaced int
	}{
		{name: "few_changes", changed: 1, replaced: 1},
		{name: "many_changes", many: true, changed: 23, replaced: 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header, oldRows, newRows := benchCompareVersions(100, tc.many)
			dir := t.TempDir()
			oldPath, err := writeBenchCSV(dir, "old.csv", header, oldRows)
			if err != nil {
				t.Fatal(err)
			}
			newPath, err := writeBenchCSV(dir, "new.csv", header, newRows)
			if err != nil {
				t.Fatal(err)
			}
			comparison, err := CompareFiles(oldPath, newPath, benchCompareSchema(), nil, "")
			if err != nil {
				t.Fatal(err)
			}
			if changed, added, removed := len(comparison.Changed), len(comparison.Added), len(comparison.Removed); changed != tc.changed || added != tc.replaced || removed != tc.replaced {
				t.Errorf("got %d changed, %d added, %d removed; want %d changed, %d added, %d removed", changed, added, removed, tc.changed, tc.replaced, tc.replaced)
			}
		})
	}
}
