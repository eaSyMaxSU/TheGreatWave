package tgw_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eaSyMaxSU/TheGreatWave"
)

type longWaveWorkload struct {
	name   string
	source string
}

func longWaveWorkloads(b *testing.B) []longWaveWorkload {
	b.Helper()
	clock := "p" + strings.Repeat(".", 9_999)
	held := "1" + strings.Repeat(".", 9_999)
	var busB strings.Builder
	busB.Grow(10_000)
	for i := 0; i < 10_000; i++ {
		busB.WriteByte(byte('2' + (i % 8)))
	}
	bus := busB.String()

	readEx := func(name string) string {
		data, err := os.ReadFile(filepath.Join("examples", name))
		if err != nil {
			b.Fatalf("read examples/%s: %v", name, err)
		}
		return string(data)
	}

	return []longWaveWorkload{
		{name: "clock_10k", source: "clk: " + clock},
		{name: "held_10k", source: "held: " + held},
		{name: "bus_1k", source: "bus: " + bus[:1_000]},
		{name: "bus_10k_vis20", source: "@bounds 4990 5010\nbus: " + bus},
		{name: "asm", source: readEx("asm.tgw")},
		{name: "hls", source: readEx("hls.tgw")},
		{name: "gtl", source: readEx("gtl.tgw")},
	}
}

func BenchmarkLongWaveOneShot(b *testing.B) {
	for _, wl := range longWaveWorkloads(b) {
		b.Run(wl.name, func(b *testing.B) {
			var out []byte
			if err := tgw.RenderInto(wl.source, &out); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(out)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := tgw.RenderInto(wl.source, &out); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkLongWaveRetained(b *testing.B) {
	for _, wl := range longWaveWorkloads(b) {
		b.Run(wl.name, func(b *testing.B) {
			d, err := tgw.Parse(wl.source)
			if err != nil {
				b.Fatal(err)
			}
			var out []byte
			if err := d.RenderInto(&out); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(out)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := d.RenderInto(&out); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkLongWaveConvert(b *testing.B) {
	for _, wl := range longWaveWorkloads(b) {
		b.Run(wl.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := tgw.ToTGW(wl.source); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
