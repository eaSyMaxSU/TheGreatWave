package asm

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

func loadBenchFixture(b *testing.B, rel string) string {
	b.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", rel))
	if err != nil {
		b.Fatalf("read %s: %v", rel, err)
	}
	return string(raw)
}

func BenchmarkASM(b *testing.B) {
	workloads := []struct {
		name string
		src  string
	}{
		{"example", loadBenchFixture(b, filepath.Join("examples", "asm.tgw"))},
		{"crowded", loadBenchFixture(b, filepath.Join("tests", "fixtures", "asm", "crowded.tgw"))},
	}

	for _, wl := range workloads {
		b.Run(wl.name+"/OneShot", func(b *testing.B) {
			var out []byte
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				chart, err := Parse(wl.src)
				if err != nil {
					b.Fatal(err)
				}
				scene := ComputeLayout(chart)
				out, err = Write(chart, scene, out[:0], 0, &scheme.Light)
				if err != nil {
					b.Fatal(err)
				}
			}
			_ = out
		})

		b.Run(wl.name+"/Parse", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				chart, err := Parse(wl.src)
				if err != nil {
					b.Fatal(err)
				}
				_ = chart
			}
		})

		chart, err := Parse(wl.src)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(wl.name+"/Layout", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				scene := ComputeLayout(chart)
				_ = scene
			}
		})

		scene := ComputeLayout(chart)
		b.Run(wl.name+"/EmitRetained", func(b *testing.B) {
			out, err := Write(chart, scene, nil, 0, &scheme.Light)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err = Write(chart, scene, out[:0], 0, &scheme.Light)
				if err != nil {
					b.Fatal(err)
				}
			}
			_ = out
		})

		b.Run(wl.name+"/EmitSmallBuf", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				buf := make([]byte, 0, 64)
				out, err := Write(chart, scene, buf, 0, &scheme.Light)
				if err != nil {
					b.Fatal(err)
				}
				_ = out
			}
		})

		b.Run(wl.name+"/Format", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = Format(chart)
			}
		})
	}
}
