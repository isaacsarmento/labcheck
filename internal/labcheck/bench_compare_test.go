package labcheck

import "testing"

func BenchmarkCompareCSV(b *testing.B) {
	for _, volume := range []benchVolume{{rows: 10_000, name: "10k"}, {rows: 100_000, name: "100k"}} {
		b.Run(volume.name+"/few_changes", func(b *testing.B) {
			benchmarkCompare(b, volume.rows, false, "csv", writeBenchCSV)
		})
		b.Run(volume.name+"/many_changes", func(b *testing.B) {
			benchmarkCompare(b, volume.rows, true, "csv", writeBenchCSV)
		})
	}
}

func BenchmarkCompareXLSX(b *testing.B) {
	b.Run("2k/few_changes", func(b *testing.B) {
		benchmarkCompare(b, 2_000, false, "xlsx", writeBenchXLSX)
	})
}

func benchmarkCompare(b *testing.B, rows int, many bool, extension string, write func(string, string, []string, [][]string) (string, error)) {
	b.Helper()
	dir := b.TempDir()
	header, oldRows, newRows := benchCompareVersions(rows, many)
	oldPath, err := write(dir, "old."+extension, header, oldRows)
	if err != nil {
		b.Fatal(err)
	}
	newPath, err := write(dir, "new."+extension, header, newRows)
	if err != nil {
		b.Fatal(err)
	}
	schema := benchCompareSchema()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := CompareFiles(oldPath, newPath, schema, nil, ""); err != nil {
			b.Fatal(err)
		}
	}
}
