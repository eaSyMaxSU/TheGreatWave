package gtl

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

const stressGTL = `@gtl
@title Routing Stress
@footer Bottom note

and a b -> g0
or c d -> g1
xor e f -> g2
nand g0 g1 -> g3
nor g1 g2 -> g4
xnor g0 g2 -> g5
not g3 -> g6
not g4 -> g7
not g5 -> g8
mux g0 g6 g2 -> g9
mux g1 g7 g0 -> g10
mux g2 g8 g1 -> g11
and g9 g0 -> g12
or g10 g1 -> g13
xor g11 g2 -> g14
mux g12 g13 g14 -> final
`

func BenchmarkGTL(b *testing.B) {
	workloads := []struct {
		name string
		src  string
	}{
		{"example", loadBenchFixture(b, filepath.Join("examples", "gtl.tgw"))},
		{"stress", stressGTL},
	}

	for _, wl := range workloads {
		b.Run(wl.name+"/OneShot", func(b *testing.B) {
			var out []byte
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				net, err := Parse(wl.src)
				if err != nil {
					b.Fatal(err)
				}
				scene := ComputeLayout(net)
				out, err = Write(net, scene, out[:0], 0, &scheme.Light)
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
				net, err := Parse(wl.src)
				if err != nil {
					b.Fatal(err)
				}
				_ = net
			}
		})

		net, err := Parse(wl.src)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(wl.name+"/Layout", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				scene := ComputeLayout(net)
				_ = scene
			}
		})

		scene := ComputeLayout(net)
		b.Run(wl.name+"/EmitRetained", func(b *testing.B) {
			out, err := Write(net, scene, nil, 0, &scheme.Light)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err = Write(net, scene, out[:0], 0, &scheme.Light)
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
				out, err := Write(net, scene, buf, 0, &scheme.Light)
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
				_ = Format(net)
			}
		})
	}
}
