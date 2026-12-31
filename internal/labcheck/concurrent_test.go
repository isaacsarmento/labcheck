package labcheck

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

type concurrentPaths struct {
	schema string
	data   string
	old    string
	new    string
}

type concurrentOutput struct {
	Schema     *Schema
	Result     *Result
	Profile    *Profile
	Comparison *Comparison
}

func writeConcurrentFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func runConcurrentChecks(paths concurrentPaths) (concurrentOutput, error) {
	schema, err := LoadSchema(paths.schema)
	if err != nil {
		return concurrentOutput{}, fmt.Errorf("LoadSchema: %w", err)
	}
	result, err := CheckFile(paths.data, schema)
	if err != nil {
		return concurrentOutput{}, fmt.Errorf("CheckFile: %w", err)
	}
	profile, err := ProfileFile(paths.data)
	if err != nil {
		return concurrentOutput{}, fmt.Errorf("ProfileFile: %w", err)
	}
	comparison, err := CompareFiles(paths.old, paths.new, schema, nil, "")
	if err != nil {
		return concurrentOutput{}, fmt.Errorf("CompareFiles: %w", err)
	}

	// Temp paths differ between workers; everything else must match.
	normalizedResult := *result
	normalizedResult.File = ""
	normalizedProfile := *profile
	normalizedProfile.File = ""
	normalizedComparison := *comparison
	normalizedComparison.OldFile = ""
	normalizedComparison.NewFile = ""
	return concurrentOutput{
		Schema:     schema,
		Result:     &normalizedResult,
		Profile:    &normalizedProfile,
		Comparison: &normalizedComparison,
	}, nil
}

func TestExportedFunctionsConcurrent(t *testing.T) {
	const workers = 8
	const iterations = 3

	schemaContent := `delimiter: ";"
decimal: ","
columns:
  - name: sample_id
    type: string
    required: true
    unique: true
    pattern: "^A-[0-9]+$"
  - name: collection_date
    type: date
    required: true
    formats: ["2006-01-02", "02/01/2006"]
  - name: temperature_c
    type: number
    required: true
    min: -10
    max: 60
  - name: group
    type: string
    required: true
    allowed: [control, treatment]
`
	dataContent := "sample_id;collection_date;temperature_c;group\n" +
		"A-001;2026-12-01;24,5;control\n" +
		"A-002;2026-12-02;25,0;treatment\n" +
		"A-003;2026-12-03;240,0;control\n"
	oldContent := "sample_id;collection_date;temperature_c;group\n" +
		"A-001;2026-12-01;24,5;control\n" +
		"A-002;2026-12-02;25,0;treatment\n" +
		"A-003;2026-12-03;26,5;control\n"
	newContent := "sample_id;collection_date;temperature_c;group\n" +
		"A-001;2026-12-01;24,5;control\n" +
		"A-002;2026-12-02;25,8;treatment\n" +
		"A-004;2026-12-04;23,0;control\n"

	inputs := make([]concurrentPaths, workers)
	for i := range inputs {
		dir := filepath.Join(t.TempDir(), fmt.Sprintf("worker-%d", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		inputs[i] = concurrentPaths{
			schema: writeConcurrentFile(t, dir, "schema.yaml", schemaContent),
			data:   writeConcurrentFile(t, dir, "data.csv", dataContent),
			old:    writeConcurrentFile(t, dir, "old.csv", oldContent),
			new:    writeConcurrentFile(t, dir, "new.csv", newContent),
		}
	}

	type outcome struct {
		worker    int
		iteration int
		output    concurrentOutput
		err       error
	}
	outcomes := make(chan outcome, workers*iterations)
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for iteration := 0; iteration < iterations; iteration++ {
				output, err := runConcurrentChecks(inputs[worker])
				outcomes <- outcome{
					worker:    worker,
					iteration: iteration,
					output:    output,
					err:       err,
				}
			}
		}(worker)
	}
	wg.Wait()
	close(outcomes)

	var baseline *concurrentOutput
	seen := 0
	for result := range outcomes {
		seen++
		if result.err != nil {
			t.Errorf("worker %d iteration %d: %v", result.worker, result.iteration, result.err)
			continue
		}
		if baseline == nil {
			first := result.output
			baseline = &first
			continue
		}
		if !reflect.DeepEqual(*baseline, result.output) {
			want, _ := json.Marshal(*baseline)
			got, _ := json.Marshal(result.output)
			t.Errorf("worker %d iteration %d: result differs from baseline\nwant: %s\n got: %s",
				result.worker, result.iteration, want, got)
		}
	}
	if seen != workers*iterations {
		t.Fatalf("expected %d outcomes, got %d", workers*iterations, seen)
	}
	if baseline == nil {
		t.Fatal("no successful concurrent run produced a baseline")
	}
	if baseline.Result.Rows != 3 || baseline.Profile.Rows != 3 || !baseline.Comparison.HasChanges() {
		t.Fatalf("concurrent calls returned unexpected baseline: %+v", *baseline)
	}
}
