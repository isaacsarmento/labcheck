package labcheck

import (
	"fmt"
	"testing"
)

func BenchmarkProfileCSV(b *testing.B) {
	for _, volume := range benchVolumes {
		for _, highCard := range []bool{false, true} {
			cardName := "low_cardinality"
			if highCard {
				cardName = "high_cardinality"
			}
			name := fmt.Sprintf("%s/%s", volume.name, cardName)
			b.Run(name, func(b *testing.B) {
				path, err := writeBenchProfileCSV(b.TempDir(), volume.rows, highCard)
				if err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := ProfileFile(path); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
