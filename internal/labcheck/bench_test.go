package labcheck

import (
	"fmt"
	"testing"
)

type benchVolume struct {
	rows int
	name string
}

var benchVolumes = []benchVolume{
	{rows: 10_000, name: "10k"},
	{rows: 100_000, name: "100k"},
	{rows: 1_000_000, name: "1M"},
}

func BenchmarkCheckCSV(b *testing.B) {
	for _, volume := range benchVolumes {
		for _, dirty := range []bool{false, true} {
			for _, wide := range []bool{false, true} {
				cleanName := "clean"
				if dirty {
					cleanName = "dirty"
				}
				shapeName := "narrow"
				if wide {
					shapeName = "wide"
				}
				name := fmt.Sprintf("%s/%s_%s", volume.name, cleanName, shapeName)
				b.Run(name, func(b *testing.B) {
					path, err := writeBenchCheckCSV(b.TempDir(), volume.rows, dirty, wide)
					if err != nil {
						b.Fatal(err)
					}
					schema := benchCheckSchema(wide)
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						if _, err := CheckFile(path, schema); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		}
	}
}

func BenchmarkCheckXLSX(b *testing.B) {
	const rows = 2_000
	for _, dirty := range []bool{false, true} {
		cleanName := "clean"
		if dirty {
			cleanName = "dirty"
		}
		b.Run("2k/"+cleanName, func(b *testing.B) {
			path, err := writeBenchXLSX(
				b.TempDir(),
				"check.xlsx",
				benchCheckHeader(false),
				benchCheckRows(rows, dirty, false),
			)
			if err != nil {
				b.Fatal(err)
			}
			schema := benchCheckSchema(false)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := CheckFile(path, schema); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
